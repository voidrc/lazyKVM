package gui

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jesseduffield/gocui"
	"github.com/voidrc/lazyKVM/pkg/commands"
)

var panelNames = []string{"VMs", "Snapshots", "Networks", "Pools"}

type ui struct {
	kvm         *commands.KVM
	g           *gocui.Gui
	mu          sync.Mutex
	focus       int
	cursors     [4]int
	vms         []commands.Domain
	snaps       []string
	nets        []commands.Item
	pools       []commands.Item
	vmTab       int
	fetchSeq    int
	popup       bool
	activeMenu  *menuState
	listErr     string
	stopAll     bool
	lastBarRows int
	keys        map[string]string
}

func color(code int, s string) string {
	return fmt.Sprintf("\x1b[%dm%s\x1b[0m", code, s)
}

func validName(s string) bool { return s != "" && !strings.HasPrefix(s, "-") }

func Run(kvm *commands.KVM, keys map[string]string) (bool, error) {
	g, err := gocui.NewGui(gocui.NewGuiOpts{OutputMode: gocui.OutputTrue})
	if err != nil {
		return false, err
	}
	defer g.Close()
	u := &ui{kvm: kvm, g: g, keys: keys}
	g.SetManagerFunc(u.layout)
	if err := u.bindKeys(); err != nil {
		return false, err
	}
	u.refresh()
	go func() {
		for range time.Tick(3 * time.Second) {
			u.refresh()
		}
	}()
	err = g.MainLoop()
	if err != nil && !gocui.IsQuit(err) {
		return false, err
	}
	return u.stopAll, nil
}

func (u *ui) layout(g *gocui.Gui) error {
	w, h := g.Size()
	if h < 12 {
		return nil
	}
	lw := w / 3
	if lw < 24 {
		lw = 24
	}
	barRows := len(u.barLines(w - 1))
	if u.lastBarRows != barRows {
		// panels shrink when the bar grows: nothing repaints the freed rows
		gocui.Screen.Clear()
		u.lastBarRows = barRows
	}
	body := h - 1 - barRows
	each := body / 4
	y := 0
	for i, name := range panelNames {
		y1 := y + each - 1
		if i == 3 {
			y1 = body - 1
		}
		if v, err := g.SetView(name, 0, y, lw, y1, 0); err != nil {
			if !gocui.IsUnknownView(err) {
				return err
			}
			v.Frame = true
			v.Title = name
			v.Highlight = true
			v.SelBgColor = gocui.ColorBlue
			v.SelFgColor = gocui.ColorWhite
		}
		y = y1 + 1
	}
	if v, err := g.SetView("main", lw+1, 0, w-1, body-1, 0); err != nil {
		if !gocui.IsUnknownView(err) {
			return err
		}
		v.Frame = true
		v.Title = "Details"
		v.Wrap = false
		v.Autoscroll = false
	}
	if v, err := g.SetView("bar", -1, body, w, h, 0); err != nil {
		if !gocui.IsUnknownView(err) {
			return err
		}
		v.Frame = false
	}
	// popup is persistent like lazydocker's confirmation view: never deleted, only hidden,
	// because deleted views leave stale cells behind
	if u.popupOpen() {
		u.placePopup()
	} else if v, err := g.SetView("popup", -10, -10, -2, -2, 0); err != nil {
		if !gocui.IsUnknownView(err) {
			return err
		}
		v.Frame = true
		v.Visible = false
	}
	u.applyFocus(g)
	u.renderLists(g)
	u.renderBar(g)
	return nil
}

func (u *ui) applyFocus(g *gocui.Gui) {
	for i, name := range panelNames {
		v, err := g.View(name)
		if err != nil {
			continue
		}
		if i == u.focus {
			v.FrameColor = gocui.ColorGreen
			v.SelBgColor = gocui.ColorBlue
		} else {
			v.FrameColor = gocui.ColorDefault
			v.SelBgColor = gocui.ColorDefault
		}
	}
	if u.popupOpen() {
		g.SetCurrentView("popup")
	} else {
		g.SetCurrentView(panelNames[u.focus])
	}
}

func (u *ui) renderLists(g *gocui.Gui) {
	u.mu.Lock()
	defer u.mu.Unlock()
	vmLines := make([]string, len(u.vms))
	for i, d := range u.vms {
		mark := color(90, "○")
		if d.State == "running" {
			mark = color(32, "●")
		} else if d.State == "paused" {
			mark = color(33, "●")
		}
		line := mark + " " + d.Name
		if d.Autostart {
			line += " [auto]"
		}
		vmLines[i] = line
	}
	snapLines := append([]string(nil), u.snaps...)
	netLines := make([]string, len(u.nets))
	for i, n := range u.nets {
		netLines[i] = itemLine(n)
	}
	poolLines := make([]string, len(u.pools))
	for i, p := range u.pools {
		poolLines[i] = itemLine(p)
	}
	content := [][]string{vmLines, snapLines, netLines, poolLines}
	for i, name := range panelNames {
		v, err := g.View(name)
		if err != nil {
			continue
		}
		ls := content[i]
		if u.cursors[i] >= len(ls) {
			u.cursors[i] = len(ls) - 1
		}
		if u.cursors[i] < 0 {
			u.cursors[i] = 0
		}
		v.SetContent(strings.Join(ls, "\n"))
		cur := u.cursors[i]
		v.SetCursor(0, cur)
		if cur > 0 && cur >= v.InnerHeight() {
			v.SetOriginY(cur - v.InnerHeight() + 1)
		} else {
			v.SetOriginY(0)
		}
	}
}

func itemLine(it commands.Item) string {
	if it.Active {
		return color(32, "●") + " " + it.Name
	}
	return color(90, "○") + " " + it.Name
}

func wrapHints(items []string, width int) []string {
	if width < 1 {
		width = 1
	}
	var lines []string
	cur := ""
	for _, item := range items {
		if cur == "" {
			cur = item
			continue
		}
		if len([]rune(cur))+3+len([]rune(item)) <= width {
			cur += " | " + item
		} else {
			lines = append(lines, cur)
			cur = item
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

func (u *ui) hintItems() []string {
	items := []string{u.keys["help"] + " help", u.keys["quit"] + " quit"}
	if u.focus == 3 {
		return append(items, "(view only)")
	}
	for _, a := range actionTable() {
		for _, p := range a.panels {
			if p == u.focus {
				items = append(items, u.keys[a.name]+" "+a.label)
				break
			}
		}
	}
	return items
}

func (u *ui) barLines(width int) []string {
	lines := wrapHints(u.hintItems(), width)
	if len(lines) > 1 {
		_, h := u.g.Size()
		if h-1-len(lines) < 12 {
			lines = lines[:1]
		}
	}
	return lines
}

func (u *ui) renderBar(g *gocui.Gui) {
	v, err := g.View("bar")
	if err != nil {
		return
	}
	w, _ := g.Size()
	var out []string
	for _, line := range u.barLines(w - 1) {
		out = append(out, " "+line)
	}
	v.SetContent(strings.Join(out, "\n"))
}

// --- data fetching ---

func (u *ui) refresh() {
	u.mu.Lock()
	vm := ""
	if len(u.vms) > 0 && u.cursors[0] < len(u.vms) {
		vm = u.vms[u.cursors[0]].Name
	}
	u.mu.Unlock()
	go func() {
		doms, derr := u.kvm.Domains()
		nets, _ := u.kvm.Networks()
		pools, _ := u.kvm.Pools()
		var snaps []string
		if vm != "" {
			snaps, _ = u.kvm.Snapshots(vm)
		}
		u.g.Update(func(g *gocui.Gui) error {
			u.mu.Lock()
			// read selection at apply time so moves made during the fetch are kept
			curSel := [4]string{}
			if len(u.vms) > 0 && u.cursors[0] < len(u.vms) {
				curSel[0] = u.vms[u.cursors[0]].Name
			}
			if len(u.snaps) > 0 && u.cursors[1] < len(u.snaps) {
				curSel[1] = u.snaps[u.cursors[1]]
			}
			if len(u.nets) > 0 && u.cursors[2] < len(u.nets) {
				curSel[2] = u.nets[u.cursors[2]].Name
			}
			if len(u.pools) > 0 && u.cursors[3] < len(u.pools) {
				curSel[3] = u.pools[u.cursors[3]].Name
			}
			errStr := ""
			if derr != nil {
				errStr = derr.Error()
			}
			u.listErr = errStr
			u.vms = doms
			u.snaps = snaps
			u.nets = nets
			u.pools = pools
			for i, want := range curSel {
				if want == "" {
					continue
				}
				u.cursors[i] = indexOf(u.listAt(i), want)
			}
			u.mu.Unlock()
			u.renderLists(g)
			u.renderBar(g)
			u.fetchDetail()
			return nil
		})
	}()
}

func (u *ui) listAt(i int) []string {
	switch i {
	case 0:
		var r []string
		for _, d := range u.vms {
			r = append(r, d.Name)
		}
		return r
	case 1:
		return u.snaps
	case 2:
		var r []string
		for _, n := range u.nets {
			r = append(r, n.Name)
		}
		return r
	case 3:
		var r []string
		for _, p := range u.pools {
			r = append(r, p.Name)
		}
		return r
	}
	return nil
}

func indexOf(ls []string, want string) int {
	for i, s := range ls {
		if s == want {
			return i
		}
	}
	return 0
}

func (u *ui) fetchDetail() {
	u.mu.Lock()
	u.fetchSeq++
	seq := u.fetchSeq
	focus, tab := u.focus, u.vmTab
	listErr := u.listErr
	vmName, snapName := "", ""
	if len(u.vms) > 0 && u.cursors[0] < len(u.vms) {
		vmName = u.vms[u.cursors[0]].Name
	}
	if len(u.snaps) > 0 && u.cursors[1] < len(u.snaps) {
		snapName = u.snaps[u.cursors[1]]
	}
	netName, poolName := "", ""
	if len(u.nets) > 0 && u.cursors[2] < len(u.nets) {
		netName = u.nets[u.cursors[2]].Name
	}
	if len(u.pools) > 0 && u.cursors[3] < len(u.pools) {
		poolName = u.pools[u.cursors[3]].Name
	}
	u.mu.Unlock()

	go func() {
		var text string
		switch {
		case listErr != "":
			text = color(31, "error listing domains:") + "\n\n" + listErr + "\n\nPress D to start the libvirt daemon, or I to initialize ~/KVM."
		case focus == 0:
			if vmName == "" {
				text = "no VMs"
			} else if tab == 0 {
				text = u.kvm.VMInfo(vmName)
			} else if tab == 1 {
				text = u.kvm.VMStats(vmName)
			} else {
				text = u.kvm.VMXML(vmName)
			}
		case focus == 1:
			if snapName == "" {
				text = "no snapshots"
			} else {
				text = u.kvm.SnapshotDetail(vmName, snapName)
			}
		case focus == 2:
			if netName == "" {
				text = "no networks"
			} else {
				text = u.kvm.NetworkDetail(netName)
			}
		case focus == 3:
			if poolName == "" {
				text = "no pools"
			} else {
				text = u.kvm.PoolDetail(poolName)
			}
		}
		u.g.Update(func(g *gocui.Gui) error {
			u.mu.Lock()
			if seq != u.fetchSeq {
				u.mu.Unlock()
				return nil
			}
			u.mu.Unlock()
			v, err := g.View("main")
			if err != nil {
				return nil
			}
			v.Tabs = []string{"Info", "Stats", "XML"}
			v.TabIndex = tab
			if focus != 0 {
				v.Tabs = nil
			}
			v.SetContent(text)
			v.SetOriginY(0)
			return nil
		})
	}()
}

// --- keybindings ---

func (u *ui) bindKeys() error {
	bind := func(key interface{}, h func(*gocui.Gui, *gocui.View) error) error {
		for _, name := range panelNames {
			if err := u.g.SetKeybinding(name, key, gocui.ModNone, h); err != nil {
				return err
			}
		}
		return nil
	}
	for _, a := range actionTable() {
		key, err := parseKey(u.keys[a.name])
		if err != nil {
			return err
		}
		fn := a.run
		if err := bind(key, func(g *gocui.Gui, v *gocui.View) error { fn(u); return nil }); err != nil {
			return err
		}
	}
	// fixed keys: never configurable, so nobody can lock themselves out
	fixed := map[interface{}]func(){
		gocui.KeyArrowUp:    func() { u.move(-1) },
		gocui.KeyArrowDown:  func() { u.move(1) },
		gocui.KeyArrowLeft:  func() { u.switchPanel(-1) },
		gocui.KeyArrowRight: func() { u.switchPanel(1) },
		gocui.KeyTab:        func() { u.switchPanel(1) },
		gocui.KeyBacktab:    func() { u.switchPanel(-1) },
		gocui.KeyCtrlC:      func() { u.quit() },
	}
	for k, fn := range fixed {
		if err := bind(k, func(g *gocui.Gui, v *gocui.View) error { fn(); return nil }); err != nil {
			return err
		}
	}
	return nil
}

func (u *ui) quit() {
	u.g.Update(func(g *gocui.Gui) error { return gocui.ErrQuit })
}

func (u *ui) move(d int) {
	u.g.Update(func(g *gocui.Gui) error {
		u.mu.Lock()
		n := len(u.listAt(u.focus))
		if n > 0 {
			u.cursors[u.focus] += d
			if u.cursors[u.focus] < 0 {
				u.cursors[u.focus] = 0
			}
			if u.cursors[u.focus] >= n {
				u.cursors[u.focus] = n - 1
			}
		}
		u.mu.Unlock()
		u.renderLists(g)
		u.fetchDetail()
		if u.focus == 0 {
			u.refreshSnaps()
		}
		return nil
	})
}

func (u *ui) switchPanel(d int) {
	u.g.Update(func(g *gocui.Gui) error {
		u.mu.Lock()
		u.focus = (u.focus + d + 4) % 4
		u.mu.Unlock()
		u.applyFocus(g)
		u.renderBar(g)
		u.fetchDetail()
		return nil
	})
}

func (u *ui) refreshSnaps() {
	u.mu.Lock()
	vm := ""
	if len(u.vms) > 0 && u.cursors[0] < len(u.vms) {
		vm = u.vms[u.cursors[0]].Name
	}
	u.mu.Unlock()
	if vm == "" {
		return
	}
	go func() {
		snaps, _ := u.kvm.Snapshots(vm)
		u.g.Update(func(g *gocui.Gui) error {
			u.mu.Lock()
			u.snaps = snaps
			u.mu.Unlock()
			u.renderLists(g)
			return nil
		})
	}()
}

func (u *ui) tab(d int) {
	u.mu.Lock()
	if u.focus != 0 {
		u.mu.Unlock()
		return
	}
	u.vmTab = (u.vmTab + d + 3) % 3
	u.mu.Unlock()
	u.fetchDetail()
}

func (u *ui) scrollMain(d int) {
	u.g.Update(func(g *gocui.Gui) error {
		v, err := g.View("main")
		if err != nil {
			return nil
		}
		_, oy := v.Origin()
		ny := oy + d*v.InnerHeight()
		if ny < 0 {
			ny = 0
		}
		v.SetOriginY(ny)
		return nil
	})
}

// --- selection helpers ---

func (u *ui) selVM() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.vms) > 0 && u.cursors[0] < len(u.vms) {
		return u.vms[u.cursors[0]].Name
	}
	return ""
}

func (u *ui) selVMState() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.vms) > 0 && u.cursors[0] < len(u.vms) {
		return u.vms[u.cursors[0]].State
	}
	return ""
}

func (u *ui) selVMAuto() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.vms) > 0 && u.cursors[0] < len(u.vms) {
		return u.vms[u.cursors[0]].Autostart
	}
	return false
}

func (u *ui) selSnap() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.snaps) > 0 && u.cursors[1] < len(u.snaps) {
		return u.snaps[u.cursors[1]]
	}
	return ""
}

func (u *ui) selNet() commands.Item {
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.nets) > 0 && u.cursors[2] < len(u.nets) {
		return u.nets[u.cursors[2]]
	}
	return commands.Item{}
}

// --- actions ---

func (u *ui) virshGo(args ...string) {
	go func() {
		if err := u.kvm.Virsh(args...); err != nil {
			u.errorPopup(err.Error())
		}
		u.refresh()
	}()
}

func (u *ui) vmAction(action string) {
	if u.focus != 0 {
		return
	}
	vm := u.selVM()
	if vm == "" {
		return
	}
	u.virshGo(action, vm)
}

func (u *ui) actionStart() {
	switch u.focus {
	case 0:
		u.vmAction("start")
	case 2:
		if n := u.selNet(); n.Name != "" {
			if n.Active {
				u.message("Note", "Network "+n.Name+" is already active. Press "+u.keys["stop"]+" to stop it.")
				return
			}
			u.virshGo("net-start", n.Name)
		}
	}
}

func (u *ui) actionStop() {
	switch u.focus {
	case 0:
		u.vmAction("shutdown")
	case 2:
		if n := u.selNet(); n.Name != "" {
			u.virshGo("net-destroy", n.Name)
		}
	}
}

func (u *ui) actionForceOff() {
	if u.focus != 0 {
		return
	}
	vm := u.selVM()
	if vm == "" {
		return
	}
	u.confirm("Force off", "Force power off "+vm+"?", func() {
		u.virshGo("destroy", vm)
	})
}

func (u *ui) actionPauseResume() {
	if u.focus != 0 {
		return
	}
	vm := u.selVM()
	if vm == "" {
		return
	}
	switch u.selVMState() {
	case "running":
		u.virshGo("suspend", vm)
	case "paused":
		u.virshGo("resume", vm)
	}
}

func (u *ui) actionAutostart() {
	if u.focus != 0 {
		return
	}
	vm := u.selVM()
	if vm == "" {
		return
	}
	if u.selVMAuto() {
		u.virshGo("autostart", vm, "--disable")
	} else {
		u.virshGo("autostart", vm)
	}
}

func (u *ui) actionConsole() {
	if u.focus != 0 {
		return
	}
	vm := u.selVM()
	if vm == "" {
		return
	}
	u.runInTerminal("virsh", "console", vm)
}

func (u *ui) actionViewer() {
	if u.focus != 0 {
		return
	}
	vm := u.selVM()
	if vm == "" {
		return
	}
	if _, err := exec.LookPath("virt-viewer"); err != nil {
		u.errorPopup("virt-viewer not found on PATH")
		return
	}
	go func() {
		uri, err := u.kvm.Run("virsh", "uri")
		if err != nil {
			u.errorPopup(err.Error())
			return
		}
		// setsid -f orphans the viewer: compositors with window swallowing (Hyprland) hide the terminal of a GUI child
		cmd := exec.Command("setsid", "-f", "virt-viewer", "-c", strings.TrimSpace(uri), vm)
		if err := cmd.Run(); err != nil {
			u.errorPopup(err.Error())
		}
	}()
}

func (u *ui) actionEdit() {
	if u.focus != 0 {
		return
	}
	vm := u.selVM()
	if vm == "" {
		return
	}
	u.runInTerminal("virsh", "edit", vm)
}

func (u *ui) actionNew() {
	switch u.focus {
	case 0:
		u.newVMChain()
	case 1:
		u.newSnapshot()
	case 2:
		u.newNetwork()
	}
}

func (u *ui) newNetwork() {
	u.prompt("New network name", "", func(name string) {
		u.prompt("IPv4 subnet (/24)", "192.168.150.0/24", func(cidr string) {
			go func() {
				if err := u.kvm.CreateNetwork(name, cidr); err != nil {
					u.errorPopup(err.Error())
				}
				u.refresh()
			}()
		})
	})
}

func (u *ui) newSnapshot() {
	vm := u.selVM()
	if vm == "" {
		u.errorPopup("no VM selected")
		return
	}
	u.prompt("Snapshot name", "", func(name string) {
		if !validName(name) {
			u.errorPopup("invalid snapshot name")
			return
		}
		go func() {
			if err := u.kvm.SnapshotCreate(vm, name); err != nil {
				u.errorPopup(err.Error())
			}
			u.refresh()
		}()
	})
}

func (u *ui) newVMChain() {
	if _, err := exec.LookPath("virt-install"); err != nil {
		u.errorPopup("virt-install not found on PATH")
		return
	}
	const custom = "\x00custom"
	nums := func(ns []int, label func(int) string) []menuItem {
		var items []menuItem
		for _, n := range ns {
			items = append(items, menuItem{label: label(n), value: fmt.Sprint(n)})
		}
		return append(items, menuItem{label: "Custom\u2026", value: custom})
	}
	u.prompt("New VM name", "", func(name string) {
		if !validName(name) {
			u.errorPopup("invalid VM name")
			return
		}
		install := func(vcpus, ram, disk, iso, variant string) {
			args, err := u.kvm.InstallArgs(name, vcpus, ram, disk, iso, variant)
			if err != nil {
				u.errorPopup(err.Error())
				return
			}
			u.runInTerminal("virt-install", args...)
		}
		withVariant := func(vcpus, ram, disk, iso string) {
			finish := func(variant string) { install(vcpus, ram, disk, iso, variant) }
			go func() {
				variants, err := u.kvm.OSVariants()
				u.g.Update(func(g *gocui.Gui) error {
					if err != nil || len(variants) == 0 {
						u.prompt("OS variant (optional)", "", finish)
						return nil
					}
					u.menu("OS variant", osMenuItems(variants), finish)
					return nil
				})
			}()
		}
		withISO := func(vcpus, ram, disk string) {
			dir := u.kvm.Root + "/iso"
			isoPrompt := func() {
				u.prompt("ISO path", dir+"/", func(iso string) { withVariant(vcpus, ram, disk, iso) })
			}
			var names []string
			if entries, err := os.ReadDir(dir); err == nil {
				for _, e := range entries {
					if e.Type().IsRegular() || e.Type()&os.ModeSymlink != 0 {
						names = append(names, e.Name())
					}
				}
			}
			items := isoMenuItems(dir, names, custom)
			if len(items) == 1 {
				isoPrompt()
				return
			}
			u.menu("ISO image", items, func(v string) {
				if v == custom {
					isoPrompt()
				} else {
					withVariant(vcpus, ram, disk, v)
				}
			})
		}
		withDisk := func(vcpus, ram string) {
			gbs := nums([]int{10, 20, 40, 80, 160, 320}, func(n int) string { return fmt.Sprintf("%d GB", n) })
			gbs[len(gbs)-1].label = "Custom size or existing image\u2026"
			u.menu("Storage", gbs, func(v string) {
				if v == custom {
					u.prompt("Disk size in GB, or path to existing image", "20", func(disk string) { withISO(vcpus, ram, disk) })
				} else {
					withISO(vcpus, ram, v)
				}
			})
		}
		withRAM := func(vcpus string) {
			var gbs []menuItem
			for _, n := range []int{1, 2, 4, 8, 16, 32} {
				gbs = append(gbs, menuItem{label: fmt.Sprintf("%d GB", n), value: fmt.Sprint(n * 1024)})
			}
			gbs = append(gbs, menuItem{label: "Custom\u2026", value: custom})
			u.menu("Memory", gbs, func(v string) {
				if v == custom {
					u.prompt("RAM (MB)", "2048", func(ram string) { withDisk(vcpus, ram) })
				} else {
					withDisk(vcpus, v)
				}
			})
		}
		var cpuItems []menuItem
		for _, n := range []int{1, 2, 4, 6, 8, 12, 16} {
			if n > runtime.NumCPU() {
				continue
			}
			label := fmt.Sprintf("%d vCPUs", n)
			if n == 1 {
				label = "1 vCPU"
			}
			cpuItems = append(cpuItems, menuItem{label: label, value: fmt.Sprint(n)})
		}
		cpuItems = append(cpuItems, menuItem{label: "Custom\u2026", value: custom})
		u.menu("vCPUs", cpuItems, func(v string) {
			if v == custom {
				u.prompt("vCPUs", "2", withRAM)
			} else {
				withRAM(v)
			}
		})
	})
}

func (u *ui) actionClone() {
	if u.focus != 0 {
		return
	}
	vm := u.selVM()
	if vm == "" {
		return
	}
	if _, err := exec.LookPath("virt-clone"); err != nil {
		u.errorPopup("virt-clone not found on PATH")
		return
	}
	u.prompt("Clone "+vm+" to", vm+"-clone", func(name string) {
		if !validName(name) {
			u.errorPopup("invalid clone name")
			return
		}
		u.runInTerminal("virt-clone", "--original", vm, "--name", name, "--auto-clone")
	})
}

func (u *ui) actionDelete() {
	switch u.focus {
	case 0:
		vm := u.selVM()
		if vm == "" {
			return
		}
		u.prompt("Type the VM name to confirm (removes all storage)", "", func(text string) {
			if text != vm {
				u.errorPopup("name did not match; not deleting")
				return
			}
			go func() {
				if err := u.kvm.Delete(vm); err != nil {
					u.errorPopup(err.Error())
				}
				u.refresh()
			}()
		})
	case 1:
		vm, snap := u.selVM(), u.selSnap()
		if snap == "" {
			return
		}
		u.confirm("Delete snapshot", "Delete snapshot "+snap+" of "+vm+"?", func() {
			u.virshGo("snapshot-delete", vm, snap)
		})
	}
}

func (u *ui) actionRevert() {
	if u.focus != 1 {
		return
	}
	vm, snap := u.selVM(), u.selSnap()
	if snap == "" {
		return
	}
	u.confirm("Revert snapshot", "Revert "+vm+" to snapshot "+snap+"?", func() {
		u.virshGo("snapshot-revert", vm, snap)
	})
}

func (u *ui) initConfirm() {
	u.confirm("Initialize", "Create ~/KVM layout and storage pools?", func() {
		go func() {
			if err := u.kvm.Init(); err != nil {
				u.errorPopup(err.Error())
			}
			u.refresh()
		}()
	})
}

func (u *ui) startDaemon() {
	svc := u.kvm.Service()
	if svc == "" {
		u.errorPopup("no libvirtd.service or virtqemud.service unit found")
		return
	}
	u.runInTerminal("systemctl", "start", svc)
}

func (u *ui) stopAllConfirm() {
	u.confirm("Stop all", "Stop all running VMs and the libvirt daemon, then quit?", func() {
		u.mu.Lock()
		u.stopAll = true
		u.mu.Unlock()
		u.quit()
	})
}

// must run synchronously in the keybinding handler: suspending from a side
// goroutine races the main loop's flush and deadlocks tcell's screen mutex
func (u *ui) runInTerminal(name string, args ...string) {
	u.g.Suspend()
	cmd := exec.Command(name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Run()
	fmt.Print("\nPress enter to return")
	// can't wait for \n: the tty may not translate \r, so accept either
	r := bufio.NewReader(os.Stdin)
	for {
		c, err := r.ReadByte()
		if c == '\n' || c == '\r' || err != nil {
			break
		}
	}
	u.g.Resume()
	// tcell sees no diff after the shell scribbled over the terminal: force full repaint
	gocui.Screen.Clear()
	u.refresh()
}

// --- popups ---

type menuItem struct{ label, value string }

func filterItems(items []menuItem, query string) []menuItem {
	if query == "" {
		return items
	}
	q := strings.ToLower(query)
	var out []menuItem
	for _, it := range items {
		if strings.Contains(strings.ToLower(it.label), q) {
			out = append(out, it)
		}
	}
	return out
}

func osMenuItems(lines []string) []menuItem {
	items := []menuItem{{label: "Auto-detect from ISO", value: ""}}
	for _, l := range lines {
		value := strings.TrimSpace(strings.SplitN(l, ",", 2)[0])
		items = append(items, menuItem{label: l, value: value})
	}
	return items
}

func isoMenuItems(dir string, names []string, custom string) []menuItem {
	var isos []string
	for _, n := range names {
		if strings.HasSuffix(strings.ToLower(n), ".iso") {
			isos = append(isos, n)
		}
	}
	sort.Strings(isos)
	var items []menuItem
	for _, n := range isos {
		items = append(items, menuItem{label: n, value: filepath.Join(dir, n)})
	}
	return append(items, menuItem{label: "Custom path\u2026", value: custom})
}

type menuState struct {
	title string
	items []menuItem
	query string
	sel   int
}

func (u *ui) popupOpen() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.popup
}

func (u *ui) popupPos(body string) (int, int, int, int) {
	w, h := u.g.Size()
	u.mu.Lock()
	ms := u.activeMenu
	u.mu.Unlock()
	if ms != nil {
		pw := len(ms.title) + 24
		for _, it := range ms.items {
			if len(it.label)+4 > pw {
				pw = len(it.label) + 4
			}
		}
		if pw > w-4 {
			pw = w - 4
		}
		rows := len(filterItems(ms.items, ms.query))
		if max := h - 8; rows > max {
			rows = max
		}
		if rows < 1 {
			rows = 1
		}
		ph := rows + 2
		x0 := (w - pw) / 2
		y0 := (h - ph) / 2
		return x0, y0, x0 + pw, y0 + ph
	}
	pw := w / 2
	for _, line := range strings.Split(body, "\n") {
		if pw < len(line)+4 {
			pw = len(line) + 4
		}
	}
	if pw > w-2 {
		pw = w - 2
	}
	ph := strings.Count(body, "\n") + 2
	x0 := (w - pw) / 2
	y0 := (h - ph) / 2
	return x0, y0, x0 + pw, y0 + ph
}

func (u *ui) placePopup() {
	v, err := u.g.View("popup")
	if err != nil {
		return
	}
	x0, y0, x1, y1 := u.popupPos(v.Buffer())
	u.g.SetView("popup", x0, y0, x1, y1, 0)
}

func (u *ui) popupView(title, body string) (*gocui.View, error) {
	x0, y0, x1, y1 := u.popupPos(body)
	v, err := u.g.SetView("popup", x0, y0, x1, y1, 0)
	if err != nil && !gocui.IsUnknownView(err) {
		return nil, err
	}
	v.Frame = true
	v.Visible = true
	v.Title = title
	v.Clear()
	v.SetContent(body)
	u.g.SetViewOnTop("popup")
	u.g.SetCurrentView("popup")
	u.mu.Lock()
	u.popup = true
	u.mu.Unlock()
	return v, nil
}

// closePopup must only be called from keybinding handlers: it mutates gui state directly.
func (u *ui) closePopup() {
	if v, err := u.g.View("popup"); err == nil {
		v.Visible = false
		v.Editable = false
		v.Editor = gocui.DefaultEditor
		v.Highlight = false
	}
	u.g.DeleteViewKeybindings("popup")
	u.mu.Lock()
	u.popup = false
	u.activeMenu = nil
	u.mu.Unlock()
	u.g.SetCurrentView(panelNames[u.focus])
}

func (u *ui) confirm(title, body string, onYes func()) {
	u.g.Update(func(g *gocui.Gui) error {
		if _, err := u.popupView(title, body+"\n\n[y]es / [n]o"); err != nil {
			return err
		}
		yes := func(g *gocui.Gui, v *gocui.View) error {
			u.closePopup()
			onYes()
			return nil
		}
		no := func(g *gocui.Gui, v *gocui.View) error {
			u.closePopup()
			return nil
		}
		for _, k := range []interface{}{'y', gocui.KeyEnter} {
			g.SetKeybinding("popup", k, gocui.ModNone, yes)
		}
		for _, k := range []interface{}{'n', gocui.KeyEsc} {
			g.SetKeybinding("popup", k, gocui.ModNone, no)
		}
		return nil
	})
}

func (u *ui) prompt(title, initial string, onSubmit func(string)) {
	u.g.Update(func(g *gocui.Gui) error {
		v, err := u.popupView(title, initial)
		if err != nil {
			return err
		}
		v.Editable = true
		v.Editor = gocui.DefaultEditor
		v.Highlight = false
		// editable views render from the TextArea, not the view lines: seed it or
		// input appends to stale content from the previous prompt
		v.ClearTextArea()
		v.TextArea.TypeString(initial)
		v.RenderTextArea()
		submit := func(g *gocui.Gui, v *gocui.View) error {
			text := strings.TrimSpace(v.Buffer())
			u.closePopup()
			onSubmit(text)
			return nil
		}
		cancel := func(g *gocui.Gui, v *gocui.View) error {
			u.closePopup()
			return nil
		}
		g.SetKeybinding("popup", gocui.KeyEnter, gocui.ModNone, submit)
		g.SetKeybinding("popup", gocui.KeyEsc, gocui.ModNone, cancel)
		return nil
	})
}

// menu shows a filterable list popup; j/k type into the filter, arrows navigate.
func (u *ui) menu(title string, items []menuItem, onPick func(value string)) {
	u.g.Update(func(g *gocui.Gui) error {
		ms := &menuState{title: title, items: items}
		v, err := u.popupView(title, "")
		if err != nil {
			return err
		}
		v.Editable = true
		v.Highlight = true
		v.SelBgColor = gocui.ColorBlue
		v.SelFgColor = gocui.ColorWhite
		u.mu.Lock()
		u.activeMenu = ms
		u.mu.Unlock()
		v.Editor = gocui.EditorFunc(func(v *gocui.View, key gocui.Key, ch rune, mod gocui.Modifier) bool {
			u.menuEdit(v, ms, key, ch)
			return true
		})
		pick := func(g *gocui.Gui, v *gocui.View) error {
			f := filterItems(ms.items, ms.query)
			if len(f) == 0 {
				return nil
			}
			value := f[ms.sel].value
			u.closePopup()
			onPick(value)
			return nil
		}
		cancel := func(g *gocui.Gui, v *gocui.View) error {
			u.closePopup()
			return nil
		}
		g.SetKeybinding("popup", gocui.KeyEnter, gocui.ModNone, pick)
		g.SetKeybinding("popup", gocui.KeyEsc, gocui.ModNone, cancel)
		u.renderMenu(v, ms)
		return nil
	})
}

func (u *ui) menuEdit(v *gocui.View, ms *menuState, key gocui.Key, ch rune) {
	page := v.InnerHeight()
	if page < 1 {
		page = 1
	}
	switch key {
	case gocui.KeyArrowUp:
		ms.sel--
	case gocui.KeyArrowDown:
		ms.sel++
	case gocui.KeyPgup:
		ms.sel -= page
	case gocui.KeyPgdn:
		ms.sel += page
	case gocui.KeyBackspace, gocui.KeyBackspace2:
		if r := []rune(ms.query); len(r) > 0 {
			ms.query = string(r[:len(r)-1])
			ms.sel = 0
		}
	default:
		if ch != 0 && unicode.IsPrint(ch) {
			ms.query += string(ch)
			ms.sel = 0
		}
	}
	u.renderMenu(v, ms)
}

func (u *ui) renderMenu(v *gocui.View, ms *menuState) {
	f := filterItems(ms.items, ms.query)
	if ms.sel > len(f)-1 {
		ms.sel = len(f) - 1
	}
	if ms.sel < 0 {
		ms.sel = 0
	}
	lines := make([]string, len(f))
	for i, it := range f {
		lines[i] = it.label
	}
	v.Clear()
	v.SetContent(strings.Join(lines, "\n"))
	v.Title = ms.title + " (type to filter): " + ms.query
	u.placePopup()
	v.SetCursor(0, ms.sel)
	if oy := v.OriginY(); ms.sel < oy {
		v.SetOriginY(ms.sel)
	} else if ih := v.InnerHeight(); ih > 0 && ms.sel >= oy+ih {
		v.SetOriginY(ms.sel - ih + 1)
	}
}

func (u *ui) errorPopup(msg string) {
	u.message("Error", msg)
}

func (u *ui) message(title, msg string) {
	u.g.Update(func(g *gocui.Gui) error {
		if _, err := u.popupView(title, msg+"\n\n(enter/esc to close)"); err != nil {
			return err
		}
		closeFn := func(g *gocui.Gui, v *gocui.View) error {
			u.closePopup()
			return nil
		}
		for _, k := range []interface{}{gocui.KeyEnter, gocui.KeyEsc} {
			g.SetKeybinding("popup", k, gocui.ModNone, closeFn)
		}
		return nil
	})
}

func (u *ui) helpPopup() {
	// flow-packed so it fits an 80x24 terminal
	section := func(title string, items []string) []string {
		if len(items) == 0 {
			return nil
		}
		lines := wrapHints(items, 72)
		out := []string{title}
		for _, l := range lines {
			out = append(out, "  "+l)
		}
		return append(out, "")
	}
	flow := func(panel int, global bool) []string {
		var items []string
		for _, a := range actionTable() {
			match := global && a.panels == nil
			if !global {
				for _, p := range a.panels {
					if p == panel {
						match = true
					}
				}
			}
			if match {
				items = append(items, u.keys[a.name]+" "+a.label)
			}
		}
		return items
	}
	var lines []string
	lines = append(lines, section("Global:", flow(-1, true))...)
	lines = append(lines, "  arrows / tab / shift-tab / ctrl-c  fixed navigation and quit", "")
	lines = append(lines, section("VMs:", flow(0, false))...)
	lines = append(lines, section("Snapshots:", flow(1, false))...)
	lines = append(lines, section("Networks:", flow(2, false))...)
	lines = append(lines, "Pools: view only", "", "(enter/esc to close)")
	u.g.Update(func(g *gocui.Gui) error {
		if _, err := u.popupView("Keybindings", strings.Join(lines, "\n")); err != nil {
			return err
		}
		closeFn := func(g *gocui.Gui, v *gocui.View) error {
			u.closePopup()
			return nil
		}
		for _, k := range []interface{}{gocui.KeyEnter, gocui.KeyEsc} {
			g.SetKeybinding("popup", k, gocui.ModNone, closeFn)
		}
		return nil
	})
}
