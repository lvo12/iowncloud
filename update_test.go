package main

import "testing"

func TestUpdaterStatus(t *testing.T) {
	u := &Updater{latest: "v0.3.0", url: "https://example.org/r"}
	for cur, want := range map[string][2]bool{ // newer, known
		"v0.2.0":            {true, true},
		"v0.2.9-4-gabcdef0": {true, true},
		"v0.3.0":            {false, true},
		"v0.3.0-1-gabcdef0": {false, true},
		"v1.0.0":            {false, true},
		"dev":               {false, false},
		"7e9674f3b":         {false, false},
	} {
		if _, _, newer, known := u.Status(cur); newer != want[0] || known != want[1] {
			t.Errorf("Status(%q) = newer %v known %v, want %v", cur, newer, known, want)
		}
	}
	var none *Updater
	if _, _, _, known := none.Status("v0.2.0"); known {
		t.Error("nil updater must report unknown")
	}
}
