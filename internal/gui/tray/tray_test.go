package tray

import "testing"

func TestRecordingLabel(t *testing.T) {
	if got := recordingLabel(false); got != "Record Area" {
		t.Errorf("idle label = %q, want Record Area", got)
	}
	if got := recordingLabel(true); got != "Stop Recording" {
		t.Errorf("recording label = %q, want Stop Recording", got)
	}
}
