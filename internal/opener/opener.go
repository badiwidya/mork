package opener

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"

	"github.com/badiwidya/mork/internal/sanitize"
)

const launcherBin = "xdg-open"

const launchGracePeriod = 500 * time.Millisecond

const maxStderrBytes = 512

// Open launches target via xdg-open without invoking a shell.
func Open(target string) error {
	return openWithGrace(target, launchGracePeriod)
}

func openWithGrace(target string, grace time.Duration) error {
	if target == "" || strings.ContainsAny(target, "\x00\r\n\x1b") {
		return errors.New("invalid external target")
	}
	if _, err := exec.LookPath(launcherBin); err != nil {
		return fmt.Errorf("external viewer unavailable: %s not found", launcherBin)
	}

	//nolint:gosec // G204: launcher binary is fixed (xdg-open) and target is a validated http/https URL or local PDF path passed directly without a shell
	cmd := exec.CommandContext(context.Background(), launcherBin, target)
	cmd.Stdin = nil
	cmd.Stdout = io.Discard
	stderr := &cappedBuffer{limit: maxStderrBytes}
	cmd.Stderr = stderr

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("cannot launch external viewer: %s", sanitize.Diagnostic(err.Error()))
	}

	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	timer := time.NewTimer(grace)
	defer timer.Stop()

	select {
	case err := <-done:
		if err != nil {
			return formatLaunchError(err, stderr.String())
		}
		return nil
	case <-timer.C:
		// Viewer stayed running past the grace window; the goroutine above
		// reaps it cleanly since done is buffered.
		return nil
	}
}

type cappedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if remaining := c.limit - c.buf.Len(); remaining > 0 {
		c.buf.Write(p[:min(remaining, len(p))])
	}
	return len(p), nil
}

func (c *cappedBuffer) String() string {
	return c.buf.String()
}

func formatLaunchError(err error, stderr string) error {
	if detail := strings.TrimSpace(sanitize.Diagnostic(strings.TrimSpace(stderr))); detail != "" {
		return fmt.Errorf("external viewer failed (%s): %s", launcherBin, detail)
	}
	return fmt.Errorf("external viewer failed (%s): %s", launcherBin, sanitize.Diagnostic(err.Error()))
}
