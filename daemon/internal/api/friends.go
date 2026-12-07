package api

// Watch together with friends in other houses.
//
// Friends reach the host through your homelab's HTTPS name (Settings → Watch together),
// which forwards /party/ to this TV. Only these are reachable there, each needing the
// party's invite: the invite page (/party/j/<code>), joining (/party/j/<code>/join), and
// for a joined friend's TV the feed, clock, report, control and the video
// (/party/f/api/party/…, /party/f/party/stream/<key>). A friend's TV calls them exactly as
// a linked TV calls the host, with "<address>/party/f" as the host's address. Friends can
// pause, play and seek; they can't add TVs or change anyone else's settings, and the party
// never moves to a friend's house.

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"hearth/internal/peers"
)

type friend struct {
	ID, Name string
}

type friendKey struct{}

func friendFrom(r *http.Request) (friend, bool) {
	f, ok := r.Context().Value(friendKey{}).(friend)
	return f, ok
}

// friendOnly admits a friend's TV by its invite token (the sb_token cookie, as for linked TVs).
func (s *Server) friendOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			jsonErr(w, http.StatusUnsupportedMediaType, "JSON required")
			return
		}
		c, err := r.Cookie("sb_token")
		s.pt.mu.Lock()
		var fr friend
		ok := false
		if hp := s.pt.host; hp != nil && err == nil {
			fr, ok = hp.friends[c.Value]
		}
		s.pt.mu.Unlock()
		if !ok {
			jsonErr(w, http.StatusForbidden, "this invite isn't valid any more")
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), friendKey{}, fr)))
	}
}

const codeChars = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

func newCode() string {
	b := []byte(randKey())
	out := make([]byte, 6)
	for i := range out {
		out[i] = codeChars[int(b[i])%len(codeChars)]
	}
	return string(out)
}

func (s *Server) partyAddress() string {
	return strings.TrimSuffix(strings.TrimSpace(s.Settings.Get().PartyAddress), "/")
}

// partyFriends: the invite for friends (a link with its code), one per party; {new: true}
// makes a new one (the old link stops working for anyone not in yet).
func (s *Server) partyFriends(w http.ResponseWriter, r *http.Request) {
	addr := s.partyAddress()
	if addr == "" {
		jsonErr(w, http.StatusConflict, "Set the address for friends first: TV Settings → Watch together")
		return
	}
	var req struct{ New bool }
	_ = json.NewDecoder(r.Body).Decode(&req)
	s.pt.mu.Lock()
	h := s.pt.host
	if h == nil {
		s.pt.mu.Unlock()
		jsonErr(w, http.StatusConflict, "Only the TV that's hosting can invite friends")
		return
	}
	if h.code == "" || req.New {
		h.code = newCode()
	}
	code, title := h.code, h.view.Title
	s.pt.mu.Unlock()
	writeJSON(w, map[string]string{"code": code, "link": addr + "/party/j/" + code, "title": title})
}

func (s *Server) validCode(code string) (*hostParty, bool) {
	h := s.pt.host
	return h, h != nil && h.code != "" && subtle.ConstantTimeCompare([]byte(code), []byte(h.code)) == 1
}

// partyInvitePage: what a friend sees opening the link on a phone.
func (s *Server) partyInvitePage(w http.ResponseWriter, r *http.Request) {
	s.pt.mu.Lock()
	h, valid := s.validCode(r.PathValue("code"))
	var host, title string
	if valid {
		host, title = h.view.HostName, h.view.Title
	}
	s.pt.mu.Unlock()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if !valid {
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, invitePage("This watch party has ended", "Ask for a new link."))
		return
	}
	_, _ = fmt.Fprint(w, invitePage(host+" invited you to watch "+title,
		"On your Hearth TV's phone remote, open Together → Join a friend's party and paste this page's link. Your TV joins in step with everyone."))
}

func invitePage(title, body string) string {
	esc := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace
	return `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Hearth · Watch together</title><style>body{font:17px/1.5 system-ui,sans-serif;background:#0e0f12;color:#f2f3f5;margin:0;display:grid;place-items:center;min-height:100vh}
main{max-width:28rem;padding:2rem}h1{font-size:1.5rem;margin:0 0 .75rem}p{color:#aeb3b9}button{font:inherit;font-weight:600;padding:.8rem 1.2rem;border-radius:1rem;border:0;background:#7aa2ff;color:#0e0f12}</style></head>
<body><main><h1>` + esc(title) + `</h1><p>` + esc(body) + `</p><button onclick="navigator.clipboard.writeText(location.href).then(()=>this.textContent='Copied')">Copy the link</button></main></body></html>`
}

// partyFriendJoin: a friend's TV joins with the code; it gets its own token.
func (s *Server) partyFriendJoin(w http.ResponseWriter, r *http.Request) {
	var req struct{ ID, Name string }
	if !readJSON(w, r, &req) {
		return
	}
	s.pt.mu.Lock()
	h, valid := s.validCode(r.PathValue("code"))
	if !valid {
		s.pt.mu.Unlock()
		jsonErr(w, http.StatusNotFound, "This watch party has ended, or the link is old")
		return
	}
	if req.ID == "" || req.ID == h.view.HostID || len(req.ID) > 64 {
		s.pt.mu.Unlock()
		jsonErr(w, http.StatusBadRequest, "bad TV id")
		return
	}
	if _, linked := s.Peers.Get(req.ID); linked {
		s.pt.mu.Unlock()
		jsonErr(w, http.StatusConflict, "That TV is in this house: join from its Home screen")
		return
	}
	if h.friends == nil {
		h.friends = map[string]friend{}
	}
	token := randKey()
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 40 {
		name = "A friend's TV"
	}
	h.friends[token] = friend{ID: req.ID, Name: name}
	out := map[string]string{"token": token, "hostId": h.view.HostID, "hostName": h.view.HostName}
	s.pt.mu.Unlock()
	s.Log.Info("a friend's TV joins watch together", "name", name)
	writeJSON(w, out)
}

// partyPublicHello: "this is a Hearth TV" (for the address test).
func (s *Server) partyPublicHello(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]string{"hearth": "watch-together", "id": s.Peers.Self()})
}

// partyAddressTest: is this TV reachable at the address for friends? (Asked through the
// address itself, the way a friend's TV would.)
func (s *Server) partyAddressTest(w http.ResponseWriter, r *http.Request) {
	addr := s.partyAddress()
	if addr == "" {
		jsonErr(w, http.StatusConflict, "No address set")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	var out struct{ ID string }
	if _, err := s.Peers.Call(ctx, addr, "", "GET", "/party/hello", nil, &out); err != nil {
		jsonErr(w, http.StatusBadGateway, "Couldn't reach this TV at "+addr+": "+err.Error())
		return
	}
	if out.ID != s.Peers.Self() {
		jsonErr(w, http.StatusConflict, addr+" answers, but it's another Hearth TV")
		return
	}
	ok(w)
}

// partyJoinLink: this TV joins a friend's party from the invite link.
func (s *Server) partyJoinLink(w http.ResponseWriter, r *http.Request) {
	var req struct{ Link string }
	if !readJSON(w, r, &req) {
		return
	}
	base, code, err := parseInvite(req.Link)
	if err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	var res struct{ Token, HostID, HostName string }
	if _, err := s.Peers.Call(ctx, base, "", "POST", "/party/j/"+url.PathEscape(code)+"/join",
		map[string]string{"id": s.Peers.Self(), "name": s.Settings.Get().TVName}, &res); err != nil {
		jsonErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if err := s.joinWith(peers.Peer{ID: res.HostID, Name: res.HostName, URL: base + "/party/f", Token: res.Token}); err != nil {
		jsonErr(w, http.StatusConflict, err.Error())
		return
	}
	ok(w)
}

// parseInvite: "https://party.example.net/party/j/K74MQ2" → its address and code.
func parseInvite(link string) (base, code string, err error) {
	u, perr := url.Parse(strings.TrimSpace(link))
	if perr != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", "", fmt.Errorf("That doesn't look like a watch party link")
	}
	before, after, found := strings.Cut(u.Path, "/party/j/")
	code = strings.Trim(after, "/")
	if !found || code == "" || strings.Contains(code, "/") {
		return "", "", fmt.Errorf("That doesn't look like a watch party link")
	}
	return u.Scheme + "://" + u.Host + strings.TrimSuffix(before, "/"), code, nil
}
