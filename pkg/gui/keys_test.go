package gui

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseKey(t *testing.T) {
	for _, ok := range []string{"s", "S", "?", "<tab>", "<PGUP>", "<c-r>", "<enter>", "<esc>", "<space>", "<home>", "<end>", "<c-z>", "<backtab>", "<up>", "<down>", "<left>", "<right>", "<pgdn>"} {
		if _, err := parseKey(ok); err != nil {
			t.Errorf("parseKey(%q) unexpected error: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "ab", "<nope>", "<c-1>", "<c->", "<c-aa>"} {
		if _, err := parseKey(bad); err == nil {
			t.Errorf("parseKey(%q) expected error", bad)
		}
	}
}

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadKeysMissing(t *testing.T) {
	keys, err := LoadKeys(filepath.Join(t.TempDir(), "nope.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(keys, defaultKeys()) {
		t.Fatal("missing file should yield defaults")
	}
}

func TestLoadKeysOverride(t *testing.T) {
	keys, err := LoadKeys(writeConfig(t, `{"keybindings":{"refresh":"<c-r>"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if keys["refresh"] != "<c-r>" {
		t.Fatal("override not applied")
	}
	for name, def := range defaultKeys() {
		if name != "refresh" && keys[name] != def {
			t.Fatalf("%s changed to %q", name, keys[name])
		}
	}
}

func TestLoadKeysErrors(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    string
	}{
		{"unknown action", `{"keybindings":{"bogus":"x"}}`, "bogus"},
		{"bad key", `{"keybindings":{"refresh":"ab"}}`, "ab"},
		{"collision", `{"keybindings":{"start":"r"}}`, "reboot"},
		{"fixed tab", `{"keybindings":{"refresh":"<tab>"}}`, "reserved"},
		{"enter reserved", `{"keybindings":{"refresh":"<enter>"}}`, "reserved"},
		{"invalid json", `{not json`, "invalid JSON"},
		{"unknown field", `{"keybindings":{},"extra":1}`, "unknown"},
	}
	for _, tc := range cases {
		_, err := LoadKeys(writeConfig(t, tc.content))
		if err == nil {
			t.Errorf("%s: expected error", tc.name)
		} else if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %q should contain %q", tc.name, err, tc.want)
		}
	}
}

func TestLoadKeysSwap(t *testing.T) {
	_, err := LoadKeys(writeConfig(t, `{"keybindings":{"start":"S","stop":"s"}}`))
	if err != nil {
		t.Fatalf("swap should be allowed: %v", err)
	}
}

func TestActionTableDefaults(t *testing.T) {
	count := map[string]int{}
	for _, a := range actionTable() {
		if _, err := parseKey(a.def); err != nil {
			t.Fatalf("action %s bad default %q: %v", a.name, a.def, err)
		}
		count[a.def]++
	}
	for key, n := range count {
		if n > 1 {
			t.Fatalf("default key %q used %d times", key, n)
		}
	}
	for _, rk := range reservedKeys {
		for _, a := range actionTable() {
			if strings.EqualFold(a.def, rk) {
				t.Fatalf("action %s uses reserved default %q", a.name, a.def)
			}
		}
	}
}
