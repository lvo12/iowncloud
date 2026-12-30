package main

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/nicksnyder/go-i18n/v2/i18n"
	"golang.org/x/text/language"
)

// Languages offered in the UI and for notifications, each with locales/<code>.toml.
// The code must be the BCP 47 tag that file resolves to (see TestLanguagesResolve).
var languages = []struct{ Code, Name string }{
	{"en", "English"},
	{"de", "Deutsch"},
	{"es", "Español"},
	{"fr", "Français"},
	{"it", "Italiano"},
	{"nl", "Nederlands"},
	{"pl", "Polski"},
	{"pt-BR", "Português (Brasil)"},
	{"tr", "Türkçe"},
	{"ru", "Русский"},
	{"ja", "日本語"},
	{"ko", "한국어"},
	{"zh-Hans", "简体中文"},
}

func loadBundle(fsys fs.FS) (*i18n.Bundle, error) {
	b := i18n.NewBundle(language.English)
	b.RegisterUnmarshalFunc("toml", toml.Unmarshal)
	files, _ := fs.Glob(fsys, "locales/*.toml")
	for _, f := range files {
		if _, err := b.LoadMessageFileFS(fsys, f); err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(f), err)
		}
	}
	return b, nil
}

func (a *App) localizer(langs ...string) *i18n.Localizer {
	return i18n.NewLocalizer(a.bundle, langs...)
}

// uiLocalizer picks the UI language: the switcher's cookie first, then the browser's
// Accept-Language, limited to languages we have (see acceptLanguages).
func (a *App) uiLocalizer(cookie, acceptLanguage string) *i18n.Localizer {
	return a.localizer(append([]string{cookie}, acceptLanguages(acceptLanguage)...)...)
}

// acceptLanguages keeps the Accept-Language entries whose base language we have, in the
// browser's order. Left to itself the matcher serves a related language instead, such as
// Russian to someone who asked for Ukrainian; English is the better fallback.
func acceptLanguages(header string) []string {
	tags, _, err := language.ParseAcceptLanguage(header)
	if err != nil {
		return nil
	}
	var out []string
	for _, t := range tags {
		b, _ := t.Base()
		for _, l := range languages {
			if lb, _ := language.Make(l.Code).Base(); lb == b {
				out = append(out, t.String())
				break
			}
		}
	}
	return out
}

func tr(l *i18n.Localizer, id string, data map[string]any) string {
	s, err := l.Localize(&i18n.LocalizeConfig{MessageID: id, TemplateData: data})
	if err != nil && s == "" {
		return id
	}
	return s
}

func trn(l *i18n.Localizer, id string, n int, data map[string]any) string {
	if data == nil {
		data = map[string]any{}
	}
	data["Count"] = n
	s, err := l.Localize(&i18n.LocalizeConfig{MessageID: id, TemplateData: data, PluralCount: n})
	if err != nil && s == "" {
		return id
	}
	return s
}

func ago(l *i18n.Localizer, unix int64) string {
	if unix == 0 {
		return tr(l, "time.never", nil)
	}
	d := time.Since(time.Unix(unix, 0))
	switch {
	case d < time.Minute:
		return tr(l, "time.just_now", nil)
	case d < time.Hour:
		return trn(l, "time.minutes_ago", int(d.Minutes()), nil)
	case d < 24*time.Hour:
		return trn(l, "time.hours_ago", int(d.Hours()), nil)
	default:
		return trn(l, "time.days_ago", int(d.Hours()/24), nil)
	}
}

func duration(_ *i18n.Localizer, secs int64) string {
	switch {
	case secs < 0:
		return ""
	case secs < 60:
		return fmt.Sprintf("%d s", secs)
	case secs < 3600:
		return fmt.Sprintf("%d min", (secs+30)/60)
	default:
		return fmt.Sprintf("%d h %d min", secs/3600, secs%3600/60)
	}
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

func phaseText(l *i18n.Localizer, phase string) string {
	return tr(l, "phase."+phase, nil)
}

// ponytail: hand-kept table of recent iPhones; unknown identifiers fall back to the raw value.
var modelNames = map[string]string{
	"iPhone12,1": "iPhone 11", "iPhone12,3": "iPhone 11 Pro", "iPhone12,5": "iPhone 11 Pro Max", "iPhone12,8": "iPhone SE (2nd gen)",
	"iPhone13,1": "iPhone 12 mini", "iPhone13,2": "iPhone 12", "iPhone13,3": "iPhone 12 Pro", "iPhone13,4": "iPhone 12 Pro Max",
	"iPhone14,4": "iPhone 13 mini", "iPhone14,5": "iPhone 13", "iPhone14,2": "iPhone 13 Pro", "iPhone14,3": "iPhone 13 Pro Max",
	"iPhone14,6": "iPhone SE (3rd gen)", "iPhone14,7": "iPhone 14", "iPhone14,8": "iPhone 14 Plus",
	"iPhone15,2": "iPhone 14 Pro", "iPhone15,3": "iPhone 14 Pro Max", "iPhone15,4": "iPhone 15", "iPhone15,5": "iPhone 15 Plus",
	"iPhone16,1": "iPhone 15 Pro", "iPhone16,2": "iPhone 15 Pro Max", "iPhone17,3": "iPhone 16", "iPhone17,4": "iPhone 16 Plus",
	"iPhone17,1": "iPhone 16 Pro", "iPhone17,2": "iPhone 16 Pro Max", "iPhone17,5": "iPhone 16e",
	"iPad7,11": "iPad (7th generation)", "iPad7,12": "iPad (7th generation)",
	"iPad11,6": "iPad (8th generation)", "iPad11,7": "iPad (8th generation)",
	"iPad12,1": "iPad (9th generation)", "iPad12,2": "iPad (9th generation)",
	"iPad13,18": "iPad (10th generation)", "iPad13,19": "iPad (10th generation)",
	"iPad11,1": "iPad mini (5th generation)", "iPad11,2": "iPad mini (5th generation)",
	"iPad14,1": "iPad mini (6th generation)", "iPad14,2": "iPad mini (6th generation)",
	"iPad11,3": "iPad Air (3rd generation)", "iPad11,4": "iPad Air (3rd generation)",
	"iPad13,1": "iPad Air (4th generation)", "iPad13,2": "iPad Air (4th generation)",
	"iPad13,16": "iPad Air (5th generation)", "iPad13,17": "iPad Air (5th generation)",
}

func modelName(productType string) string {
	if n, ok := modelNames[productType]; ok {
		return n
	}
	return productType
}

func deviceLabel(d *Device) string {
	switch {
	case d.Name != "":
		return d.Name
	case d.ProductType != "":
		return modelName(d.ProductType)
	default:
		return shortUDID(d.UDID)
	}
}

func shortUDID(udid string) string {
	if len(udid) > 8 {
		return "…" + strings.ToUpper(udid[len(udid)-6:])
	}
	return udid
}
