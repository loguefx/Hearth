package jellyfin

// SyncPlay: Jellyfin's "watch together". Everyone in a group plays the same thing; the
// server tells each player when to pause, seek or play, as a time on the server's clock,
// so pauses and seeks happen at the same moment everywhere. Works with Jellyfin's own apps
// too, so a friend can join from a phone, TV or browser.

import (
	"context"
	"sync"
	"time"
)

// Group is one watch party on the server.
type Group struct {
	ID           string   `json:"GroupId"`
	Name         string   `json:"GroupName"`
	State        string   `json:"State"` // Idle | Waiting | Paused | Playing
	Participants []string `json:"Participants"`
}

func (c *Client) SyncList(ctx context.Context) ([]Group, error) {
	var g []Group
	err := c.do(ctx, "GET", "/SyncPlay/List", nil, &g)
	return g, err
}

func (c *Client) SyncNew(ctx context.Context, name string) error {
	return c.do(ctx, "POST", "/SyncPlay/New", map[string]string{"GroupName": name}, nil)
}

func (c *Client) SyncJoin(ctx context.Context, id string) error {
	return c.do(ctx, "POST", "/SyncPlay/Join", map[string]string{"GroupId": id}, nil)
}

func (c *Client) SyncLeave(ctx context.Context) error {
	return c.do(ctx, "POST", "/SyncPlay/Leave", nil, nil)
}

// SyncQueue starts itemID for the whole group at start seconds.
func (c *Client) SyncQueue(ctx context.Context, itemID string, start float64) error {
	return c.do(ctx, "POST", "/SyncPlay/SetNewQueue", map[string]any{
		"PlayingQueue": []string{itemID}, "PlayingItemPosition": 0, "StartPositionTicks": int64(start * ticksPerSecond)}, nil)
}

func (c *Client) SyncPause(ctx context.Context) error {
	return c.do(ctx, "POST", "/SyncPlay/Pause", nil, nil)
}
func (c *Client) SyncUnpause(ctx context.Context) error {
	return c.do(ctx, "POST", "/SyncPlay/Unpause", nil, nil)
}

func (c *Client) SyncSeek(ctx context.Context, pos float64) error {
	return c.do(ctx, "POST", "/SyncPlay/Seek", map[string]int64{"PositionTicks": int64(pos * ticksPerSecond)}, nil)
}

// SyncReady tells the group this player is loaded at pos (or Buffering when it isn't).
func (c *Client) SyncReady(ctx context.Context, ready bool, playlistItemID string, pos float64, playing bool, serverNow time.Time) error {
	path := "/SyncPlay/Ready"
	if !ready {
		path = "/SyncPlay/Buffering"
	}
	return c.do(ctx, "POST", path, map[string]any{"When": serverNow.UTC().Format(time.RFC3339Nano),
		"PositionTicks": int64(pos * ticksPerSecond), "IsPlaying": playing, "PlaylistItemId": playlistItemID}, nil)
}

func (c *Client) SyncPing(ctx context.Context, ms int64) error {
	return c.do(ctx, "POST", "/SyncPlay/Ping", map[string]int64{"Ping": ms}, nil)
}

// Clock compares this box's clock with the server's (NTP-style), so commands for "at
// 20:31:05.200 server time" happen at the right moment here.
type Clock struct {
	mu     sync.Mutex
	offset time.Duration // server - local
	rtt    time.Duration
}

func (k *Clock) Now() time.Time {
	k.mu.Lock()
	defer k.mu.Unlock()
	return time.Now().Add(k.offset)
}

func (k *Clock) RTT() time.Duration {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.rtt
}

// Local converts a server time to this box's clock.
func (k *Clock) Local(server time.Time) time.Time {
	k.mu.Lock()
	defer k.mu.Unlock()
	return server.Add(-k.offset)
}

// Measure takes the best of a few samples (the one with the shortest round trip).
func (k *Clock) Measure(ctx context.Context, c *Client) error {
	best := time.Duration(-1)
	var bestOff time.Duration
	for i := 0; i < 4; i++ {
		var r struct {
			Recv time.Time `json:"RequestReceptionTime"`
			Send time.Time `json:"ResponseTransmissionTime"`
		}
		t0 := time.Now()
		if err := c.do(ctx, "GET", "/GetUtcTime", nil, &r); err != nil {
			return err
		}
		t3 := time.Now()
		rtt := t3.Sub(t0) - r.Send.Sub(r.Recv)
		off := (r.Recv.Sub(t0) + r.Send.Sub(t3)) / 2
		if best < 0 || rtt < best {
			best, bestOff = rtt, off
		}
	}
	k.mu.Lock()
	k.offset, k.rtt = bestOff, best
	k.mu.Unlock()
	return nil
}
