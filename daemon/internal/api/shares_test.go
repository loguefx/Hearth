package api

import "testing"

func TestSplitShareAddress(t *testing.T) {
	for _, c := range []struct{ in, path, host, folder string }{
		{`\\nas\Films`, "", "nas", "Films"},
		{"//nas.local/Media/Films", "", "nas.local", "Media/Films"},
		{"smb://192.168.1.20/films/", "", "192.168.1.20", "films"},
		{"nfs://nas/volume1/video", "", "nas", "volume1/video"},
		{"nas", "Films", "nas", "Films"},
		{"smb://nas/Other", "Films", "nas", "Films"},
	} {
		h, f := splitShareAddress(c.in, c.path)
		if h != c.host || f != c.folder {
			t.Errorf("%q,%q → %q,%q; want %q,%q", c.in, c.path, h, f, c.host, c.folder)
		}
	}
	for _, bad := range []string{"nas;reboot", "nas$(id)", "a b"} {
		if shareServerRe.MatchString(bad) {
			t.Errorf("server %q accepted", bad)
		}
	}
}
