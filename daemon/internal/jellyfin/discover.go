package jellyfin

import (
	"context"
	"encoding/json"
	"net"
	"slices"
	"strings"
	"time"
)

// Server is a Jellyfin server found on the local network.
type Server struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	ID      string `json:"id"`
}

// Discover asks the local network for Jellyfin servers (Jellyfin's own discovery:
// a UDP broadcast to port 7359, each server answers with its address).
func Discover(ctx context.Context, wait time.Duration) []Server {
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return nil
	}
	defer conn.Close()
	msg := []byte("who is JellyfinServer?")
	for _, dst := range broadcastAddrs() {
		_, _ = conn.WriteToUDP(msg, &net.UDPAddr{IP: dst, Port: 7359})
	}
	deadline := time.Now().Add(wait)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetReadDeadline(deadline)
	var out []Server
	buf := make([]byte, 2048)
	for {
		n, _, err := conn.ReadFromUDP(buf)
		if err != nil {
			break
		}
		if s, ok := parseReply(buf[:n]); ok && !slices.ContainsFunc(out, func(x Server) bool { return x.ID == s.ID }) {
			out = append(out, s)
		}
	}
	return out
}

func parseReply(b []byte) (Server, bool) {
	var r struct{ Address, Id, Name string }
	if json.Unmarshal(b, &r) != nil || r.Address == "" {
		return Server{}, false
	}
	return Server{Name: r.Name, Address: strings.TrimRight(r.Address, "/"), ID: r.Id}, true
}

// broadcastAddrs is the global broadcast plus each IPv4 network's own broadcast
// address (some routers drop 255.255.255.255).
func broadcastAddrs() []net.IP {
	out := []net.IP{net.IPv4bcast}
	ifaces, _ := net.Interfaces()
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 || ifc.Flags&net.FlagBroadcast == 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil {
				continue
			}
			ip, mask := n.IP.To4(), net.IP(n.Mask).To4()
			if mask == nil {
				continue
			}
			b := make(net.IP, 4)
			for i := range b {
				b[i] = ip[i] | ^mask[i]
			}
			out = append(out, b)
		}
	}
	return out
}
