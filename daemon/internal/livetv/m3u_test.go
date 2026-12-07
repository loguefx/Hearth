package livetv

import (
	"strings"
	"testing"
	"time"
)

const sampleM3U = `#EXTM3U x-tvg-url="https://epg.example/us/guide.xml.gz,https://other/guide.xml"
#EXTINF:-1 tvg-id="00sReplay.us@SD" tvg-logo="https://img/x.png" group-title="Movies",00s Replay
https://jmp2.uk/plu-62ba60f059624e000781c436.m3u8
#EXTINF:-1 tvg-id="3ABNKids.us@SD" tvg-logo="https://i.imgur.com/z3npqO1.png" group-title="Animation;Kids;Religious",3ABN Kids (720p)
#EXTVLCOPT:http-user-agent=Mozilla
https://3abn.bozztv.com/3abn2/kids/playlist.m3u8
#EXTINF:-1 tvg-chno="7" tvg-name="News, Weather" ,
https://news.example/live.m3u8
`

func TestParseM3U(t *testing.T) {
	pl, err := ParseM3U(strings.NewReader(sampleM3U))
	if err != nil {
		t.Fatal(err)
	}
	if pl.Guide != "https://epg.example/us/guide.xml.gz" || len(pl.Entries) != 3 {
		t.Fatalf("%+v", pl)
	}
	e := pl.Entries[1]
	if e.Name != "3ABN Kids (720p)" || e.TvgID != "3ABNKids.us@SD" || e.Group != "Animation;Kids;Religious" || !strings.HasSuffix(e.URL, "kids/playlist.m3u8") {
		t.Fatalf("%+v", e)
	}
	if n := pl.Entries[2]; n.Name != "News, Weather" || n.Number != "7" {
		t.Fatalf("%+v", n)
	}
	for u, skip := range map[string]bool{
		pl.Entries[0].URL: true, // a redirector for Pluto TV
		e.URL:             true, // not a known official distributor
		"https://abcnews-livestreams.akamaized.net/out/v1/x/master.m3u8":  false,
		"https://cdn-uw2-prod.tsv2.amagi.tv/linear/channel/playlist.m3u8": false,
		"http://85.237.89.160/espn/index.m3u8":                            true, // an unofficial re-stream
	} {
		if FreeTVSkip(u) != skip {
			t.Errorf("%s: skip %v", u, !skip)
		}
	}
	if n := cleanName("ABC News Live 1 (1080p) [Geo-blocked]"); n != "ABC News Live 1" {
		t.Fatal(n)
	}
	if _, err := ParseM3U(strings.NewReader("<html>")); err == nil {
		t.Fatal("accepted HTML")
	}
}

func TestParseXMLTV(t *testing.T) {
	guide := `<?xml version="1.0"?><tv>
<channel id="3ABNKids.us@SD"><display-name>3ABN Kids</display-name></channel>
<programme start="20261207150000 +0000" stop="20261207160000 +0000" channel="3ABNKids.us@SD"><title>Story Time</title><sub-title>Ep 4</sub-title><desc>Tales.</desc></programme>
<programme start="20261208150000 +0000" stop="20261208160000 +0000" channel="3ABNKids.us@SD"><title>Too late</title></programme>
<programme start="20261207150000 +0000" stop="20261207160000 +0000" channel="Other.us"><title>Not ours</title></programme>
</tv>`
	from := time.Date(2026, 12, 7, 14, 0, 0, 0, time.UTC)
	ps, err := ParseXMLTV(strings.NewReader(guide), map[string]string{"3ABNKids.us@SD": "m3u:free:1"}, from, from.Add(6*time.Hour))
	if err != nil || len(ps) != 1 {
		t.Fatal(err, ps)
	}
	p := ps[0]
	if p.ChannelID != "m3u:free:1" || p.Title != "Story Time" || p.Episode != "Ep 4" || p.Start.Hour() != 15 || p.End.Sub(p.Start) != time.Hour {
		t.Fatalf("%+v", p)
	}
}
