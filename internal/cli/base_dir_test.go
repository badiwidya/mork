package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadInputBaseDir(t *testing.T) {
	t.Parallel()

	t.Run("piped stdin uses launch directory", func(t *testing.T) {
		t.Parallel()

		launchDir := t.TempDir()
		got, err := loadInput(nil, false, strings.NewReader("# Snapshot\n"), func() (string, error) {
			return launchDir, nil
		})
		if err != nil {
			t.Fatalf("loadInput() error = %v, want nil", err)
		}
		if got.baseDir != launchDir {
			t.Errorf("baseDir = %q, want launch dir %q", got.baseDir, launchDir)
		}
		if got.name != "stdin" {
			t.Errorf("name = %q, want stdin", got.name)
		}
	})

	t.Run("explicit path uses file parent directory", func(t *testing.T) {
		t.Parallel()

		launchDir := t.TempDir()
		docDir := filepath.Join(t.TempDir(), "nested")
		if err := os.MkdirAll(docDir, 0o750); err != nil {
			t.Fatal(err)
		}
		docPath := filepath.Join(docDir, "guide.md")
		if err := os.WriteFile(docPath, []byte("# Guide\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		got, err := loadInput([]string{docPath}, false, strings.NewReader("# Ignored\n"), func() (string, error) {
			return launchDir, nil
		})
		if err != nil {
			t.Fatalf("loadInput() error = %v, want nil", err)
		}
		if got.baseDir != docDir {
			t.Errorf("baseDir = %q, want file parent %q", got.baseDir, docDir)
		}
		if got.baseDir == launchDir {
			t.Errorf("baseDir = %q, should not use launch dir", got.baseDir)
		}
	})
}
