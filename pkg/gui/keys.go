package gui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/jesseduffield/gocui"
)

type action struct {
	name, def, label string
	panels           []int
	run              func(u *ui)
}

func actionTable() []action {
	return []action{
		{"quit", "q", "quit", nil, func(u *ui) { u.quit() }},
		{"stopAll", "Q", "stop all VMs + daemon, quit", nil, func(u *ui) { u.stopAllConfirm() }},
		{"refresh", "R", "refresh", nil, func(u *ui) { u.refresh() }},
		{"init", "I", "init ~/KVM + pools", nil, func(u *ui) { u.initConfirm() }},
		{"daemon", "D", "start libvirt daemon", nil, func(u *ui) { u.startDaemon() }},
		{"help", "?", "help", nil, func(u *ui) { u.helpPopup() }},
		{"prevTab", "[", "previous details tab", nil, func(u *ui) { u.tab(-1) }},
		{"nextTab", "]", "next details tab", nil, func(u *ui) { u.tab(1) }},
		{"scrollUp", "<pgup>", "scroll details up", nil, func(u *ui) { u.scrollMain(-1) }},
		{"scrollDown", "<pgdn>", "scroll details down", nil, func(u *ui) { u.scrollMain(1) }},
		{"up", "k", "move up", nil, func(u *ui) { u.move(-1) }},
		{"down", "j", "move down", nil, func(u *ui) { u.move(1) }},
		{"prevPanel", "h", "previous panel", nil, func(u *ui) { u.switchPanel(-1) }},
		{"nextPanel", "l", "next panel", nil, func(u *ui) { u.switchPanel(1) }},
		{"start", "s", "start", []int{0, 2}, func(u *ui) { u.actionStart() }},
		{"stop", "S", "stop", []int{0, 2}, func(u *ui) { u.actionStop() }},
		{"forceOff", "K", "force off", []int{0}, func(u *ui) { u.actionForceOff() }},
		{"reboot", "r", "reboot", []int{0}, func(u *ui) { u.vmAction("reboot") }},
		{"pause", "p", "pause/resume", []int{0}, func(u *ui) { u.actionPauseResume() }},
		{"autostart", "a", "autostart", []int{0}, func(u *ui) { u.actionAutostart() }},
		{"console", "c", "console", []int{0}, func(u *ui) { u.actionConsole() }},
		{"viewer", "g", "viewer", []int{0}, func(u *ui) { u.actionViewer() }},
		{"edit", "e", "edit XML", []int{0}, func(u *ui) { u.actionEdit() }},
		{"new", "n", "new", []int{0, 1, 2}, func(u *ui) { u.actionNew() }},
		{"clone", "C", "clone", []int{0}, func(u *ui) { u.actionClone() }},
		{"delete", "d", "delete", []int{0, 1}, func(u *ui) { u.actionDelete() }},
		{"revert", "v", "revert", []int{1}, func(u *ui) { u.actionRevert() }},
	}
}

func defaultKeys() map[string]string {
	m := make(map[string]string, len(actionTable()))
	for _, a := range actionTable() {
		m[a.name] = a.def
	}
	return m
}

func ctrlKey(letter byte) gocui.Key {
	return gocui.Key(int(gocui.KeyCtrlA) + int(letter-'a'))
}

func parseKey(s string) (interface{}, error) {
	if s == "" {
		return nil, fmt.Errorf("empty key")
	}
	if len([]rune(s)) == 1 {
		r, _ := utf8DecodeRuneInString(s)
		return r, nil
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "<c-") && len(lower) == 5 && lower[3] >= 'a' && lower[3] <= 'z' {
		return ctrlKey(lower[3]), nil
	}
	names := map[string]gocui.Key{
		"<tab>": gocui.KeyTab, "<backtab>": gocui.KeyBacktab, "<enter>": gocui.KeyEnter,
		"<esc>": gocui.KeyEsc, "<space>": gocui.KeySpace, "<pgup>": gocui.KeyPgup,
		"<pgdn>": gocui.KeyPgdn, "<up>": gocui.KeyArrowUp, "<down>": gocui.KeyArrowDown,
		"<left>": gocui.KeyArrowLeft, "<right>": gocui.KeyArrowRight,
		"<home>": gocui.KeyHome, "<end>": gocui.KeyEnd,
	}
	if k, ok := names[lower]; ok {
		return k, nil
	}
	return nil, fmt.Errorf("unknown key %q", s)
}

func utf8DecodeRuneInString(s string) (rune, int) {
	for _, r := range s {
		return r, len(s)
	}
	return 0, 0
}

// keys that fixed bindings and popups own: actions may never take them
var reservedKeys = []string{"<up>", "<down>", "<left>", "<right>", "<tab>", "<backtab>", "<c-c>", "<enter>", "<esc>"}

func LoadKeys(path string) (map[string]string, error) {
	merged := defaultKeys()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return merged, nil
		}
		return nil, fmt.Errorf("%s: %v", path, err)
	}
	var cfg struct {
		Keybindings map[string]string `json:"keybindings"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("%s: invalid JSON: %v", path, err)
	}
	for name, key := range cfg.Keybindings {
		if _, ok := merged[name]; !ok {
			return nil, fmt.Errorf("%s: unknown action %q", path, name)
		}
		if _, err := parseKey(key); err != nil {
			return nil, fmt.Errorf("%s: action %q: %v", path, name, err)
		}
		merged[name] = key
	}
	reserved := map[string]bool{}
	for _, rk := range reservedKeys {
		k, _ := parseKey(rk)
		reserved[fmt.Sprintf("%T%v", k, k)] = true
	}
	seen := map[string]string{}
	for _, a := range actionTable() {
		ks := merged[a.name]
		k, _ := parseKey(ks)
		id := fmt.Sprintf("%T%v", k, k)
		if reserved[id] {
			return nil, fmt.Errorf("%s: action %q uses reserved key %q (fixed navigation/popup key)", path, a.name, ks)
		}
		if other, dup := seen[id]; dup {
			return nil, fmt.Errorf("%s: actions %q and %q both use key %q", path, other, a.name, ks)
		}
		seen[id] = a.name
	}
	return merged, nil
}
