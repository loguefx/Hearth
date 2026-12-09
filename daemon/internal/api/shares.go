package api

// Network folders: SMB (Windows, Mac, most NAS boxes) and NFS shares, read-only, shown in
// Local Files next to USB drives. Mounting is done as root by /usr/lib/hearth/share-mount
// (hearth-share@<id>.service), from a small file Hearth writes for each folder.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"hearth/internal/config"
	"hearth/internal/media"
)

var (
	shareServerRe = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,253}$`)
	sharePathRe   = regexp.MustCompile(`^[A-Za-z0-9 ._/$@+-]{1,255}$`)
	shareIDRe     = regexp.MustCompile(`^[a-z0-9]{1,16}$`)
	shareErrDir   = "/run/hearth-shares"
)

type shareInfo struct {
	config.ShareDef
	Mounted bool   `json:"mounted"`
	Error   string `json:"error,omitempty"`
}

func (s *Server) sharesDir() string { return filepath.Join(s.DataDir, "shares") }

func shareMountPoint(id string) string { return filepath.Join(media.NetDir, id) }

// mounted reports whether a path is a mount point right now.
func mounted(path string) bool {
	b, err := os.ReadFile("/proc/self/mounts")
	if err != nil {
		return false
	}
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) > 1 && strings.ReplaceAll(f[1], `\040`, " ") == path {
			return true
		}
	}
	return false
}

// ShareRoots: the network folders that are mounted, named for Local Files.
func (s *Server) ShareRoots() []media.Entry {
	var out []media.Entry
	for _, sh := range s.Settings.Get().Shares {
		if p := shareMountPoint(sh.ID); mounted(p) {
			out = append(out, media.Entry{Name: "Network · " + sh.Name, Path: p, Dir: true})
		}
	}
	return out
}

func (s *Server) mediaRoots() []media.Entry {
	return media.Roots(s.Settings.Get().MediaDirs, s.ShareRoots()...)
}

func shareUnit(id string) string { return "hearth-share@" + id + ".service" }

func (s *Server) shareList() []shareInfo {
	var out []shareInfo
	for _, sh := range s.Settings.Get().Shares {
		in := shareInfo{ShareDef: sh, Mounted: mounted(shareMountPoint(sh.ID))}
		if !in.Mounted {
			if b, err := os.ReadFile(filepath.Join(shareErrDir, sh.ID+".err")); err == nil {
				in.Error = strings.TrimSpace(string(b))
			}
		}
		out = append(out, in)
	}
	return out
}

func (s *Server) sharesGet(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"shares": s.shareList(), "canMount": !s.Dev})
}

// writeShareFiles writes what the root helper reads: <id>.conf and, with a sign-in, <id>.cred.
func (s *Server) writeShareFiles(sh config.ShareDef, password string) error {
	dir := s.sharesDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	conf := fmt.Sprintf("KIND=%s\nSERVER=%s\nSHARE=%s\n", sh.Kind, sh.Server, sh.Path)
	if err := writeFileAtomic(filepath.Join(dir, sh.ID+".conf"), []byte(conf)); err != nil {
		return err
	}
	cred := filepath.Join(dir, sh.ID+".cred")
	if sh.Kind != "smb" || sh.User == "" {
		_ = os.Remove(cred)
		return nil
	}
	user, domain := sh.User, ""
	if d, u, ok := strings.Cut(sh.User, `\`); ok {
		domain, user = d, u
	}
	c := "username=" + user + "\npassword=" + password + "\n"
	if domain != "" {
		c += "domain=" + domain + "\n"
	}
	return writeFileAtomic(cred, []byte(c))
}

// splitShareAddress: a whole address pasted into the server box (\\nas\Films,
// //nas/Films, smb://nas/Films, nfs://nas/export) becomes server + folder.
func splitShareAddress(server, path string) (string, string) {
	a := strings.ReplaceAll(strings.TrimSpace(server), `\`, "/")
	if _, after, ok := strings.Cut(a, "://"); ok {
		a = after
	} else {
		a = strings.TrimPrefix(a, "//")
	}
	host, rest, _ := strings.Cut(a, "/")
	if path == "" {
		path = strings.Trim(rest, "/")
	}
	return host, path
}

// mountShare starts its unit and waits until it's mounted or failed.
func (s *Server) mountShare(ctx context.Context, id string) error {
	if s.Dev {
		return errors.New("network folders are mounted on the device; in dev mode, mount it on your PC and it shows under its folder")
	}
	ctx, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemctl", "restart", shareUnit(id)).CombinedOutput()
	if mounted(shareMountPoint(id)) {
		return nil
	}
	if b, rerr := os.ReadFile(filepath.Join(shareErrDir, id+".err")); rerr == nil {
		return errors.New(strings.TrimSpace(string(b)))
	}
	if err != nil {
		return fmt.Errorf("couldn't open it: %s", strings.TrimSpace(string(out)))
	}
	return errors.New("couldn't open it")
}

func (s *Server) shareAdd(w http.ResponseWriter, r *http.Request) {
	var req struct {
		config.ShareDef
		Password string `json:"password"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	sh := req.ShareDef
	sh.Server, sh.Path, sh.User, sh.Name = strings.TrimSpace(sh.Server), strings.Trim(strings.TrimSpace(sh.Path), "/"), strings.TrimSpace(sh.User), strings.TrimSpace(sh.Name)
	sh.Server, sh.Path = splitShareAddress(sh.Server, sh.Path)
	switch {
	case sh.Kind != "smb" && sh.Kind != "nfs":
		jsonErr(w, http.StatusBadRequest, "pick SMB or NFS")
		return
	case !shareServerRe.MatchString(sh.Server):
		jsonErr(w, http.StatusBadRequest, "enter the server's name or address, like nas.local or 192.168.1.20")
		return
	case !sharePathRe.MatchString(sh.Path) || strings.Contains(sh.Path, ".."):
		jsonErr(w, http.StatusBadRequest, "enter the shared folder's name, like Films")
		return
	case strings.ContainsAny(req.Password+sh.User, "\n\r"):
		jsonErr(w, http.StatusBadRequest, "the user name or password has a line break in it")
		return
	}
	if sh.Name == "" {
		sh.Name = filepath.Base(sh.Path)
	}
	if sh.Kind == "nfs" {
		sh.User = ""
	}
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	sh.ID = hex.EncodeToString(b)
	if err := s.writeShareFiles(sh, req.Password); err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if _, err := s.Settings.Update(func(st *config.Settings) error {
		if len(st.Shares) >= 20 {
			return errors.New("that's enough network folders")
		}
		st.Shares = append(st.Shares, sh)
		return nil
	}); err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	err := s.mountShare(r.Context(), sh.ID)
	res := map[string]any{"share": sh, "mounted": err == nil}
	if err != nil {
		res["error"] = err.Error()
	}
	writeJSON(w, res)
}

func (s *Server) shareRemove(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if !readJSON(w, r, &req) || !shareIDRe.MatchString(req.ID) {
		if req.ID != "" {
			jsonErr(w, http.StatusBadRequest, "no such folder")
		}
		return
	}
	if !s.Dev {
		_ = exec.Command("systemctl", "stop", shareUnit(req.ID)).Run()
	}
	_ = os.Remove(filepath.Join(s.sharesDir(), req.ID+".conf"))
	_ = os.Remove(filepath.Join(s.sharesDir(), req.ID+".cred"))
	_, err := s.Settings.Update(func(st *config.Settings) error {
		st.Shares = slices.DeleteFunc(st.Shares, func(x config.ShareDef) bool { return x.ID == req.ID })
		return nil
	})
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, map[string]any{"shares": s.shareList()})
}

func (s *Server) shareRetry(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if !readJSON(w, r, &req) || !shareIDRe.MatchString(req.ID) {
		return
	}
	if err := s.mountShare(r.Context(), req.ID); err != nil {
		jsonErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, map[string]any{"shares": s.shareList()})
}

// MountShares mounts every network folder (at start; the network may take a moment).
func (s *Server) MountShares() {
	if s.Dev {
		return
	}
	for _, sh := range s.Settings.Get().Shares {
		go func(id string) {
			for i := 0; i < 3; i++ {
				if s.mountShare(context.Background(), id) == nil {
					return
				}
				time.Sleep(20 * time.Second)
			}
		}(sh.ID)
	}
}
