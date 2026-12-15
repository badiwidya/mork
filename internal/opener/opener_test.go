package opener

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeFakeLauncher(t *testing.T, dir, script string) {
	t.Helper()
	path := filepath.Join(dir, launcherBin)
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("WriteFile(fake launcher) error = %v", err)
	}
}

func TestOpenRejectsInvalidTargets(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		target string
	}{
		{name: "empty", target: ""},
		{name: "nul byte", target: "https://example.com/\x00"},
		{name: "carriage return", target: "https://example.com/\r"},
		{name: "newline", target: "https://example.com/\n"},
		{name: "escape", target: "https://example.com/\x1b[31m"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if err := Open(tt.target); err == nil {
				t.Errorf("Open(%q) error = nil, want invalid target error", tt.target)
			} else if !strings.Contains(err.Error(), "invalid") {
				t.Errorf("Open(%q) error = %q, want containing %q", tt.target, err.Error(), "invalid")
			}
		})
	}
}

// The remaining cases mutate PATH, so they must not run in parallel.
func TestOpenerPassesArgWithoutShellAndIsolatesOutput(t *testing.T) {
	t.Run("shell metacharacters reach launcher as plain data", func(t *testing.T) {
		dir := t.TempDir()
		recordPath := filepath.Join(dir, "recorded.txt")
		script := fmt.Sprintf("#!/bin/sh\nprintf '%%s' \"$1\" > %q\nprintf 'noise\\n'\n", recordPath)
		writeFakeLauncher(t, dir, script)
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

		target := "https://example.com/?q=$(touch pwned);echo hi"
		if err := Open(target); err != nil {
			t.Fatalf("Open(%q) error = %v, want nil", target, err)
		}
		recorded, err := os.ReadFile(recordPath)
		if err != nil {
			t.Fatalf("ReadFile(recorded argv) error = %v", err)
		}
		if string(recorded) != target {
			t.Errorf("recorded argv[1] = %q, want exact target %q", recorded, target)
		}
		wd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		for _, marker := range []string{filepath.Join(wd, "pwned"), filepath.Join(dir, "pwned")} {
			if _, err := os.Stat(marker); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("marker %q stat error = %v, want not exists (shell must not run)", marker, err)
			}
		}
	})

	t.Run("missing launcher", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())

		err := Open("https://example.com")
		if err == nil {
			t.Fatal("Open() error = nil, want unavailable error")
		}
		if !strings.Contains(err.Error(), "external viewer unavailable") || !strings.Contains(err.Error(), launcherBin) {
			t.Errorf("Open() error = %q, want unavailable / %s explanation", err.Error(), launcherBin)
		}
	})

	t.Run("non-zero exit reports sanitized stderr", func(t *testing.T) {
		dir := t.TempDir()
		script := "#!/bin/sh\nprintf '%s\\n' '\x1b[31mno browser\x1b[0m' >&2\nexit 3\n"
		writeFakeLauncher(t, dir, script)
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

		err := Open("https://example.com")
		if err == nil {
			t.Fatal("Open() error = nil, want launch failure error")
		}
		if !strings.Contains(err.Error(), "no browser") {
			t.Errorf("Open() error = %q, want containing sanitized stderr %q", err.Error(), "no browser")
		}
		if strings.Contains(err.Error(), "\x1b") {
			t.Errorf("Open() error = %q, want no escape sequence", err.Error())
		}
	})

	t.Run("foreground viewer exceeds grace period", func(t *testing.T) {
		dir := t.TempDir()
		finishedPath := filepath.Join(dir, "finished.txt")
		script := fmt.Sprintf("#!/bin/sh\nsleep 1\nprintf done > %q\n", finishedPath)
		writeFakeLauncher(t, dir, script)
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

		start := time.Now()
		if err := openWithGrace("https://example.com", 30*time.Millisecond); err != nil {
			t.Fatalf("openWithGrace() error = %v, want nil past grace window", err)
		}
		if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
			t.Errorf("openWithGrace() took %v, want prompt return after grace period", elapsed)
		}

		// The grace window must not kill the viewer: it runs to completion.
		deadline := time.Now().Add(3 * time.Second)
		for {
			if _, err := os.Stat(finishedPath); err == nil {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("foreground viewer did not finish after grace period, want it left running")
			}
			time.Sleep(10 * time.Millisecond)
		}
	})
}
