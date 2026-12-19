package commands

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Runner func(name string, args ...string) (string, error)

type KVM struct {
	Run  Runner
	Root string
}

func New() *KVM {
	home, _ := os.UserHomeDir()
	return &KVM{
		Root: filepath.Join(home, "KVM"),
		Run: func(name string, args ...string) (string, error) {
			out, err := exec.Command(name, args...).CombinedOutput()
			if err != nil {
				return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
			}
			return string(out), nil
		},
	}
}

type Domain struct {
	Name      string
	State     string
	Autostart bool
}

type Item struct {
	Name   string
	Active bool
}

func lines(out string) []string {
	var res []string
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			res = append(res, l)
		}
	}
	return res
}

func set(ls []string) map[string]bool {
	m := make(map[string]bool, len(ls))
	for _, l := range ls {
		m[l] = true
	}
	return m
}

func sortedKeys(m map[string]bool) []string {
	res := make([]string, 0, len(m))
	for k := range m {
		res = append(res, k)
	}
	sort.Strings(res)
	return res
}

func (k *KVM) Domains() ([]Domain, error) {
	allOut, err := k.Run("virsh", "list", "--all", "--name")
	if err != nil {
		return nil, err
	}
	runOut, _ := k.Run("virsh", "list", "--name", "--state-running")
	pauseOut, _ := k.Run("virsh", "list", "--name", "--state-paused")
	autoOut, _ := k.Run("virsh", "list", "--all", "--name", "--autostart")
	running, paused, auto := set(lines(runOut)), set(lines(pauseOut)), set(lines(autoOut))
	var res []Domain
	for _, name := range sortedKeys(set(lines(allOut))) {
		d := Domain{Name: name, State: "off", Autostart: auto[name]}
		if running[name] {
			d.State = "running"
		} else if paused[name] {
			d.State = "paused"
		}
		res = append(res, d)
	}
	return res, nil
}

func (k *KVM) Networks() ([]Item, error) {
	allOut, err := k.Run("virsh", "net-list", "--all", "--name")
	if err != nil {
		return nil, err
	}
	activeOut, _ := k.Run("virsh", "net-list", "--name")
	active := set(lines(activeOut))
	var res []Item
	for _, name := range sortedKeys(set(lines(allOut))) {
		res = append(res, Item{Name: name, Active: active[name]})
	}
	return res, nil
}

func (k *KVM) Pools() ([]Item, error) {
	allOut, err := k.Run("virsh", "pool-list", "--all", "--name")
	if err != nil {
		return nil, err
	}
	activeOut, _ := k.Run("virsh", "pool-list", "--name")
	active := set(lines(activeOut))
	var res []Item
	for _, name := range sortedKeys(set(lines(allOut))) {
		res = append(res, Item{Name: name, Active: active[name]})
	}
	return res, nil
}

func (k *KVM) Snapshots(vm string) ([]string, error) {
	out, err := k.Run("virsh", "snapshot-list", vm, "--name")
	if err != nil {
		return nil, err
	}
	return lines(out), nil
}

func (k *KVM) OSVariants() ([]string, error) {
	out, err := k.Run("virt-install", "--osinfo", "list")
	if err != nil {
		return nil, err
	}
	return lines(out), nil
}

func (k *KVM) Virsh(args ...string) error {
	_, err := k.Run("virsh", args...)
	return err
}

func (k *KVM) SnapshotCreate(vm, name string) error {
	return k.Virsh("snapshot-create-as", vm, name, "--description", "Created "+time.Now().Format("2006-01-02 15:04:05"))
}

func (k *KVM) Delete(vm string) error {
	k.Virsh("destroy", vm)
	return k.Virsh("undefine", vm, "--remove-all-storage", "--snapshots-metadata", "--nvram")
}

func (k *KVM) Init() error {
	for _, d := range []string{"iso", "images", "snaps", "exports", "nets"} {
		if err := os.MkdirAll(filepath.Join(k.Root, d), 0755); err != nil {
			return err
		}
	}
	pools := map[string]string{
		"kvm-iso":     "iso",
		"kvm-images":  "images",
		"kvm-snaps":   "snaps",
		"kvm-exports": "exports",
	}
	for _, name := range []string{"kvm-iso", "kvm-images", "kvm-snaps", "kvm-exports"} {
		target := filepath.Join(k.Root, pools[name])
		if _, err := k.Run("virsh", "pool-info", name); err != nil {
			if _, err := k.Run("virsh", "pool-define-as", "--name", name, "--type", "dir", "--target", target); err != nil {
				return err
			}
		}
		k.Virsh("pool-build", name)
		k.Virsh("pool-start", name)
		k.Virsh("pool-autostart", name)
	}
	return nil
}

func (k *KVM) InstallArgs(name, vcpus, ramMB, disk, iso, osVariant string) ([]string, error) {
	if name == "" || strings.HasPrefix(name, "-") {
		return nil, fmt.Errorf("invalid VM name %q", name)
	}
	v, err := strconv.Atoi(vcpus)
	if err != nil || v <= 0 {
		return nil, fmt.Errorf("invalid vcpus %q: must be a positive integer", vcpus)
	}
	r, err := strconv.Atoi(ramMB)
	if err != nil || r <= 0 {
		return nil, fmt.Errorf("invalid RAM %q: must be a positive integer", ramMB)
	}
	if disk == "" {
		return nil, fmt.Errorf("disk is required")
	}
	var diskArg string
	if gb, err := strconv.Atoi(disk); err == nil {
		if gb <= 0 {
			return nil, fmt.Errorf("invalid disk size %q: must be positive", disk)
		}
		diskArg = fmt.Sprintf("path=%s,size=%d,format=qcow2", filepath.Join(k.Root, "images", name+".qcow2"), gb)
	} else {
		diskArg = "path=" + disk
	}
	if iso == "" {
		return nil, fmt.Errorf("ISO path is required")
	}
	args := []string{
		"--name", name,
		"--vcpus", strconv.Itoa(v),
		"--memory", strconv.Itoa(r),
		"--disk", diskArg,
		"--cdrom", iso,
	}
	if osVariant != "" {
		args = append(args, "--os-variant", osVariant)
	}
	return append(args, "--graphics", "spice", "--noautoconsole", "--boot", "cdrom,hd"), nil
}

func (k *KVM) Service() string {
	for _, unit := range []string{"libvirtd.service", "virtqemud.service"} {
		out, err := k.Run("systemctl", "list-unit-files", unit, "--no-legend")
		if err == nil && strings.HasPrefix(out, unit) {
			return unit
		}
	}
	return ""
}

var stopAllSleep = 3 * time.Second

func (k *KVM) StopAll(out io.Writer) {
	domains, err := k.Domains()
	if err != nil {
		fmt.Fprintf(out, "could not list domains: %v\n", err)
	} else {
		var running []string
		for _, d := range domains {
			if d.State == "running" {
				running = append(running, d.Name)
			}
		}
		still := map[string]bool{}
		for _, name := range running {
			fmt.Fprintf(out, "Shutting down %s...\n", name)
			if err := k.Virsh("shutdown", name); err != nil {
				fmt.Fprintf(out, "warning: shutdown %s: %v\n", name, err)
			}
			still[name] = true
		}
		if len(running) > 0 {
			time.Sleep(stopAllSleep)
			if ds, err := k.Domains(); err == nil {
				for k2 := range still {
					still[k2] = false
				}
				for _, d := range ds {
					if d.State == "running" {
						still[d.Name] = true
					}
				}
			}
			for _, name := range running {
				if !still[name] {
					continue
				}
				fmt.Fprintf(out, "Force stopping %s...\n", name)
				if err := k.Virsh("destroy", name); err != nil {
					fmt.Fprintf(out, "warning: destroy %s: %v\n", name, err)
				}
			}
		}
	}
	if svc := k.Service(); svc != "" {
		fmt.Fprintf(out, "Stopping %s...\n", svc)
		if _, err := k.Run("systemctl", "stop", svc); err != nil {
			fmt.Fprintf(out, "warning: systemctl stop: %v\n", err)
		}
	}
	fmt.Fprintln(out, "Done.")
}

func join(sections ...string) string {
	return strings.Join(sections, "\n")
}

func (k *KVM) section(title string, args ...string) string {
	out, err := k.Run("virsh", args...)
	if err != nil {
		return fmt.Sprintf("== %s ==\nerror: %v\n", title, err)
	}
	return fmt.Sprintf("== %s ==\n%s\n", title, strings.TrimRight(out, "\n"))
}

func (k *KVM) VMInfo(vm string) string {
	return join(
		k.section("Info", "dominfo", vm),
		k.section("Interfaces", "domiflist", vm),
		k.section("Interface addresses", "domifaddr", vm),
		k.section("Block devices", "domblklist", vm),
	)
}

func (k *KVM) VMStats(vm string) string {
	return k.section("Stats", "domstats", vm)
}

func (k *KVM) VMXML(vm string) string {
	return k.section("XML", "dumpxml", vm)
}

func (k *KVM) NetworkDetail(name string) string {
	return join(
		k.section("Info", "net-info", name),
		k.section("DHCP leases", "net-dhcp-leases", name),
	)
}

func (k *KVM) PoolDetail(name string) string {
	return join(
		k.section("Info", "pool-info", name),
		k.section("Volumes", "vol-list", name),
	)
}

func (k *KVM) SnapshotDetail(vm, snap string) string {
	return k.section("Snapshot", "snapshot-info", vm, snap)
}

func NetworkXML(name, cidr string) (string, error) {
	if name == "" || strings.HasPrefix(name, "-") {
		return "", fmt.Errorf("invalid network name %q", name)
	}
	prefix, err := netip.ParsePrefix(cidr)
	if err != nil {
		return "", fmt.Errorf("invalid subnet %q: %v", cidr, err)
	}
	if !prefix.Addr().Is4() || prefix.Bits() != 24 {
		return "", fmt.Errorf("only /24 IPv4 subnets are supported, e.g. 192.168.150.0/24")
	}
	base := prefix.Masked().Addr()
	var b [4]byte
	copy(b[:], base.AsSlice())
	gw := fmt.Sprintf("%d.%d.%d.1", b[0], b[1], b[2])
	start := fmt.Sprintf("%d.%d.%d.2", b[0], b[1], b[2])
	end := fmt.Sprintf("%d.%d.%d.254", b[0], b[1], b[2])
	var escaped bytes.Buffer
	xml.EscapeText(&escaped, []byte(name))
	return "<network><name>" + escaped.String() + "</name><forward mode='nat'/><ip address='" + gw + "' netmask='255.255.255.0'><dhcp><range start='" + start + "' end='" + end + "'/></dhcp></ip></network>", nil
}

func (k *KVM) CreateNetwork(name, cidr string) error {
	x, err := NetworkXML(name, cidr)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp("", "lazykvm-net-*.xml")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.WriteString(x); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := k.Virsh("net-define", f.Name()); err != nil {
		return err
	}
	if err := k.Virsh("net-autostart", name); err != nil {
		return err
	}
	return k.Virsh("net-start", name)
}
