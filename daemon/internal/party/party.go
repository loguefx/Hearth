// Package party: Watch Together between Hearth TVs. One TV hosts; the party is a timeline
// (playing or paused, at which position, from which moment on the host's clock) and every
// TV, the host included, keeps its player on that timeline. This package holds the parts
// that don't need a server: the shared types, the clock comparison, the rule that keeps a
// player in step, and the relay that lets one tuner feed every TV.
package party

import (
	"sort"
	"time"
)

// State is the party's timeline.
type State struct {
	Playing bool    `json:"playing"`
	Pos     float64 `json:"pos"` // seconds into the video (live: the stream's own clock)
	At      int64   `json:"at"`  // host-clock unix nanoseconds when Pos applies
}

// Expected is where a player should be at host-clock time now.
func (s State) Expected(now time.Time) float64 {
	if !s.Playing {
		return s.Pos
	}
	d := now.UnixNano() - s.At
	if d < 0 {
		d = 0 // a start time slightly in the future: hold at Pos until then
	}
	return s.Pos + float64(d)/1e9
}

// Member is one TV in the party and its switches.
type Member struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Host    bool   `json:"host,omitempty"`
	Video   bool   `json:"video"`
	Sound   bool   `json:"sound"`
	Volume  int    `json:"volume"` // 0–100, the player's volume on that TV
	Waiting bool   `json:"waiting,omitempty"`
}

// View is what everyone is told about the party.
type View struct {
	ID       string   `json:"id"`
	HostID   string   `json:"hostId"`
	HostName string   `json:"hostName"`
	Kind     string   `json:"kind"` // jellyfin | local | live
	Title    string   `json:"title"`
	Artwork  string   `json:"artwork,omitempty"`
	Live     bool     `json:"live,omitempty"`
	State    State    `json:"state"`
	Members  []Member `json:"members"`
	Stream   string   `json:"stream,omitempty"` // path on the host that serves the video (members only)
	Ended    bool     `json:"ended,omitempty"`
}

// Ad is a party as other TVs in the house see it before joining.
type Ad struct {
	ID       string    `json:"id"`
	HostID   string    `json:"hostId"`
	HostName string    `json:"hostName"`
	Title    string    `json:"title"`
	Artwork  string    `json:"artwork,omitempty"`
	Count    int       `json:"count"`
	Ended    bool      `json:"ended,omitempty"`
	Seen     time.Time `json:"-"`
}

// --- clock ---

// Sample is one clock comparison: when we asked, the host's answer, when it arrived.
type Sample struct {
	Sent, Received time.Time
	Host           int64 // host-clock unix nanoseconds
}

// Offset is how far the host's clock is ahead of ours, from the quickest round trips
// (the slow ones were delayed on one leg and would skew it).
func Offset(samples []Sample) (time.Duration, time.Duration, bool) {
	if len(samples) == 0 {
		return 0, 0, false
	}
	s := append([]Sample(nil), samples...)
	sort.Slice(s, func(i, j int) bool { return s[i].Received.Sub(s[i].Sent) < s[j].Received.Sub(s[j].Sent) })
	n := (len(s) + 2) / 3 // the best third
	var sum time.Duration
	for _, x := range s[:n] {
		mid := x.Sent.Add(x.Received.Sub(x.Sent) / 2)
		sum += time.Duration(x.Host - mid.UnixNano())
	}
	return sum / time.Duration(n), s[0].Received.Sub(s[0].Sent), true
}

// --- staying in step ---

// Step is what to do to a player to put it on the timeline.
type Step struct {
	Pause, Unpause bool
	Wait           time.Duration // pause for this long first, then unpause (ahead of the group)
	Seek           bool
	SeekTo         float64
	Speed          float64 // 0 = leave it
}

// Tuning: how close is close enough, and how hard to correct.
const (
	InStep   = 0.005 // seconds: leave it alone
	SeekOver = 1.0   // seconds behind: jump instead of catching up
	WaitOver = 0.25  // seconds ahead: pause briefly instead of slowing down
	SeekLead = 1.5   // a jump lands this far ahead (opening takes time), then waits
	MaxNudge = 0.05  // at most 5 % faster or slower (not audible)
)

// Plan decides how to bring a player at pos (paused or not) onto the timeline at now.
func Plan(st State, now time.Time, pos float64, paused bool) Step {
	return plan(st, now, pos, paused, SeekLead)
}

// PlanLive is Plan for a live channel: a jump can't land far ahead of what the tuner has
// sent so far.
func PlanLive(st State, now time.Time, pos float64, paused bool) Step {
	return plan(st, now, pos, paused, 0.5)
}

func plan(st State, now time.Time, pos float64, paused bool, lead float64) Step {
	want := st.Expected(now)
	if st.Playing {
		// Not held at Pos before a start time in the future: a player waiting at Pos is
		// "ahead" until then, so it starts exactly on time.
		want = st.Pos + float64(now.UnixNano()-st.At)/1e9
	}
	diff := pos - want // > 0: ahead of the group
	if !st.Playing {
		s := Step{Pause: !paused, Speed: 1}
		if abs(diff) > 0.04 {
			s.Seek, s.SeekTo = true, st.Pos
		}
		return s
	}
	switch {
	case diff < -SeekOver || diff > 8:
		return Step{Pause: !paused, Seek: true, SeekTo: want + lead, Speed: 1}
	case diff > WaitOver || (paused && diff > 0):
		return Step{Pause: !paused, Wait: time.Duration(diff * float64(time.Second)), Unpause: true, Speed: 1}
	case paused:
		return Step{Unpause: true, Speed: 1} // (slightly) behind: go, then catch up
	case abs(diff) <= InStep:
		return Step{Speed: 1}
	default:
		return Step{Speed: 1 - clamp(diff/2, -MaxNudge, MaxNudge)} // close the gap over ~2 s
	}
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

func clamp(x, lo, hi float64) float64 { return max(lo, min(hi, x)) }
