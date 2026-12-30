package main

import (
	"testing"
	"time"
)

func TestDurationEnv(t *testing.T) {
	const key = "IOWNCLOUD_TEST_DURATION"
	for v, want := range map[string]time.Duration{
		"":    time.Hour,
		"12h": 12 * time.Hour,
		"90m": 90 * time.Minute,
		"abc": time.Hour,
		"-1h": time.Hour,
		"0s":  time.Hour,
	} {
		t.Setenv(key, v)
		if got := durationEnv(key, time.Hour); got != want {
			t.Errorf("durationEnv(%q) = %s, want %s", v, got, want)
		}
	}
}
