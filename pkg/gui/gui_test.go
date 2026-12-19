package gui

import (
	"reflect"
	"testing"
)

func TestWrapHints(t *testing.T) {
	cases := []struct {
		name  string
		items []string
		width int
		want  []string
	}{
		{"one line", []string{"a", "b", "c"}, 20, []string{"a | b | c"}},
		{"exact fit", []string{"aa", "bb"}, 7, []string{"aa | bb"}},
		{"wrap at boundary", []string{"aa", "bb"}, 6, []string{"aa", "bb"}},
		{"oversized item own line", []string{"short", "a very long item", "x"}, 10, []string{"short", "a very long item", "x"}},
		{"empty input", nil, 10, nil},
		{"width zero treated as one", []string{"ab"}, 0, []string{"ab"}},
		{"mixed packing", []string{"a", "b", "c", "d"}, 5, []string{"a | b", "c | d"}},
	}
	for _, tc := range cases {
		got := wrapHints(tc.items, tc.width)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
}

func TestFilterItems(t *testing.T) {
	items := []menuItem{
		{label: "Auto-detect from ISO", value: ""},
		{label: "ubuntu24.04, ubuntunoble", value: "ubuntu24.04"},
		{label: "generic", value: "generic"},
	}
	if got := filterItems(items, ""); len(got) != 3 {
		t.Errorf("empty query: got %d items", len(got))
	}
	if got := filterItems(items, "UBUNTU"); len(got) != 1 || got[0].value != "ubuntu24.04" {
		t.Errorf("case-insensitive: got %v", got)
	}
	if got := filterItems(items, "noble"); len(got) != 1 || got[0].value != "ubuntu24.04" {
		t.Errorf("alias match: got %v", got)
	}
	if got := filterItems(items, "zzz"); len(got) != 0 {
		t.Errorf("no match: got %v", got)
	}
	got := filterItems(items, "e")
	if len(got) != 3 || got[0].label != "Auto-detect from ISO" || got[2].label != "generic" {
		t.Errorf("order not kept: %v", got)
	}
}

func TestOSMenuItems(t *testing.T) {
	got := osMenuItems([]string{"ubuntu24.04, ubuntunoble", "generic"})
	if len(got) != 3 {
		t.Fatalf("got %v", got)
	}
	if got[0].label != "Auto-detect from ISO" || got[0].value != "" {
		t.Errorf("first item: %+v", got[0])
	}
	if got[1].label != "ubuntu24.04, ubuntunoble" || got[1].value != "ubuntu24.04" {
		t.Errorf("alias line: %+v", got[1])
	}
	if got[2].value != "generic" {
		t.Errorf("plain line: %+v", got[2])
	}
}

func TestISOMenuItems(t *testing.T) {
	got := isoMenuItems("/root/iso", []string{"b.iso", "a.iso", "c.ISO", "readme.txt", "noext"}, "@custom")
	if len(got) != 4 {
		t.Fatalf("got %v", got)
	}
	if got[0].label != "a.iso" || got[1].label != "b.iso" || got[2].label != "c.ISO" {
		t.Errorf("sorted case-insensitive .iso filter: %v", got)
	}
	if got[0].value != "/root/iso/a.iso" {
		t.Errorf("full path value: %q", got[0].value)
	}
	if got[3].label != "Custom path…" || got[3].value != "@custom" {
		t.Errorf("custom last: %+v", got[3])
	}
	if only := isoMenuItems("/d", nil, "@c"); len(only) != 1 || only[0].value != "@c" {
		t.Errorf("empty input: %v", only)
	}
}
