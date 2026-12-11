package system

import "testing"

const profilerJSON = `{
  "SPBluetoothDataType": [{
    "controller_properties": {"controller_state": "attrib_on"},
    "device_connected": [
      {"Essential75-2": {"device_address": "AA:BB", "device_minorType": "Keyboard"}},
      {"ATLAS-BT": {"device_address": "CC:DD", "device_minorType": "Mouse"}},
      {"Magic Trackpad": {"device_minorType": "Trackpad", "device_batteryLevelMain": "85%"}}
    ],
    "device_not_connected": [
      {"AirPods": {"device_minorType": "Headphones"}},
      {"Old Mouse": {"device_minorType": "Mouse"}}
    ]
  }]
}`

func TestParseBluetooth(t *testing.T) {
	got, err := ParseBluetooth([]byte(profilerJSON))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("got %d devices: %+v", len(got), got)
	}
	byName := map[string]Device{}
	for _, d := range got {
		byName[d.Name] = d
	}
	if d := byName["Essential75-2"]; !d.Connected || d.Kind != "keyboard" || d.Battery != nil {
		t.Fatalf("keyboard = %+v", d)
	}
	if d := byName["Magic Trackpad"]; d.Battery == nil || *d.Battery != 85 {
		t.Fatalf("trackpad = %+v", d)
	}
	if d, ok := byName["Old Mouse"]; !ok || d.Connected {
		t.Fatalf("disconnected mouse should be listed: %+v", d)
	}
	if _, ok := byName["AirPods"]; ok {
		t.Fatal("disconnected non-input devices should be skipped")
	}
	if !got[0].Connected || got[len(got)-1].Connected {
		t.Fatalf("connected devices should come first: %+v", got)
	}
}

func TestParseBluetoothRejectsGarbage(t *testing.T) {
	if _, err := ParseBluetooth([]byte("not json")); err == nil {
		t.Fatal("expected error")
	}
}

const hardwarePorts = `
Hardware Port: Ethernet
Device: en0
Ethernet Address: 3c:22:fb:00:00:01

Hardware Port: Wi-Fi
Device: en1
Ethernet Address: 3c:22:fb:00:00:02

Hardware Port: USB 10/100/1000 LAN
Device: en7
Ethernet Address: 00:e0:4c:00:00:03

Hardware Port: Thunderbolt Bridge
Device: bridge0
Ethernet Address: N/A

VLAN Configurations
===================
`

const ifconfigOut = "lo0: flags=8049<UP,LOOPBACK,RUNNING,MULTICAST> mtu 16384\n" +
	"\tinet 127.0.0.1 netmask 0xff000000\n" +
	"en0: flags=8863<UP,BROADCAST,SMART,RUNNING,SIMPLEX,MULTICAST> mtu 1500\n" +
	"\tether 3c:22:fb:00:00:01\n" +
	"\tinet6 fe80::1%en0 prefixlen 64 secured scopeid 0x4\n" +
	"\tinet 192.168.1.10 netmask 0xffffff00 broadcast 192.168.1.255\n" +
	"\tmedia: autoselect (1000baseT <full-duplex>)\n" +
	"\tstatus: active\n" +
	"en1: flags=8863<UP,BROADCAST,SMART,RUNNING,SIMPLEX,MULTICAST> mtu 1500\n" +
	"\tether 3c:22:fb:00:00:02\n" +
	"\tinet 192.168.1.42 netmask 0xffffff00 broadcast 192.168.1.255\n" +
	"\tstatus: active\n" +
	"en7: flags=8863<UP,BROADCAST,SMART,RUNNING,SIMPLEX,MULTICAST> mtu 1500\n" +
	"\tmedia: autoselect (none)\n" +
	"\tstatus: inactive\n" +
	"utun3: flags=8051<UP,POINTOPOINT,RUNNING,MULTICAST> mtu 1280\n" +
	"\tinet 100.92.1.2 --> 100.92.1.2 netmask 0xffff0000\n"

const routeOut = `   route to: default
destination: default
       mask: default
    gateway: 192.168.1.1
  interface: en1
      flags: <UP,GATEWAY,DONE,STATIC,PRCLONING,GLOBAL>
`

func TestParsers(t *testing.T) {
	ports := ParseHardwarePorts([]byte(hardwarePorts))
	if len(ports) != 4 || ports[2].Name != "USB 10/100/1000 LAN" || ports[2].Device != "en7" {
		t.Fatalf("ports = %+v", ports)
	}
	ifaces := ParseIfconfig([]byte(ifconfigOut))
	if !ifaces["en0"].Active || ifaces["en0"].IPv4 != "192.168.1.10" || ifaces["en7"].Active || ifaces["utun3"].IPv4 != "100.92.1.2" {
		t.Fatalf("ifaces = %+v", ifaces)
	}
	if got := ParseDefaultRoute([]byte(routeOut)); got != "en1" {
		t.Fatalf("default route = %q", got)
	}
	if got := ParseDefaultRoute([]byte("route: writing to routing socket: not in table")); got != "" {
		t.Fatalf("offline default route = %q", got)
	}
}

func TestChoose(t *testing.T) {
	ports := ParseHardwarePorts([]byte(hardwarePorts))
	ifaces := ParseIfconfig([]byte(ifconfigOut))

	if got := Choose(ports, ifaces, "en1"); got.Kind != KindWiFi || got.IP != "192.168.1.42" {
		t.Fatalf("default route on Wi-Fi: %+v", got)
	}
	if got := Choose(ports, ifaces, "utun3"); got.Kind != KindEthernet || got.Device != "en0" {
		t.Fatalf("VPN default route should fall back to Ethernet: %+v", got)
	}
	ifaces["en0"] = Interface{}
	if got := Choose(ports, ifaces, ""); got.Kind != KindWiFi {
		t.Fatalf("without Ethernet should pick Wi-Fi: %+v", got)
	}
	ifaces["en1"] = Interface{Active: true, IPv4: "169.254.3.4"}
	if got := Choose(ports, ifaces, ""); got.Kind != KindNone {
		t.Fatalf("self-assigned IP only should be offline: %+v", got)
	}
	usb := map[string]Interface{"en7": {Active: true, IPv4: "10.0.0.5"}}
	if got := Choose(ports, usb, "en7"); got.Kind != KindEthernet || got.Port != "USB 10/100/1000 LAN" {
		t.Fatalf("USB LAN adapter: %+v", got)
	}
}
