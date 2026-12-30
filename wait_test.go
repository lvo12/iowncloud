package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestReadiness(t *testing.T) {
	onBattery := Battery{Known: true, Level: 45}
	charger := Battery{Known: true, Level: 80, OnPower: true}
	for _, c := range []struct {
		present, chargerOnly bool
		bat                  Battery
		want                 string
	}{
		{false, false, Battery{}, PhaseWaiting},
		{false, true, charger, PhaseWaiting},
		{true, false, onBattery, ""},
		{true, true, onBattery, PhaseCharger},
		{true, true, charger, ""},
		{true, true, Battery{Known: true, Level: 60, OnPower: true, Charging: true}, ""},
		{true, true, Battery{}, ""}, // battery unknown: don't block
	} {
		if got := readiness(c.present, c.chargerOnly, c.bat); got != c.want {
			t.Errorf("readiness(%v, %v, %+v) = %q, want %q", c.present, c.chargerOnly, c.bat, got, c.want)
		}
	}
}

func TestNotReadyError(t *testing.T) {
	if got := notReadyError(PhaseWaiting, Battery{}); !strings.Contains(got, "didn't show up on Wi-Fi within 3 minutes") {
		t.Errorf("waiting: %q", got)
	}
	got := notReadyError(PhaseCharger, Battery{Known: true, Level: 45})
	if !strings.Contains(got, "charger within 3 minutes (45 %, on battery)") || !strings.Contains(got, "only on a charger") {
		t.Errorf("charger: %q", got)
	}
}

func TestChargerOnlySetting(t *testing.T) {
	s, err := openStore(filepath.Join(t.TempDir(), "t.db"), assets)
	if err != nil {
		t.Fatal(err)
	}
	const udid = "00008030-0011282C0E10C02E"
	if _, err := s.EnsureDevice(udid); err != nil {
		t.Fatal(err)
	}
	d, err := s.Device(udid)
	if err != nil || d.ChargerOnly {
		t.Fatalf("new device: %+v %v", d, err)
	}
	d.ChargerOnly = true
	if err := s.UpdateDeviceSchedule(d); err != nil {
		t.Fatal(err)
	}
	if d, _ = s.Device(udid); !d.ChargerOnly {
		t.Error("charger_only not saved")
	}
}
