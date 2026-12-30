package main

import (
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/BurntSushi/toml"
)

// TestLocaleKeys checks that every locale has exactly the message IDs of en.toml.
func TestLocaleKeys(t *testing.T) {
	en := localeKeys(t, "locales/en.toml")
	files, _ := filepath.Glob("locales/*.toml")
	for _, f := range files {
		if filepath.Base(f) == "en.toml" {
			continue
		}
		got := localeKeys(t, f)
		for k := range en {
			if !got[k] {
				t.Errorf("%s: missing %s", f, k)
			}
		}
		for k := range got {
			if !en[k] {
				t.Errorf("%s: unknown %s", f, k)
			}
		}
	}
}

var pluralForms = map[string]bool{"zero": true, "one": true, "two": true, "few": true, "many": true, "other": true}

func localeKeys(t *testing.T, path string) map[string]bool {
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := toml.Unmarshal(b, &m); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	keys := map[string]bool{}
	var walk func(prefix string, m map[string]any)
	walk = func(prefix string, m map[string]any) {
		names := make([]string, 0, len(m))
		for k := range m {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			sub, ok := m[k].(map[string]any)
			plural := ok
			for sk := range sub {
				plural = plural && pluralForms[sk]
			}
			if ok && !plural {
				walk(prefix+k+".", sub)
			} else {
				keys[prefix+k] = true
			}
		}
	}
	walk("", m)
	return keys
}
