package jellyfin

// "Play on Hearth": the TV registers as a remote-controllable Jellyfin session, so the
// Jellyfin apps on phones list it as a cast target. Commands arrive over Jellyfin's
// WebSocket (/socket): Play, Playstate (pause, seek, stop…) and GeneralCommand (volume…).

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Commands is what the TV does when a phone sends something.
type Commands struct {
	Play      func(itemIDs []string, startSeconds float64, hasStart bool)
	Playstate func(command string, seekSeconds float64) // Pause, Unpause, PlayPause, Stop, Seek, NextTrack, PreviousTrack
	General   func(name string, args map[string]string) // SetVolume, VolumeUp, Mute, DisplayMessage…
	// SyncPlay (watch together): group news and the server's timed commands.
	SyncGroup   func(kind string, data json.RawMessage)                        // GroupJoined, PlayQueue, UserJoined, …
	SyncCommand func(command string, when time.Time, pos float64, item string) // Unpause, Pause, Seek, Stop
}

// Remote keeps the session alive while Jellyfin is connected and Enabled() is true.
type Remote struct {
	C       *Client
	Log     *slog.Logger
	Enabled func() bool
	Do      Commands

	connected bool // the current session got as far as the WebSocket (only Run's goroutine)
}

var capabilities = map[string]any{
	"PlayableMediaTypes": []string{"Video", "Audio"},
	"SupportedCommands": []string{
		"VolumeUp", "VolumeDown", "Mute", "Unmute", "ToggleMute", "SetVolume", "DisplayMessage",
	},
	"SupportsMediaControl":         true,
	"SupportsPersistentIdentifier": true,
}

// Run blocks until ctx ends, reconnecting as needed.
func (r *Remote) Run(ctx context.Context) {
	backoff := 2 * time.Second
	for ctx.Err() == nil {
		if !r.C.Connected() || (r.Enabled != nil && !r.Enabled()) {
			sleep(ctx, 5*time.Second)
			continue
		}
		r.connected = false
		err := r.session(ctx)
		if ctx.Err() != nil {
			return
		}
		if r.connected { // got through: start the retry delay over
			backoff = 2 * time.Second
		}
		r.Log.Info("jellyfin remote disconnected", "err", err, "retry", backoff)
		sleep(ctx, backoff)
		backoff = min(backoff*2, time.Minute)
	}
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

func (r *Remote) session(ctx context.Context) error {
	j := r.C.settings.Get().Jellyfin
	if err := r.C.do(ctx, http.MethodPost, "/Sessions/Capabilities/Full", capabilities, nil); err != nil {
		return fmt.Errorf("capabilities: %w", err)
	}
	u, err := url.Parse(j.Server)
	if err != nil {
		return err
	}
	// Newer servers only accept the token in the Authorization header.
	q := url.Values{"deviceId": {j.DeviceID}}
	ws, err := dialWS(ctx, u, "/socket?"+q.Encode(), r.C.authHeader(j.Token))
	if err != nil {
		return err
	}
	defer ws.Close()
	r.connected = true
	r.Log.Info("jellyfin remote connected: phones can play on this TV", "server", j.Server)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() { <-ctx.Done(); ws.Close() }()

	// Keep-alive, and drop the session if the sign-in changes or casting is switched off.
	keepEvery := 30 * time.Second
	var kmu sync.Mutex
	go func() {
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		last := time.Now()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				now := r.C.settings.Get().Jellyfin
				if now.Token != j.Token || now.Server != j.Server || (r.Enabled != nil && !r.Enabled()) {
					cancel()
					return
				}
				kmu.Lock()
				every := keepEvery
				kmu.Unlock()
				if time.Since(last) >= every {
					last = time.Now()
					if ws.WriteText([]byte(`{"MessageType":"KeepAlive"}`)) != nil {
						cancel()
						return
					}
				}
			}
		}
	}()

	for {
		msg, err := ws.ReadMessage()
		if err != nil {
			return err
		}
		var m struct {
			MessageType string          `json:"MessageType"`
			Data        json.RawMessage `json:"Data"`
		}
		if json.Unmarshal(msg, &m) != nil {
			continue
		}
		switch m.MessageType {
		case "ForceKeepAlive":
			var secs float64
			_ = json.Unmarshal(m.Data, &secs)
			if secs > 2 {
				kmu.Lock()
				keepEvery = time.Duration(secs/2) * time.Second
				kmu.Unlock()
			}
		case "Play":
			var d struct {
				ItemIds            []string `json:"ItemIds"`
				StartPositionTicks *int64   `json:"StartPositionTicks"`
				PlayCommand        string   `json:"PlayCommand"`
			}
			if json.Unmarshal(m.Data, &d) == nil && len(d.ItemIds) > 0 && r.Do.Play != nil {
				start, has := 0.0, d.StartPositionTicks != nil
				if has {
					start = float64(*d.StartPositionTicks) / ticksPerSecond
				}
				r.Do.Play(d.ItemIds, start, has)
			}
		case "Playstate":
			var d struct {
				Command           string `json:"Command"`
				SeekPositionTicks int64  `json:"SeekPositionTicks"`
			}
			if json.Unmarshal(m.Data, &d) == nil && r.Do.Playstate != nil {
				r.Do.Playstate(d.Command, float64(d.SeekPositionTicks)/ticksPerSecond)
			}
		case "SyncPlayGroupUpdate":
			var d struct {
				Type string          `json:"Type"`
				Data json.RawMessage `json:"Data"`
			}
			if json.Unmarshal(m.Data, &d) == nil && r.Do.SyncGroup != nil {
				r.Do.SyncGroup(d.Type, d.Data)
			}
		case "SyncPlayCommand":
			var d struct {
				Command        string    `json:"Command"`
				When           time.Time `json:"When"`
				PositionTicks  int64     `json:"PositionTicks"`
				PlaylistItemID string    `json:"PlaylistItemId"`
			}
			if json.Unmarshal(m.Data, &d) == nil && r.Do.SyncCommand != nil {
				r.Do.SyncCommand(d.Command, d.When, float64(d.PositionTicks)/ticksPerSecond, d.PlaylistItemID)
			}
		case "GeneralCommand":
			var d struct {
				Name      string            `json:"Name"`
				Arguments map[string]string `json:"Arguments"`
			}
			if json.Unmarshal(m.Data, &d) == nil && r.Do.General != nil {
				r.Do.General(d.Name, d.Arguments)
			}
		}
	}
}

// --- a small WebSocket client (RFC 6455): text messages, ping/pong, close ---

type wsConn struct {
	c  net.Conn
	br *bufio.Reader
	mu sync.Mutex // writes
}

func dialWS(ctx context.Context, server *url.URL, path, auth string) (*wsConn, error) {
	host := server.Host
	secure := server.Scheme == "https"
	if !strings.Contains(host, ":") || strings.HasSuffix(host, "]") {
		if secure {
			host += ":443"
		} else {
			host += ":80"
		}
	}
	d := net.Dialer{Timeout: 10 * time.Second}
	var c net.Conn
	var err error
	if secure {
		c, err = (&tls.Dialer{NetDialer: &d, Config: &tls.Config{ServerName: server.Hostname()}}).DialContext(ctx, "tcp", host)
	} else {
		c, err = d.DialContext(ctx, "tcp", host)
	}
	if err != nil {
		return nil, err
	}
	keyRaw := make([]byte, 16)
	_, _ = rand.Read(keyRaw)
	key := base64.StdEncoding.EncodeToString(keyRaw)
	base := strings.TrimRight(server.Path, "/")
	req := fmt.Sprintf("GET %s%s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n"+
		"Sec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\nAuthorization: %s\r\n\r\n", base, path, server.Host, key, auth)
	_ = c.SetDeadline(time.Now().Add(15 * time.Second))
	if _, err := io.WriteString(c, req); err != nil {
		c.Close()
		return nil, err
	}
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		c.Close()
		return nil, err
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		c.Close()
		return nil, fmt.Errorf("websocket: HTTP %d", resp.StatusCode)
	}
	h := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	if resp.Header.Get("Sec-WebSocket-Accept") != base64.StdEncoding.EncodeToString(h[:]) {
		c.Close()
		return nil, errors.New("websocket: bad handshake")
	}
	_ = c.SetDeadline(time.Time{})
	return &wsConn{c: c, br: br}, nil
}

func (w *wsConn) Close() error { return w.c.Close() }

func (w *wsConn) writeFrame(op byte, data []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	hdr := []byte{0x80 | op}
	n := len(data)
	switch {
	case n < 126:
		hdr = append(hdr, 0x80|byte(n))
	case n < 1<<16:
		hdr = append(hdr, 0x80|126, byte(n>>8), byte(n))
	default:
		hdr = append(hdr, 0x80|127)
		hdr = binary.BigEndian.AppendUint64(hdr, uint64(n))
	}
	mask := make([]byte, 4)
	_, _ = rand.Read(mask)
	hdr = append(hdr, mask...)
	masked := make([]byte, n)
	for i := range data {
		masked[i] = data[i] ^ mask[i%4]
	}
	_ = w.c.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, err := w.c.Write(append(hdr, masked...))
	return err
}

func (w *wsConn) WriteText(b []byte) error { return w.writeFrame(0x1, b) }

// ReadMessage returns the next text/binary message, answering pings on the way.
func (w *wsConn) ReadMessage() ([]byte, error) {
	var msg []byte
	for {
		var h [2]byte
		if _, err := io.ReadFull(w.br, h[:]); err != nil {
			return nil, err
		}
		fin, op := h[0]&0x80 != 0, h[0]&0x0f
		n := uint64(h[1] & 0x7f)
		switch n {
		case 126:
			var b [2]byte
			if _, err := io.ReadFull(w.br, b[:]); err != nil {
				return nil, err
			}
			n = uint64(binary.BigEndian.Uint16(b[:]))
		case 127:
			var b [8]byte
			if _, err := io.ReadFull(w.br, b[:]); err != nil {
				return nil, err
			}
			n = binary.BigEndian.Uint64(b[:])
		}
		if n > 16<<20 {
			return nil, errors.New("websocket: message too large")
		}
		var mask [4]byte
		masked := h[1]&0x80 != 0
		if masked {
			if _, err := io.ReadFull(w.br, mask[:]); err != nil {
				return nil, err
			}
		}
		payload := make([]byte, n)
		if _, err := io.ReadFull(w.br, payload); err != nil {
			return nil, err
		}
		if masked {
			for i := range payload {
				payload[i] ^= mask[i%4]
			}
		}
		switch op {
		case 0x8:
			_ = w.writeFrame(0x8, nil)
			return nil, io.EOF
		case 0x9:
			_ = w.writeFrame(0xA, payload)
			continue
		case 0xA:
			continue
		}
		msg = append(msg, payload...)
		if fin {
			return msg, nil
		}
	}
}

// ParseSeconds reads a number argument like "35" or "35.5" (GeneralCommand arguments are strings).
func ParseSeconds(s string) float64 {
	f, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return f
}
