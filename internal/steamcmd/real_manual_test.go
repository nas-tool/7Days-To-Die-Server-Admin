package steamcmd

import (
	"context"
	"os"
	"testing"
)

func TestDownloadRealArchive_Manual(t *testing.T) {
	if os.Getenv("REAL_STEAMCMD") != "1" {
		t.Skip("manual check")
	}
	url := os.Getenv("REAL_STEAMCMD_URL")
	dir := t.TempDir()
	path, err := download(context.Background(), url, dir, func(percent int, message string) {
		t.Logf("%d%% %s", percent, message)
	})
	if err != nil {
		t.Fatalf("real download failed: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	t.Logf("downloaded %s (%d bytes)", path, info.Size())
	if err := extract(path, dir); err != nil {
		t.Fatalf("extract failed: %v", err)
	}
	if _, err := os.Stat(dir + "/" + ExecutableName()); err != nil {
		if _, winErr := os.Stat(dir + "/steamcmd.exe"); winErr != nil {
			t.Fatalf("executable missing after extract: %v", err)
		}
	}
}
