package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/nicksnyder/go-i18n/v2/i18n"
)

func testApp(t *testing.T) *App {
	t.Helper()
	b, err := loadBundle(os.DirFS("."))
	if err != nil {
		t.Fatal(err)
	}
	return &App{bundle: b}
}

// resolved returns the language a localizer picks.
func resolved(l *i18n.Localizer) string {
	_, tag, _ := l.LocalizeWithTag(&i18n.LocalizeConfig{MessageID: "app.name"})
	return tag.String()
}

// TestLanguagesHaveLocales checks that the language list and locales/*.toml match one to one.
func TestLanguagesHaveLocales(t *testing.T) {
	listed := map[string]bool{}
	for _, l := range languages {
		listed[l.Code] = true
		if _, err := os.Stat(filepath.Join("locales", l.Code+".toml")); err != nil {
			t.Errorf("language %s has no locales/%s.toml", l.Code, l.Code)
		}
	}
	files, _ := filepath.Glob("locales/*.toml")
	for _, f := range files {
		if code := strings.TrimSuffix(filepath.Base(f), ".toml"); !listed[code] {
			t.Errorf("%s is not in the languages list", f)
		}
	}
}

// TestLanguagesResolve checks that picking a language in the switcher resolves to that same
// code, so the switcher marks it as selected and <html lang> is right.
func TestLanguagesResolve(t *testing.T) {
	a := testApp(t)
	for _, l := range languages {
		if got := resolved(a.uiLocalizer(l.Code, "de,en")); got != l.Code {
			t.Errorf("lang %s resolves to %s", l.Code, got)
		}
	}
}

// TestAcceptLanguage checks what common browser and iOS language headers resolve to.
func TestAcceptLanguage(t *testing.T) {
	a := testApp(t)
	for header, want := range map[string]string{
		"de-DE,de;q=0.9,en;q=0.8": "de",
		"fr-CA":                   "fr",
		"es-MX,es;q=0.9":          "es",
		"it-IT":                   "it",
		"pt-BR":                   "pt-BR",
		"zh-CN,zh;q=0.9":          "zh-Hans",
		"zh-Hans-CN":              "zh-Hans",
		"ja-JP":                   "ja",
		"ko-KR":                   "ko",
		"ru-RU":                   "ru",
		"tr-TR":                   "tr",
		"nl-BE":                   "nl",
		"pl-PL":                   "pl",
		"sv-SE":                   "en",
		"sv-SE,de;q=0.8":          "de",
		"pt-PT":                   "pt-BR",
		"zh-TW":                   "zh-Hans",
		"uk-UA":                   "en",
		"uk-UA,uk;q=0.9,ru;q=0.8": "ru",
		"":                        "en",
		"*":                       "en",
		"garbage;;q=x":            "en",
	} {
		if got := resolved(a.uiLocalizer("", header)); got != want {
			t.Errorf("Accept-Language %q resolves to %s, want %s", header, got, want)
		}
	}
}

// TestLocalePlurals checks that every plural message has a form for every count in every
// language, and that the form shows the count.
func TestLocalePlurals(t *testing.T) {
	a := testApp(t)
	var ids []string
	for id, vals := range localeValues(t, "locales/en.toml") {
		if len(vals) > 1 {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		t.Fatal("no plural messages in en.toml")
	}
	sort.Strings(ids)
	for _, l := range languages {
		loc := a.localizer(l.Code)
		for _, id := range ids {
			for _, n := range []int{0, 1, 2, 3, 5, 11, 21, 22, 25, 101, 1000000} {
				s, err := loc.Localize(&i18n.LocalizeConfig{MessageID: id, PluralCount: n, TemplateData: map[string]any{"Count": n}})
				// The form for exactly 1 may say it in words ("wczoraj" for "1 day ago").
				if err != nil || s == "" || (n != 1 && !strings.Contains(s, strconv.Itoa(n))) {
					t.Errorf("%s %s n=%d: %q %v", l.Code, id, n, s, err)
				}
			}
		}
	}
}

var placeholderRe = regexp.MustCompile(`{{\s*\.\w+\s*}}`)

// TestLocalePlaceholders checks that translations use the placeholders of the English text:
// none unknown, and none missing (a plural form may leave out {{.Count}}, but the message
// as a whole uses every placeholder).
func TestLocalePlaceholders(t *testing.T) {
	en := localeValues(t, "locales/en.toml")
	files, _ := filepath.Glob("locales/*.toml")
	for _, f := range files {
		for id, vals := range localeValues(t, f) {
			want := placeholders(en[id]...)
			all := map[string]bool{}
			for _, v := range vals {
				for p := range placeholders(v) {
					all[p] = true
					if !want[p] {
						t.Errorf("%s %s: unknown placeholder %s", f, id, p)
					}
				}
			}
			for p := range want {
				if !all[p] {
					t.Errorf("%s %s: missing placeholder %s", f, id, p)
				}
			}
		}
	}
}

func placeholders(vals ...string) map[string]bool {
	set := map[string]bool{}
	for _, v := range vals {
		for _, p := range placeholderRe.FindAllString(v, -1) {
			set[strings.Join(strings.Fields(p), "")] = true
		}
	}
	return set
}

// localeValues maps each message ID to its text, or to all its plural forms.
func localeValues(t *testing.T, path string) map[string][]string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := toml.Unmarshal(b, &m); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	out := map[string][]string{}
	var walk func(prefix string, m map[string]any)
	walk = func(prefix string, m map[string]any) {
		for k, v := range m {
			switch v := v.(type) {
			case string:
				out[prefix+k] = []string{v}
			case map[string]any:
				plural := true
				for sk := range v {
					plural = plural && pluralForms[sk]
				}
				if !plural {
					walk(prefix+k+".", v)
					continue
				}
				for _, s := range v {
					out[prefix+k] = append(out[prefix+k], s.(string))
				}
			}
		}
	}
	walk("", m)
	return out
}
