// Package cast receives casts from phone apps: DLNA/UPnP media renderer (BubbleUPnP, Windows
// "Cast to device", media servers) and DIAL (the YouTube app's "Cast to TV"). Both are found
// on the network through SSDP. The package talks to the rest of Hearth only through
// callbacks, so it can be tested on its own.
package cast

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"strings"
	"time"
)

const ssdpAddr = "239.255.255.250:1900"

// target is one thing we answer SSDP searches for (a device or service type).
type target struct {
	st       string // search target / notification type
	location string // path of the description, e.g. /dlna/desc.xml
	uuid     string // the device it belongs to
	enabled  func() bool
}

// SSDP advertises and answers searches for the receivers that are switched on.
type SSDP struct {
	Log     *slog.Logger
	Port    string        // hearthd's HTTP port
	LocalIP func() string // the LAN address phones can reach
	targets []target
}

// device advertises one root device (its uuid, rootdevice and the given types).
func (s *SSDP) device(uuid, location string, enabled func() bool, types ...string) {
	for _, st := range append([]string{"upnp:rootdevice", "uuid:" + uuid}, types...) {
		s.targets = append(s.targets, target{st, location, uuid, enabled})
	}
}

func usn(t target) string {
	if strings.HasPrefix(t.st, "uuid:") {
		return t.st
	}
	return "uuid:" + t.uuid + "::" + t.st
}

func (s *SSDP) url(path string) string {
	return "http://" + net.JoinHostPort(s.LocalIP(), s.Port) + path
}

// Run listens for M-SEARCH and sends NOTIFY alive every 10 minutes (and byebye on exit).
func (s *SSDP) Run(ctx context.Context) {
	group, _ := net.ResolveUDPAddr("udp4", ssdpAddr)
	conn, err := net.ListenMulticastUDP("udp4", nil, group)
	if err != nil {
		s.Log.Warn("casting discovery unavailable", "err", err)
		return
	}
	defer conn.Close()
	go func() { <-ctx.Done(); conn.Close() }()

	go func() {
		s.notify("ssdp:alive")
		t := time.NewTicker(10 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				s.notify("ssdp:byebye")
				return
			case <-t.C:
				s.notify("ssdp:alive")
			}
		}
	}()

	buf := make([]byte, 2048)
	for {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		req, err := http.ReadRequest(bufio.NewReader(bytes.NewReader(buf[:n])))
		if err != nil || req.Method != "M-SEARCH" || req.Header.Get("Man") != `"ssdp:discover"` {
			continue
		}
		st := req.Header.Get("St")
		for _, t := range s.targets {
			if t.enabled() && (st == "ssdp:all" || st == t.st) {
				go s.reply(from, t, st == "ssdp:all")
			}
		}
	}
}

// reply answers one search, after the random delay SSDP asks for (≤ 1 s here).
func (s *SSDP) reply(to *net.UDPAddr, t target, all bool) {
	time.Sleep(time.Duration(rand.IntN(800)) * time.Millisecond)
	c, err := net.DialUDP("udp4", nil, to)
	if err != nil {
		return
	}
	defer c.Close()
	msg := fmt.Sprintf("HTTP/1.1 200 OK\r\nCACHE-CONTROL: max-age=1800\r\nDATE: %s\r\nEXT:\r\nLOCATION: %s\r\n"+
		"SERVER: Linux/6 UPnP/1.0 Hearth/1.0\r\nST: %s\r\nUSN: %s\r\nBOOTID.UPNP.ORG: 1\r\n\r\n",
		time.Now().UTC().Format(http.TimeFormat), s.url(t.location), t.st, usn(t))
	_, _ = c.Write([]byte(msg))
}

func (s *SSDP) notify(nts string) {
	group, _ := net.ResolveUDPAddr("udp4", ssdpAddr)
	c, err := net.DialUDP("udp4", nil, group)
	if err != nil {
		return
	}
	defer c.Close()
	for _, t := range s.targets {
		if nts == "ssdp:alive" && !t.enabled() {
			continue
		}
		msg := fmt.Sprintf("NOTIFY * HTTP/1.1\r\nHOST: %s\r\nCACHE-CONTROL: max-age=1800\r\nLOCATION: %s\r\n"+
			"NT: %s\r\nNTS: %s\r\nSERVER: Linux/6 UPnP/1.0 Hearth/1.0\r\nUSN: %s\r\n\r\n",
			ssdpAddr, s.url(t.location), t.st, nts, usn(t))
		_, _ = c.Write([]byte(msg))
	}
}
