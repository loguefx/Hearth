package jellyfin

// Live TV: channels, the guide, opening a channel's stream, and recordings (timers), as
// Jellyfin's own Live TV (its tuners and guide) provides them.

import (
	"context"
	"fmt"
	"net/url"
	"time"
)

type LiveChannel struct {
	ID        string            `json:"Id"`
	Name      string            `json:"Name"`
	Number    string            `json:"ChannelNumber"`
	ImageTags map[string]string `json:"ImageTags"`
}

type LiveProgram struct {
	ID        string    `json:"Id"`
	ChannelID string    `json:"ChannelId"`
	Name      string    `json:"Name"`
	Episode   string    `json:"EpisodeTitle"`
	Overview  string    `json:"Overview"`
	Start     time.Time `json:"StartDate"`
	End       time.Time `json:"EndDate"`
	TimerID   string    `json:"TimerId"`
}

type LiveTimer struct {
	ID          string    `json:"Id"`
	ProgramID   string    `json:"ProgramId"`
	ChannelID   string    `json:"ChannelId"`
	ChannelName string    `json:"ChannelName"`
	Name        string    `json:"Name"`
	Start       time.Time `json:"StartDate"`
	End         time.Time `json:"EndDate"`
	Status      string    `json:"Status"` // New | InProgress | Completed | Cancelled | ...
}

func (c *Client) LiveChannels(ctx context.Context) ([]LiveChannel, error) {
	var r struct{ Items []LiveChannel }
	err := c.do(ctx, "GET", "/LiveTv/Channels?UserId="+c.settings.Get().Jellyfin.UserID+"&EnableImages=true&SortBy=SortName", nil, &r)
	return r.Items, err
}

func (c *Client) LivePrograms(ctx context.Context, from, to time.Time) ([]LiveProgram, error) {
	var r struct{ Items []LiveProgram }
	q := url.Values{
		"UserId": {c.settings.Get().Jellyfin.UserID}, "MinEndDate": {from.UTC().Format(time.RFC3339)},
		"MaxStartDate": {to.UTC().Format(time.RFC3339)}, "Fields": {"Overview"}, "Limit": {"3000"}, "SortBy": {"StartDate"},
	}
	err := c.do(ctx, "GET", "/LiveTv/Programs?"+q.Encode(), nil, &r)
	return r.Items, err
}

// LiveOpen opens a channel's stream on the server: the URL to play it (the tuner's own
// stream, not re-encoded) and the live stream to close afterwards.
func (c *Client) LiveOpen(ctx context.Context, channelID string) (stream, liveStreamID string, err error) {
	var r struct {
		MediaSources []struct {
			ID           string `json:"Id"`
			LiveStreamID string `json:"LiveStreamId"`
		}
		ErrorCode string
	}
	uid := c.settings.Get().Jellyfin.UserID
	profile := map[string]any{"DeviceProfile": map[string]any{
		"MaxStreamingBitrate": 200_000_000,
		"DirectPlayProfiles":  []map[string]string{{"Type": "Video"}, {"Type": "Audio"}},
	}}
	if err := c.do(ctx, "POST", "/Items/"+url.PathEscape(channelID)+"/PlaybackInfo?UserId="+uid+"&AutoOpenLiveStream=true&IsPlayback=true", profile, &r); err != nil {
		return "", "", err
	}
	if r.ErrorCode != "" || len(r.MediaSources) == 0 {
		return "", "", fmt.Errorf("the server couldn't tune the channel (%s)", r.ErrorCode)
	}
	m := r.MediaSources[0]
	j := c.settings.Get().Jellyfin
	q := url.Values{"static": {"true"}, "MediaSourceId": {m.ID}, "LiveStreamId": {m.LiveStreamID}, "api_key": {j.Token}}
	return j.Server + "/Videos/" + url.PathEscape(channelID) + "/stream?" + q.Encode(), m.LiveStreamID, nil
}

func (c *Client) LiveClose(ctx context.Context, liveStreamID string) error {
	return c.do(ctx, "POST", "/LiveStreams/Close?liveStreamId="+url.QueryEscape(liveStreamID), nil, nil)
}

// Record sets a recording for one programme (the server's default padding).
func (c *Client) Record(ctx context.Context, programID string) error {
	var def map[string]any
	if err := c.do(ctx, "GET", "/LiveTv/Timers/Defaults?programId="+url.QueryEscape(programID), nil, &def); err != nil {
		return err
	}
	return c.do(ctx, "POST", "/LiveTv/Timers", def, nil)
}

func (c *Client) Timers(ctx context.Context) ([]LiveTimer, error) {
	var r struct{ Items []LiveTimer }
	err := c.do(ctx, "GET", "/LiveTv/Timers", nil, &r)
	return r.Items, err
}

func (c *Client) CancelTimer(ctx context.Context, id string) error {
	return c.do(ctx, "DELETE", "/LiveTv/Timers/"+url.PathEscape(id), nil, nil)
}
