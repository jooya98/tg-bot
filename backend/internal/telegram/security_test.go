package telegram

import (
	"net"
	"testing"
)

func TestIsPublicIPRejectsLocalAndPrivateRanges(t *testing.T) {
	for _, raw := range []string{
		"127.0.0.1",
		"10.0.0.1",
		"172.16.0.1",
		"192.168.1.1",
		"169.254.169.254",
		"::1",
		"fc00::1",
	} {
		if isPublicIP(net.ParseIP(raw)) {
			t.Fatalf("expected %s to be rejected", raw)
		}
	}
}

func TestDeliveryMethodChoosesTelegramMediaKind(t *testing.T) {
	tests := []struct {
		kind, format, method, field string
	}{
		{"audio", "mp3", "sendAudio", "audio"},
		{"video", "mp4", "sendVideo", "video"},
		{"document", "pdf", "sendDocument", "document"},
		{"unknown", "flac", "sendAudio", "audio"},
		{"unknown", "webm", "sendVideo", "video"},
	}
	for _, test := range tests {
		method, field := deliveryMethod(test.kind, test.format)
		if method != test.method || field != test.field {
			t.Errorf("%s/%s => %s/%s, want %s/%s", test.kind, test.format, method, field, test.method, test.field)
		}
	}
}

func TestSafeStagingKeyRejectsTraversalAndAbsolutePaths(t *testing.T) {
	for _, key := range []string{"../secret", "/etc/passwd", ".", "", "job/../../secret"} {
		if safeStagingKey(key) {
			t.Errorf("expected staging key %q to be rejected", key)
		}
	}
	for _, key := range []string{"44/video.mp4", "job-01/audio.m4a"} {
		if !safeStagingKey(key) {
			t.Errorf("expected staging key %q to be accepted", key)
		}
	}
}
