package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// defaultUpdateRepo is where releases of this fork are published.
const defaultUpdateRepo = "lvo12/iowncloud"

// Updater asks GitHub once a day for the latest release, so the UI can show whether this is the
// newest version. IOWNCLOUD_UPDATE_REPO=off disables it.
type Updater struct {
	repo   string
	client *http.Client

	mu     sync.Mutex
	latest string // tag of the latest release, e.g. "v0.2.0"
	url    string // its release page
}

func newUpdater(repo string) *Updater {
	return &Updater{repo: repo, client: &http.Client{Timeout: 15 * time.Second}}
}

func (u *Updater) Run(ctx context.Context) {
	for {
		if err := u.check(ctx); err != nil && ctx.Err() == nil {
			log.Printf("update check: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(24 * time.Hour):
		}
	}
}

func (u *Updater) check(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/"+u.repo+"/releases/latest", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "iowncloud/"+version)
	resp, err := u.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", u.repo, resp.Status)
	}
	var rel struct {
		Tag string `json:"tag_name"`
		URL string `json:"html_url"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return err
	}
	u.mu.Lock()
	u.latest, u.url = rel.Tag, rel.URL
	u.mu.Unlock()
	return nil
}

// Status compares the running version with the latest release. known is false until a check
// succeeded, or when either version is not a release version (such as "dev" or a bare commit).
func (u *Updater) Status(current string) (latest, url string, newer, known bool) {
	if u == nil {
		return
	}
	u.mu.Lock()
	latest, url = u.latest, u.url
	u.mu.Unlock()
	cur, ok1 := parseSemver(current)
	lat, ok2 := parseSemver(latest)
	if !ok1 || !ok2 {
		return latest, url, false, false
	}
	return latest, url, compareSemver(lat, cur) > 0, true
}

// parseSemver reads "v1.2.3", also at the start of a git describe string like "v1.2.3-4-gabcdef0".
func parseSemver(s string) ([3]int, bool) {
	var v [3]int
	s = strings.TrimPrefix(s, "v")
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

func compareSemver(a, b [3]int) int {
	for i := range a {
		switch {
		case a[i] > b[i]:
			return 1
		case a[i] < b[i]:
			return -1
		}
	}
	return 0
}
