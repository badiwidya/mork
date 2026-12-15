package session

import (
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/badiwidya/mdr/internal/sanitize"
)

var errUnsupportedDestination = errors.New("unsupported link destination")

func resolveLocalLink(baseDir, dest string) (string, error) {
	trimmed := strings.TrimSpace(dest)
	if trimmed == "" {
		return "", fmt.Errorf("%w: empty destination", errUnsupportedDestination)
	}
	if strings.ContainsAny(trimmed, "#?") {
		return "", fmt.Errorf("%w %q", errUnsupportedDestination, sanitize.Diagnostic(trimmed))
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("%w %q", errUnsupportedDestination, sanitize.Diagnostic(trimmed))
	}
	if u.Scheme != "" || u.Host != "" || u.Opaque != "" || u.Path == "" {
		return "", fmt.Errorf("%w %q", errUnsupportedDestination, sanitize.Diagnostic(trimmed))
	}
	target := u.Path
	if filepath.IsAbs(target) {
		return filepath.Clean(target), nil
	}
	if baseDir == "" {
		return filepath.Clean(target), nil
	}
	return filepath.Join(baseDir, target), nil
}
