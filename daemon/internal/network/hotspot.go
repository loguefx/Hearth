package network

// Setup hotspot: a new Hearth with no network makes its own Wi-Fi ("Hearth-Setup-1234"),
// so a phone can join it and set the TV up, Wi-Fi password included. NetworkManager's
// shared mode gives the TV 10.42.0.1 and hands out addresses; Hearth's dnsmasq snippet
// (/etc/NetworkManager/dnsmasq-shared.d/hearth-setup.conf) answers every name with the TV,
// so the phone's "is there internet?" check opens the setup page by itself.

import (
	"context"
	"crypto/rand"
	"fmt"
	"math/big"
	"strings"
	"sync"
)

const hotspotConn = "hearth-setup"

// HotspotIP is the TV's address on its setup network.
const HotspotIP = "10.42.0.1"

var (
	scanMu   sync.Mutex
	lastScan []Network // the radio can't scan while it's a hotspot: remember the last list
)

// LastScan is the networks seen before the hotspot started.
func LastScan() []Network {
	scanMu.Lock()
	defer scanMu.Unlock()
	return append([]Network(nil), lastScan...)
}

func remember(list []Network) {
	scanMu.Lock()
	lastScan = list
	scanMu.Unlock()
}

func randDigits(n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		d, _ := rand.Int(rand.Reader, big.NewInt(10))
		b.WriteByte(byte('0' + d.Int64()))
	}
	return b.String()
}

// Hotspot starts the setup network and returns its name and password.
func Hotspot(ctx context.Context) (ssid, password string, err error) {
	if list, err := Scan(ctx); err == nil { // what the phone will choose from
		remember(list)
	}
	ssid = "Hearth-Setup-" + randDigits(4)
	password = randDigits(8)
	_, _ = nmcli(ctx, "connection", "delete", hotspotConn)
	if _, err = nmcli(ctx, "device", "wifi", "hotspot", "con-name", hotspotConn, "ssid", ssid, "password", password); err != nil {
		return "", "", err
	}
	return ssid, password, nil
}

// StopHotspot ends the setup network (before joining the home Wi-Fi).
func StopHotspot(ctx context.Context) {
	_, _ = nmcli(ctx, "connection", "down", hotspotConn)
	_, _ = nmcli(ctx, "connection", "delete", hotspotConn)
}

// WifiQR is the text of a QR code that joins a WPA network ("WIFI:" scheme).
func WifiQR(ssid, password string) string {
	esc := strings.NewReplacer(`\`, `\\`, `;`, `\;`, `,`, `\,`, `:`, `\:`, `"`, `\"`)
	return fmt.Sprintf("WIFI:T:WPA;S:%s;P:%s;;", esc.Replace(ssid), esc.Replace(password))
}
