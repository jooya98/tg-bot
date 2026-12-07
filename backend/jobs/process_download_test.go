package jobs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseResultFindsOnlyPrefixedJSONLine(t *testing.T) {
	result, err := parseResult("yt-dlp ready\nTG_BOT_RESULT={\"ok\":true,\"file_size\":123}\n")
	if err != nil {
		t.Fatal(err)
	}
	if string(result["ok"]) != "true" || string(result["file_size"]) != "123" {
		t.Fatalf("unexpected result: %#v", result)
	}
}

func TestValidateOutputRequiresARegularFileInsideStagingRoot(t *testing.T) {
	root := t.TempDir()
	job := filepath.Join(root, "52")
	if err := os.Mkdir(job, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(job, "sample.mp4")
	if err := os.WriteFile(file, []byte("media"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, key, size, hash, err := validateOutput(root, file, 100)
	if err != nil {
		t.Fatal(err)
	}
	if key != "52/sample.mp4" || size != 5 || len(hash) != 64 {
		t.Fatalf("unexpected output metadata: key=%q size=%d hash-length=%d", key, size, len(hash))
	}
	if _, _, _, _, err := validateOutput(root, "/etc/passwd", 100); err == nil {
		t.Fatal("expected a file outside staging to be rejected")
	}
}

func TestStagingCapacityReservesTheMaximumNextFile(t *testing.T) {
	if !stagingCapacityAvailable(0, 1_990_000_000, 3_000_000_000) {
		t.Fatal("an empty staging volume should accept one maximum-sized file")
	}
	if stagingCapacityAvailable(1_100_000_000, 1_990_000_000, 3_000_000_000) {
		t.Fatal("must reserve the configured maximum size before starting another job")
	}
	if stagingCapacityAvailable(-1, 100, 1000) {
		t.Fatal("negative staged usage must be rejected")
	}
	if !stagingCapacityAvailable(1_000_000_000, 99_000_000, 0) {
		t.Fatal("zero limit means no configured staging limit")
	}
}
