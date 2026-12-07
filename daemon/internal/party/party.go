// Package party: Watch Together between Hearth TVs. One TV hosts; the party is a timeline
// (playing or paused, at which position, from which moment on the host's clock) and every
// TV, the host included, keeps its player on that timeline. This package holds the parts
// that don't need a server: the shared types, the clock comparison, the rule that keeps a
// player in step, and the relay that lets one tuner feed every TV.
package party

import (
	"math"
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
	// Delay: how late this TV's speakers (or soundbar / receiver) play what they're given,
	// in ms. The TV plays that much early, so every room sounds at the same moment.
	Delay     int  `json:"delay"`
	DelayAuto bool `json:"delayAuto,omitempty"` // Delay is what the TV reported over HDMI
	// Audio / Sub: this TV's own soundtrack and subtitles (track numbers as the player
	// counts them; 0 = the usual choice, Sub -1 = off). Each room can have its language.
	Audio int `json:"audio"`
	Sub   int `json:"sub"`
	// CanHost: this TV could carry the party on if the host disappears (it can open the
	// same video itself: the same Jellyfin server, the same tuner).
	CanHost bool `json:"canHost,omitempty"`
	// InStep: it has caught up with everyone (a TV taking over a room waits for this).
	InStep bool `json:"inStep,omitempty"`
	// SleepAt: its sleep timer turns it off then (unix ms); SleepEnd: at the end of the video.
	SleepAt  int64 `json:"sleepAt,omitempty"`
	SleepEnd bool  `json:"sleepEnd,omitempty"`
	// Friend: a TV from another house (joined with an invite, over the internet).
	Friend bool `json:"friend,omitempty"`
	// WallCol / WallRow: this TV's tile when the party is a video wall.
	WallCol int `json:"wallCol"`
	WallRow int `json:"wallRow"`
}

// WallView is how a TV shows its tile of a video wall cols×rows: the player's zoom (log2)
// and pan (fractions of the zoomed picture). The picture is scaled evenly (no stretching):
// a wall wider than 16:9 shows the middle band of the picture across its TVs.
func WallView(cols, rows, col, row int) (zoom, panX, panY float64) {
	if cols < 1 || rows < 1 || cols*rows < 2 {
		return 0, 0, 0
	}
	z := float64(max(cols, rows))
	zoom = math.Log2(z)
	panX = -((float64(col) + 0.5) - float64(cols)/2) / z
	panY = -((float64(row) + 0.5) - float64(rows)/2) / z
	return
}

// Track is one soundtrack or subtitle track of the party's video.
type Track struct {
	ID    int    `json:"id"`
	Type  string `json:"type"` // audio | sub
	Lang  string `json:"lang,omitempty"`
	Title string `json:"title,omitempty"`
	Codec string `json:"codec,omitempty"` // subrip, ass… (text subtitles can go to phones)
}

// Early moves the timeline so a player whose sound comes out d late is heard on time.
func (s State) Early(d time.Duration) State {
	s.Pos += d.Seconds()
	return s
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
	Tracks   []Track  `json:"tracks,omitempty"`
	// Note: what just happened ("Kitchen paused"), shown briefly on every TV.
	Note   string `json:"note,omitempty"`
	NoteAt int64  `json:"noteAt,omitempty"`
	// What another TV needs to carry the party on: the Jellyfin item or channel, and the
	// Jellyfin server it's on.
	Source string `json:"source,omitempty"`
	Server string `json:"server,omitempty"`
	// URL: a streaming website's page for the title (kind "web": each TV opens it itself).
	URL string `json:"url,omitempty"`
	// Seq changes when the party moves on to another video (the queue): every TV reopens.
	Seq int `json:"seq,omitempty"`
	// Queue: what plays next, in order (anyone in the party can add).
	Queue []QueueItem `json:"queue,omitempty"`
	// Wall: the video wall's layout (0 = off); each member has its tile.
	WallCols int `json:"wallCols,omitempty"`
	WallRows int `json:"wallRows,omitempty"`
}

// QueueItem is one thing waiting to play in the party.
type QueueItem struct {
	Entry    string `json:"entry"` // this place in the queue
	Kind     string `json:"kind"`  // jellyfin
	Source   string `json:"source"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	Artwork  string `json:"artwork,omitempty"`
	By       string `json:"by,omitempty"` // the TV it was added from
}

// Successor is the TV that carries the party on when the host is gone: the one that joined
// first among those that can. "" when none can.
func (v View) Successor(gone string) string {
	for _, m := range v.Members {
		if m.ID != gone && m.CanHost && !m.Friend { // (the party stays in the house)
			return m.ID
		}
	}
	return ""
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
	InStep   = 0.003 // seconds: leave it alone…
	Settle   = 0.001 // …unless already catching up: then carry on until this close
	SeekOver = 0.15  // seconds behind: jump instead of catching up
	WaitOver = 0.04  // seconds ahead: pause that long instead of slowing down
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
		return Step{Speed: Nudge(diff)}
	}
}

// Nudge is the playback speed that closes a gap of diff seconds. It's one of a few fixed
// steps, so the speed changes rarely: every change makes the player rebuild its sound,
// which costs a little time and would cancel out a correction made in tiny steps. Smaller
// gaps get gentler steps, because a change reaches the speakers only after the sound
// already queued for them, and a strong one would overshoot.
func Nudge(diff float64) float64 {
	step := 0.002
	switch a := abs(diff); {
	case a > 0.02:
		step = MaxNudge
	case a > 0.004:
		step = 0.01
	}
	if diff > 0 {
		return 1 - step // ahead: slower
	}
	return 1 + step
}

// Diff is how far ahead (> 0) a player at pos is of the timeline at now.
func Diff(st State, now time.Time, pos float64) float64 {
	want := st.Pos
	if st.Playing {
		want += float64(now.UnixNano()-st.At) / 1e9
	}
	return pos - want
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

func clamp(x, lo, hi float64) float64 { return max(lo, min(hi, x)) }

// Smoother keeps the last few readings of how far a player is off, so one bad reading (the
// audio position the player reports jumps now and then) doesn't move anything.
type Smoother struct {
	vals []float64
	last State
}

// Add takes a reading for timeline st and says how far off the player really is, or false
// while there aren't enough readings yet. A new timeline (pause, seek…) starts afresh.
func (m *Smoother) Add(st State, diff float64) (float64, bool) {
	if st != m.last {
		m.vals, m.last = m.vals[:0], st
	}
	if abs(diff) > 0.5 { // far off (just joined, or a jump): act now
		m.vals = m.vals[:0]
		return diff, true
	}
	m.vals = append(m.vals, diff)
	if len(m.vals) > 5 {
		m.vals = m.vals[1:]
	}
	if len(m.vals) < 3 {
		return 0, false
	}
	return median(m.vals), true
}

// Reset forgets the readings (after this TV jumped or paused itself).
func (m *Smoother) Reset() { m.vals = m.vals[:0] }

func median(v []float64) float64 {
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}
