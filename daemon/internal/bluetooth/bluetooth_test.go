package bluetooth

import "testing"

func TestParse(t *testing.T) {
	av, pw, _ := ParseShow("Controller 00:1A:7D:DA:71:13 (public)\n\tName: hearth\n\tPowered: yes\n\tDiscovering: no\n")
	if !av || !pw {
		t.Errorf("show: %v %v", av, pw)
	}
	if av, _, _ := ParseShow("No default controller available\n"); av {
		t.Error("no controller should be unavailable")
	}
	devs := ParseDevices("Device 38:18:4C:12:34:56 WH-1000XM4\nDevice 7C:2E:BD:00:11:22 Shield Remote\n[CHG] Controller x\n")
	if len(devs) != 2 || devs["38:18:4C:12:34:56"] != "WH-1000XM4" {
		t.Errorf("devices: %v", devs)
	}
	d := ParseInfo("38:18:4C:12:34:56", "Device 38:18:4C:12:34:56 (public)\n\tName: WH-1000XM4\n\tAlias: WH-1000XM4\n\tIcon: audio-headset\n\tPaired: yes\n\tTrusted: yes\n\tConnected: yes\n\tBattery Percentage: 0x50 (80)\n")
	if d.Kind != "audio" || !d.Paired || !d.Connected || d.Battery != 80 {
		t.Errorf("info: %+v", d)
	}
	if k := kind("input-gaming", "Xbox Wireless Controller"); k != "gamepad" {
		t.Errorf("kind %s", k)
	}
	if k := kind("input-keyboard", "SHIELD Remote"); k != "remote" {
		t.Errorf("kind %s", k)
	}
}
