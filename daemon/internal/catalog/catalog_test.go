package catalog

import "testing"

func TestForHost(t *testing.T) {
	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"www.netflix.com":    "netflix",
		"tv.youtube.com":     "youtube-tv",
		"www.youtube.com":    "youtube",
		"m.youtube.com":      "youtube",
		"www.disneyplus.com": "disney-plus",
		"play.max.com":       "hbo-max",
	}
	for host, want := range cases {
		a, ok := c.ForHost(host)
		if !ok || a.ID != want {
			t.Errorf("ForHost(%q) = %q, %v; want %q", host, a.ID, ok, want)
		}
	}
	for _, host := range []string{"evil.com", "netflix.com.evil.com", "notnetflix.com"} {
		if a, ok := c.ForHost(host); ok {
			t.Errorf("ForHost(%q) matched %q; want no match", host, a.ID)
		}
	}
}

func TestOfficialCatalogIsValid(t *testing.T) {
	c, _ := New()
	seen := map[string]bool{}
	for _, a := range c.All() {
		if seen[a.ID] {
			t.Errorf("duplicate id %q", a.ID)
		}
		seen[a.ID] = true
		if a.Name == "" || a.Color == "" || a.Ink == "" || a.MaxQuality == "" {
			t.Errorf("%s: missing name/color/ink/maxQuality", a.ID)
		}
		if (a.Kind == "web" || a.Kind == "leanback") && a.URL == "" {
			t.Errorf("%s: web app without URL", a.ID)
		}
	}
}
