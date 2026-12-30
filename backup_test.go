package main

import "testing"

func TestKeepLogLine(t *testing.T) {
	for line, want := range map[string]bool{
		"Backup     [##############................]  47%":                   false,
		"Backup [=================================================>] 100%":   false,
		"Receiving  ...Library/foo.plist":                                    false,
		"Sending '/backups/x/Status.plist' (189 Bytes)":                      false,
		"[==================================================] 100% Finished": false,
		"Status.plist":                   false,
		"Backup Successful.":             true,
		"Backup Failed.":                 true,
		"Backup Aborted.":                true,
		"Received 75 files from device.": true,
		"ErrorCode 208: Device locked (MBErrorDomain/208)": true,
	} {
		if got := keepLogLine(line); got != want {
			t.Errorf("keepLogLine(%q) = %v, want %v", line, got, want)
		}
	}
}
