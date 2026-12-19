package commands

import (
	"bytes"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
)

func fakeKVM(responses map[string]string) (*KVM, *[]string) {
	var calls []string
	k := &KVM{
		Root: "/root",
		Run: func(name string, args ...string) (string, error) {
			cmd := strings.TrimSpace(name + " " + strings.Join(args, " "))
			calls = append(calls, cmd)
			if strings.HasPrefix(cmd, "fail") {
				return "", fmt.Errorf("exit 1: boom")
			}
			if out, ok := responses[cmd]; ok {
				return out, nil
			}
			return "", nil
		},
	}
	return k, &calls
}

func TestDomains(t *testing.T) {
	k, _ := fakeKVM(map[string]string{
		"virsh list --all --name":             "vm1\n\nvm2\nvm3\n",
		"virsh list --name --state-running":   "vm2\n",
		"virsh list --name --state-paused":    "vm3\n",
		"virsh list --all --name --autostart": "vm1\nvm2\n",
	})
	domains, err := k.Domains()
	if err != nil {
		t.Fatal(err)
	}
	want := []Domain{
		{Name: "vm1", State: "off", Autostart: true},
		{Name: "vm2", State: "running", Autostart: true},
		{Name: "vm3", State: "paused", Autostart: false},
	}
	if !reflect.DeepEqual(domains, want) {
		t.Fatalf("got %+v want %+v", domains, want)
	}
}

func TestInstallArgsNewDisk(t *testing.T) {
	k, _ := fakeKVM(nil)
	args, err := k.InstallArgs("vm1", "2", "2048", "20", "/root/iso/debian.iso", "debian12")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"--name", "vm1", "--vcpus", "2", "--memory", "2048",
		"--disk", "path=/root/images/vm1.qcow2,size=20,format=qcow2",
		"--cdrom", "/root/iso/debian.iso", "--os-variant", "debian12",
		"--graphics", "spice", "--noautoconsole", "--boot", "cdrom,hd",
	}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("got %v want %v", args, want)
	}
}

func TestInstallArgsExistingDiskNoVariant(t *testing.T) {
	k, _ := fakeKVM(nil)
	args, err := k.InstallArgs("vm1", "2", "2048", "/root/images/existing.qcow2", "/x.iso", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range args {
		if a == "--os-variant" {
			t.Fatal("should not have --os-variant")
		}
	}
	found := false
	for i, a := range args {
		if a == "--disk" && args[i+1] == "path=/root/images/existing.qcow2" {
			found = true
		}
	}
	if !found {
		t.Fatalf("disk arg wrong: %v", args)
	}
}

func TestInstallArgsErrors(t *testing.T) {
	k, _ := fakeKVM(nil)
	cases := [][6]string{
		{"", "2", "2048", "20", "x.iso", ""},
		{"-bad", "2", "2048", "20", "x.iso", ""},
		{"vm", "0", "2048", "20", "x.iso", ""},
		{"vm", "x", "2048", "20", "x.iso", ""},
		{"vm", "2", "-1", "20", "x.iso", ""},
		{"vm", "2", "2048", "", "x.iso", ""},
		{"vm", "2", "2048", "0", "x.iso", ""},
		{"vm", "2", "2048", "20", "", ""},
	}
	for _, c := range cases {
		if _, err := k.InstallArgs(c[0], c[1], c[2], c[3], c[4], c[5]); err == nil {
			t.Fatalf("expected error for %v", c)
		}
	}
}

func TestStopAll(t *testing.T) {
	old := stopAllSleep
	stopAllSleep = 0
	defer func() { stopAllSleep = old }()

	var calls []string
	destroyed := false
	k := &KVM{
		Root: "/root",
		Run: func(name string, args ...string) (string, error) {
			cmd := strings.TrimSpace(name + " " + strings.Join(args, " "))
			calls = append(calls, cmd)
			switch cmd {
			case "virsh list --all --name":
				return "vm1\nvm2\n", nil
			case "virsh list --name --state-running":
				if destroyed {
					return "vm2\n", nil
				}
				return "vm1\nvm2\n", nil
			case "virsh shutdown vm1":
				destroyed = true
				return "", nil
			case "systemctl list-unit-files libvirtd.service --no-legend":
				return "libvirtd.service enabled enabled\n", nil
			}
			return "", nil
		},
	}
	var buf bytes.Buffer
	k.StopAll(&buf)

	idx := func(s string) int {
		for i, c := range calls {
			if c == s {
				return i
			}
		}
		return -1
	}
	s1 := idx("virsh shutdown vm1")
	s2 := idx("virsh shutdown vm2")
	d2 := idx("virsh destroy vm2")
	ss := idx("systemctl stop libvirtd.service")
	if s1 < 0 || s2 < 0 || ss < 0 {
		t.Fatalf("missing calls: %v", calls)
	}
	if d2 < 0 {
		t.Fatalf("vm2 still running should be destroyed: %v", calls)
	}
	if idx("virsh destroy vm1") >= 0 {
		t.Fatalf("vm1 shut down cleanly, must not be destroyed: %v", calls)
	}
	if !(s1 < d2 && s2 < d2 && d2 < ss) {
		t.Fatalf("order wrong: %v", calls)
	}
}

func TestDelete(t *testing.T) {
	k, calls := fakeKVM(nil)
	if err := k.Delete("vm1"); err != nil {
		t.Fatal(err)
	}
	var undefine string
	for _, c := range *calls {
		if strings.HasPrefix(c, "virsh undefine") {
			undefine = c
		}
	}
	if undefine == "" {
		t.Fatalf("no undefine in %v", *calls)
	}
	for _, want := range []string{"--remove-all-storage", "--snapshots-metadata", "--nvram"} {
		if !strings.Contains(undefine, want) {
			t.Fatalf("%s missing in %q", want, undefine)
		}
	}
}

func TestNetworkXML(t *testing.T) {
	got, err := NetworkXML("testnet", "192.168.150.0/24")
	if err != nil {
		t.Fatal(err)
	}
	want := "<network><name>testnet</name><forward mode='nat'/><ip address='192.168.150.1' netmask='255.255.255.0'><dhcp><range start='192.168.150.2' end='192.168.150.254'/></dhcp></ip></network>"
	if got != want {
		t.Fatalf("got %s want %s", got, want)
	}
	got, err = NetworkXML("testnet", "192.168.150.77/24")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "192.168.150.1") {
		t.Fatalf("host bits not masked: %s", got)
	}
	for _, bad := range [][2]string{
		{"n", "192.168.150.0/16"},
		{"n", "fd00::/64"},
		{"n", "garbage"},
		{"", "192.168.150.0/24"},
		{"-x", "192.168.150.0/24"},
	} {
		if _, err := NetworkXML(bad[0], bad[1]); err == nil {
			t.Fatalf("expected error for %q %q", bad[0], bad[1])
		}
	}
	x, err := NetworkXML("a<&b", "192.168.150.0/24")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(x, "a<&b") {
		t.Fatalf("name not escaped: %s", x)
	}
}

func TestCreateNetwork(t *testing.T) {
	var calls []string
	var defineContent string
	k := &KVM{
		Root: "/root",
		Run: func(name string, args ...string) (string, error) {
			cmd := strings.TrimSpace(name + " " + strings.Join(args, " "))
			calls = append(calls, cmd)
			if strings.HasPrefix(cmd, "virsh net-define") {
				data, err := os.ReadFile(args[len(args)-1])
				if err != nil {
					return "", fmt.Errorf("define file missing at call time: %v", err)
				}
				defineContent = string(data)
			}
			return "", nil
		},
	}
	if err := k.CreateNetwork("testnet", "192.168.150.0/24"); err != nil {
		t.Fatal(err)
	}
	wantXML, _ := NetworkXML("testnet", "192.168.150.0/24")
	if defineContent != wantXML {
		t.Fatalf("define content %q want %q", defineContent, wantXML)
	}
	if len(calls) != 3 || !strings.HasPrefix(calls[0], "virsh net-define") || calls[1] != "virsh net-autostart testnet" || calls[2] != "virsh net-start testnet" {
		t.Fatalf("bad call sequence: %v", calls)
	}
}

func TestCreateNetworkStopsAfterDefineFailure(t *testing.T) {
	var calls []string
	k := &KVM{
		Root: "/root",
		Run: func(name string, args ...string) (string, error) {
			cmd := strings.TrimSpace(name + " " + strings.Join(args, " "))
			calls = append(calls, cmd)
			if strings.HasPrefix(cmd, "virsh net-define") {
				return "", fmt.Errorf("boom")
			}
			return "", nil
		},
	}
	if err := k.CreateNetwork("testnet", "192.168.150.0/24"); err == nil {
		t.Fatal("expected error")
	}
	if len(calls) != 1 {
		t.Fatalf("should stop after failed define: %v", calls)
	}
}

func TestOSVariants(t *testing.T) {
	k := &KVM{Run: func(name string, args ...string) (string, error) {
		if name == "virt-install" {
			return "ubuntu24.04, ubuntunoble\ngeneric\n\nwin11\n", nil
		}
		return "", nil
	}}
	got, err := k.OSVariants()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"ubuntu24.04, ubuntunoble", "generic", "win11"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got %q want %q", got[i], want[i])
		}
	}
}
