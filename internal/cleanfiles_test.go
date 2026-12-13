package internal

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCleanupOutputDir(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir(outputDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldFile := filepath.Join(outputDir, "old.png")
	recentFile := filepath.Join(outputDir, "recent.png")
	hiddenFile := filepath.Join(outputDir, ".keep")
	for _, name := range []string{oldFile, recentFile, hiddenFile} {
		if err := os.WriteFile(name, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	oldTime := time.Now().Add(-outputTTL - time.Minute)
	if err := os.Chtimes(oldFile, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(outputDir, "directory"), 0o755); err != nil {
		t.Fatal(err)
	}

	CleanupOutputDir()
	if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
		t.Errorf("old file still exists; stat error = %v", err)
	}
	for _, name := range []string{recentFile, hiddenFile, filepath.Join(outputDir, "directory")} {
		if _, err := os.Stat(name); err != nil {
			t.Errorf("%s should remain: %v", name, err)
		}
	}
}
