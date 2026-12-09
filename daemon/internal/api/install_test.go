package api

import (
	"encoding/json"
	"testing"
)

func TestPickInstallDisks(t *testing.T) {
	// A PC running from a USB stick, with an NVMe (Windows on it), a SATA SSD in use
	// (mounted), a tiny eMMC and its boot areas.
	raw := `[
	 {"name":"sda","path":"/dev/sda","size":32000000000,"type":"disk","rm":true,"rota":false,"tran":"usb","model":"SanDisk","children":[
	   {"name":"sda2","path":"/dev/sda2","type":"part","label":"HEARTHBOOT","fstype":"vfat","mountpoints":["/boot/efi"]},
	   {"name":"sda3","path":"/dev/sda3","type":"part","label":"hearth-a","fstype":"ext4","mountpoints":["/"]}]},
	 {"name":"nvme0n1","path":"/dev/nvme0n1","size":512000000000,"type":"disk","rm":false,"rota":false,"tran":"nvme","model":"Samsung SSD 970","children":[
	   {"name":"nvme0n1p3","path":"/dev/nvme0n1p3","type":"part","label":"Windows","fstype":"ntfs","mountpoints":[null]}]},
	 {"name":"sdb","path":"/dev/sdb","size":256000000000,"type":"disk","rm":false,"rota":false,"tran":"sata","model":"","children":[
	   {"name":"sdb1","path":"/dev/sdb1","type":"part","fstype":"ext4","mountpoints":["/media/films"]}]},
	 {"name":"mmcblk0","path":"/dev/mmcblk0","size":8000000000,"type":"disk","rm":false,"rota":false,"tran":"","model":""},
	 {"name":"mmcblk0boot0","path":"/dev/mmcblk0boot0","size":4000000,"type":"disk","rm":false},
	 {"name":"zram0","path":"/dev/zram0","size":4000000000,"type":"disk","mountpoints":["[SWAP]"]}
	]`
	var devs []lsblkDev
	if err := json.Unmarshal([]byte(raw), &devs); err != nil {
		t.Fatal(err)
	}
	list, source, err := pickInstallDisks(devs)
	if err != nil {
		t.Fatal(err)
	}
	if source != "/dev/sda" {
		t.Errorf("source = %q", source)
	}
	if len(list) != 2 || list[0].Path != "/dev/nvme0n1" || list[1].Path != "/dev/mmcblk0" {
		t.Fatalf("disks: %+v", list)
	}
	if list[0].Kind != "nvme" || list[0].Parts[0] != "Windows" || list[0].TooSmall {
		t.Errorf("nvme: %+v", list[0])
	}
	if !list[1].TooSmall || list[1].Kind != "emmc" {
		t.Errorf("emmc: %+v", list[1])
	}
	if systemdEscapePath("/dev/nvme0n1") != "dev-nvme0n1" {
		t.Error("escape")
	}
	for _, bad := range []string{"/dev/../etc", "/dev/sda;rm", "/etc/passwd", "/dev/"} {
		if devPathRe.MatchString(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}
