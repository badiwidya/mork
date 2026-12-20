package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func buildBinary(t *testing.T, extraBuildArgs ...string) string {
	t.Helper()

	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(wd, "..", "..")
	bin := filepath.Join(t.TempDir(), "mork")

	args := make([]string, 0, 4+len(extraBuildArgs))
	args = append(args, "build")
	args = append(args, extraBuildArgs...)
	args = append(args, "-o", bin, "./cmd/mork")

	cmd := exec.CommandContext(t.Context(), "go", args...)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return bin
}

func runBinary(t *testing.T, bin, path string) (stdout, stderr string, exitCode int) {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), bin, path)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf

	err := cmd.Run()
	if err == nil {
		return outBuf.String(), errBuf.String(), 0
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("run binary: %v", err)
	}
	return outBuf.String(), errBuf.String(), exitErr.ExitCode()
}

func TestBinaryNonInteractiveStdoutClean(t *testing.T) {
	t.Parallel()

	bin := buildBinary(t)
	content := []byte("# Hi\n\nbody\n")
	path := filepath.Join(t.TempDir(), "doc.md")
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}

	stdout, stderr, code := runBinary(t, bin, path)
	if code == 0 {
		t.Fatalf("exit code = 0, want non-zero")
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	if !strings.Contains(stderr, "interactive terminal") {
		t.Errorf("stderr = %q, want interactive terminal explanation", stderr)
	}
}

func TestBinaryHelpAndVersionWithoutTerminal(t *testing.T) {
	t.Parallel()

	bin := buildBinary(t, "-ldflags", "-X github.com/badiwidya/mork/internal/cli.Version=v1.2.3")

	tests := []struct {
		name string
		arg  string
		want string
	}{
		{name: "help", arg: "--help", want: "usage: mork"},
		{name: "version", arg: "--version", want: "mork v1.2.3"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			stdout, stderr, code := runBinary(t, bin, tt.arg)
			if code != 0 {
				t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr)
			}
			if stderr != "" {
				t.Errorf("stderr = %q, want empty", stderr)
			}
			if !strings.Contains(stdout, tt.want) {
				t.Errorf("stdout = %q, want containing %q", stdout, tt.want)
			}
		})
	}
}
