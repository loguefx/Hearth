package livetv

// HDHomeRun network tuners (SiliconDust): found with their UDP discovery broadcast, or by
// address; channels from the tuner's lineup.json; the guide from SiliconDust's own guide
// service (the same the HDHomeRun app uses), for the tuner's DeviceAuth.

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

type Device struct {
	ID         string `json:"DeviceID"`
	Name       string `json:"FriendlyName"`
	Model      string `json:"ModelNumber"`
	Auth       string `json:"DeviceAuth"`
	BaseURL    string `json:"BaseURL"`
	LineupURL  string `json:"LineupURL"`
	TunerCount int    `json:"TunerCount"`
}

const (
	hdTypeDiscoverReq = 0x0002
	hdTypeDiscoverRpy = 0x0003
	hdTagDeviceType   = 0x01
	hdTagDeviceID     = 0x02
	hdTagBaseURL      = 0x2A
	hdDeviceTuner     = 0x00000001
	hdWildcard        = 0xFFFFFFFF
)

// discoverPacket builds the discovery request: tuners, any device id.
func discoverPacket() []byte {
	var payload bytes.Buffer
	for _, t := range [][2]uint32{{hdTagDeviceType, hdDeviceTuner}, {hdTagDeviceID, hdWildcard}} {
		payload.WriteByte(byte(t[0]))
		payload.WriteByte(4)
		_ = binary.Write(&payload, binary.BigEndian, t[1])
	}
	return frame(hdTypeDiscoverReq, payload.Bytes())
}

func frame(typ uint16, payload []byte) []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.BigEndian, typ)
	_ = binary.Write(&b, binary.BigEndian, uint16(len(payload)))
	b.Write(payload)
	_ = binary.Write(&b, binary.LittleEndian, crc32.ChecksumIEEE(b.Bytes()))
	return b.Bytes()
}

// parseReply reads a discovery reply: the device id and its web address.
func parseReply(p []byte) (id, base string, ok bool) {
	if len(p) < 8 || binary.BigEndian.Uint16(p) != hdTypeDiscoverRpy {
		return "", "", false
	}
	n := int(binary.BigEndian.Uint16(p[2:]))
	if len(p) < 4+n+4 || crc32.ChecksumIEEE(p[:4+n]) != binary.LittleEndian.Uint32(p[4+n:]) {
		return "", "", false
	}
	tags := p[4 : 4+n]
	for len(tags) >= 2 {
		tag, l := tags[0], int(tags[1])
		hdr := 2
		if l&0x80 != 0 { // two-byte length
			if len(tags) < 3 {
				break
			}
			l = (l & 0x7F) | int(tags[2])<<7
			hdr = 3
		}
		if len(tags) < hdr+l {
			break
		}
		v := tags[hdr : hdr+l]
		switch tag {
		case hdTagDeviceID:
			if l == 4 {
				id = fmt.Sprintf("%08X", binary.BigEndian.Uint32(v))
			}
		case hdTagBaseURL:
			base = string(v)
		}
		tags = tags[hdr+l:]
	}
	return id, base, id != ""
}

// Discover finds HDHomeRun tuners on the local network.
func Discover(ctx context.Context, wait time.Duration) []string {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return nil
	}
	defer conn.Close()
	pkt := discoverPacket()
	_, _ = conn.WriteToUDP(pkt, &net.UDPAddr{IP: net.IPv4bcast, Port: 65001})
	// Also each interface's own broadcast address (some networks drop 255.255.255.255).
	if ifs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range ifs {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() {
				b := make(net.IP, 4)
				for i := range b {
					b[i] = n.IP.To4()[i] | ^n.Mask[len(n.Mask)-4+i]
				}
				_, _ = conn.WriteToUDP(pkt, &net.UDPAddr{IP: b, Port: 65001})
			}
		}
	}
	_ = conn.SetReadDeadline(time.Now().Add(wait))
	var found []string
	buf := make([]byte, 1500)
	for {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			return found
		}
		if _, base, ok := parseReply(buf[:n]); ok {
			if base == "" {
				base = "http://" + from.IP.String()
			}
			found = append(found, base)
		}
	}
}

// HDHomeRun is one tuner.
type HDHomeRun struct {
	HTTP *http.Client
	Base string // "http://192.168.1.50"
	// GuideURL is SiliconDust's guide service (a variable for tests).
	GuideURL string

	mu  sync.Mutex
	dev Device
	at  time.Time
}

func NewHDHomeRun(base string) *HDHomeRun {
	if !strings.Contains(base, "://") {
		base = "http://" + base
	}
	guide := "https://api.hdhomerun.com/api/guide.php"
	if v := os.Getenv("HEARTH_HDHR_GUIDE"); v != "" { // tests
		guide = v
	}
	return &HDHomeRun{HTTP: &http.Client{Timeout: 8 * time.Second}, Base: strings.TrimRight(base, "/"), GuideURL: guide}
}

func (h *HDHomeRun) Name() string { return "HDHomeRun" }

func (h *HDHomeRun) get(ctx context.Context, u string, out any) error {
	req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
	resp, err := h.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("%s: %s", u, resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// Device describes the tuner (cached for a minute; DeviceAuth changes over time).
func (h *HDHomeRun) Device(ctx context.Context) (Device, error) {
	h.mu.Lock()
	if time.Since(h.at) < time.Minute && h.dev.ID != "" {
		d := h.dev
		h.mu.Unlock()
		return d, nil
	}
	h.mu.Unlock()
	var d Device
	if err := h.get(ctx, h.Base+"/discover.json", &d); err != nil {
		return d, err
	}
	if d.LineupURL == "" {
		d.LineupURL = h.Base + "/lineup.json"
	}
	h.mu.Lock()
	h.dev, h.at = d, time.Now()
	h.mu.Unlock()
	return d, nil
}

type lineupEntry struct {
	GuideNumber string `json:"GuideNumber"`
	GuideName   string `json:"GuideName"`
	URL         string `json:"URL"`
	HD          int    `json:"HD"`
	DRM         int    `json:"DRM"`
}

func (h *HDHomeRun) lineup(ctx context.Context) (Device, []lineupEntry, error) {
	d, err := h.Device(ctx)
	if err != nil {
		return d, nil, err
	}
	var l []lineupEntry
	return d, l, h.get(ctx, d.LineupURL, &l)
}

func (h *HDHomeRun) Channels(ctx context.Context) ([]Channel, error) {
	d, l, err := h.lineup(ctx)
	if err != nil {
		return nil, err
	}
	var out []Channel
	for _, e := range l {
		if e.DRM == 1 || e.URL == "" { // encrypted cable channels can't be played
			continue
		}
		out = append(out, Channel{ID: "hd:" + d.ID + ":" + e.GuideNumber, Number: e.GuideNumber, Name: e.GuideName, HD: e.HD == 1, Source: "HDHomeRun"})
	}
	return out, nil
}

func (h *HDHomeRun) Guide(ctx context.Context, from, to time.Time) ([]Program, error) {
	d, err := h.Device(ctx)
	if err != nil {
		return nil, err
	}
	if d.Auth == "" {
		return nil, nil
	}
	var g []struct {
		GuideNumber string `json:"GuideNumber"`
		ImageURL    string `json:"ImageURL"`
		Guide       []struct {
			Start    int64  `json:"StartTime"`
			End      int64  `json:"EndTime"`
			Title    string `json:"Title"`
			Episode  string `json:"EpisodeTitle"`
			Synopsis string `json:"Synopsis"`
			Image    string `json:"ImageURL"`
		} `json:"Guide"`
	}
	q := url.Values{"DeviceAuth": {d.Auth}, "Start": {fmt.Sprint(from.Unix())}}
	if err := h.get(ctx, h.GuideURL+"?"+q.Encode(), &g); err != nil {
		return nil, err
	}
	var out []Program
	for _, c := range g {
		ch := "hd:" + d.ID + ":" + c.GuideNumber
		for _, p := range c.Guide {
			s, e := time.Unix(p.Start, 0), time.Unix(p.End, 0)
			if !e.After(from) || !s.Before(to) {
				continue
			}
			out = append(out, Program{ID: fmt.Sprintf("%s@%d", ch, p.Start), ChannelID: ch, Title: p.Title, Episode: p.Episode,
				Summary: p.Synopsis, Image: p.Image, Start: s, End: e})
		}
	}
	return out, nil
}

func (h *HDHomeRun) Stream(ctx context.Context, ch Channel) (string, func(), error) {
	_, l, err := h.lineup(ctx)
	if err != nil {
		return "", nil, err
	}
	for _, e := range l {
		if strings.HasSuffix(ch.ID, ":"+e.GuideNumber) {
			return e.URL, func() {}, nil
		}
	}
	return "", nil, fmt.Errorf("channel %s isn't in the tuner's lineup", ch.Number)
}
