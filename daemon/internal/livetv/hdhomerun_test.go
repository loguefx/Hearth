package livetv

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func TestDiscoverPacket(t *testing.T) {
	p := discoverPacket()
	// type 2, length 12, two tags, CRC over the rest (little endian).
	want := []byte{0, 2, 0, 12, 1, 4, 0, 0, 0, 1, 2, 4, 0xFF, 0xFF, 0xFF, 0xFF}
	if !bytes.Equal(p[:16], want) || binary.LittleEndian.Uint32(p[16:]) != crc32.ChecksumIEEE(want) {
		t.Fatalf("% x", p)
	}
}

func TestParseReply(t *testing.T) {
	var pl bytes.Buffer
	pl.Write([]byte{hdTagDeviceType, 4, 0, 0, 0, 1})
	pl.Write([]byte{hdTagDeviceID, 4, 0x10, 0x5A, 0x3B, 0x2C})
	base := "http://192.168.1.50:80"
	pl.Write([]byte{hdTagBaseURL, byte(len(base))})
	pl.WriteString(base)
	id, got, ok := parseReply(frame(hdTypeDiscoverRpy, pl.Bytes()))
	if !ok || id != "105A3B2C" || got != base {
		t.Fatal(id, got, ok)
	}
	bad := frame(hdTypeDiscoverRpy, pl.Bytes())
	bad[6] ^= 1
	if _, _, ok := parseReply(bad); ok {
		t.Fatal("bad CRC accepted")
	}
}

func TestHDHomeRun(t *testing.T) {
	now := time.Now().Truncate(time.Hour)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/discover.json":
			w.Write([]byte(`{"FriendlyName":"HDHomeRun FLEX 4K","DeviceID":"105A3B2C","DeviceAuth":"abc","BaseURL":"` + srv.URL + `","LineupURL":"` + srv.URL + `/lineup.json","TunerCount":4}`))
		case "/lineup.json":
			w.Write([]byte(`[{"GuideNumber":"11.1","GuideName":"KNTV","URL":"http://t/auto/v11.1","HD":1},
				{"GuideNumber":"4.1","GuideName":"KRON","URL":"http://t/auto/v4.1"},
				{"GuideNumber":"99","GuideName":"Locked","URL":"http://t/auto/v99","DRM":1}]`))
		case "/guide":
			if r.URL.Query().Get("DeviceAuth") != "abc" {
				http.Error(w, "auth", 403)
				return
			}
			w.Write([]byte(`[{"GuideNumber":"4.1","Guide":[{"StartTime":` + itoa(now.Unix()) + `,"EndTime":` + itoa(now.Add(30*time.Minute).Unix()) + `,"Title":"News at 4","Synopsis":"Local news."},
				{"StartTime":` + itoa(now.Add(5*time.Hour).Unix()) + `,"EndTime":` + itoa(now.Add(6*time.Hour).Unix()) + `,"Title":"Later"}]}]`))
		}
	}))
	defer srv.Close()
	h := NewHDHomeRun(srv.URL)
	h.GuideURL = srv.URL + "/guide"
	ctx := context.Background()
	chs, err := h.Channels(ctx)
	if err != nil || len(chs) != 2 {
		t.Fatal(chs, err)
	}
	SortChannels(chs)
	if chs[0].Number != "4.1" || chs[1].ID != "hd:105A3B2C:11.1" || !chs[1].HD {
		t.Fatalf("%+v", chs)
	}
	g, err := h.Guide(ctx, now, now.Add(3*time.Hour))
	if err != nil || len(g) != 1 || g[0].Title != "News at 4" || g[0].ChannelID != "hd:105A3B2C:4.1" {
		t.Fatalf("%+v %v", g, err)
	}
	u, _, err := h.Stream(ctx, chs[1])
	if err != nil || u != "http://t/auto/v11.1" {
		t.Fatal(u, err)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
