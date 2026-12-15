package session

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/badiwidya/mdr/internal/sanitize"
	"github.com/badiwidya/mdr/internal/source"
)

type linkKind uint8

const (
	linkUnknown linkKind = iota
	linkLocalMarkdown
	linkExternalURL
	linkExternalPDF
)

type resolvedLink struct {
	kind   linkKind
	target string
}

var errUnsupportedDestination = errors.New("unsupported link destination")

func unsupportedDestinationError(dest string) error {
	return fmt.Errorf("%w %q", errUnsupportedDestination, sanitize.Diagnostic(dest))
}

func resolveLink(baseDir, dest string) (resolvedLink, error) {
	trimmed := strings.TrimSpace(dest)
	if trimmed == "" {
		return resolvedLink{}, fmt.Errorf("%w: empty destination", errUnsupportedDestination)
	}
	if sanitize.Diagnostic(trimmed) != trimmed || strings.ContainsRune(trimmed, '\x00') {
		return resolvedLink{}, unsupportedDestinationError(trimmed)
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return resolvedLink{}, unsupportedDestinationError(trimmed)
	}
	if u.Scheme != "" {
		return resolveSchemeLink(u, trimmed)
	}
	return resolveLocalLink(baseDir, u, trimmed)
}

func resolveSchemeLink(u *url.URL, trimmed string) (resolvedLink, error) {
	isHTTP := strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https")
	if isHTTP && u.Host != "" && u.Opaque == "" {
		return resolvedLink{kind: linkExternalURL, target: trimmed}, nil
	}
	return resolvedLink{}, unsupportedDestinationError(trimmed)
}

func resolveLocalLink(baseDir string, u *url.URL, trimmed string) (resolvedLink, error) {
	if strings.ContainsAny(trimmed, "#?") {
		return resolvedLink{}, unsupportedDestinationError(trimmed)
	}
	if u.Host != "" || u.Opaque != "" || u.Path == "" {
		return resolvedLink{}, unsupportedDestinationError(trimmed)
	}
	target := resolveLocalPath(baseDir, u.Path)
	if strings.EqualFold(filepath.Ext(target), ".pdf") {
		safeTarget, err := validateLocalPDF(target)
		if err != nil {
			return resolvedLink{}, err
		}
		return resolvedLink{kind: linkExternalPDF, target: safeTarget}, nil
	}
	return resolvedLink{kind: linkLocalMarkdown, target: target}, nil
}

func resolveLocalPath(baseDir, path string) string {
	if filepath.IsAbs(path) || baseDir == "" {
		return filepath.Clean(path)
	}
	return filepath.Join(baseDir, path)
}

func validateLocalPDF(path string) (string, error) {
	cleanPath := filepath.Clean(path)
	safePath := sanitize.Diagnostic(cleanPath)
	absPath, err := filepath.Abs(cleanPath)
	if err != nil {
		return "", wrapLocalPDFError(safePath, err)
	}
	// Document links may reference any local file, so the allowed root is
	// the filesystem root; Abs above has already removed dot segments.
	root, err := os.OpenRoot(string(filepath.Separator))
	if err != nil {
		return "", wrapLocalPDFError(safePath, err)
	}
	defer func() { _ = root.Close() }()
	info, err := root.Stat(strings.TrimPrefix(absPath, string(filepath.Separator)))
	if err != nil {
		return "", wrapLocalPDFError(safePath, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("cannot open %q: %w", safePath, source.ErrIsDirectory)
	}
	// A leading dash would be parsed as a flag by xdg-open.
	if !filepath.IsAbs(cleanPath) && strings.HasPrefix(cleanPath, "-") {
		return "./" + cleanPath, nil
	}
	return cleanPath, nil
}

func wrapLocalPDFError(safePath string, err error) error {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("cannot open %q: %w", safePath, fs.ErrNotExist)
	case errors.Is(err, fs.ErrPermission):
		return fmt.Errorf("cannot open %q: %w", safePath, fs.ErrPermission)
	default:
		return fmt.Errorf("cannot open %q: %s", safePath, sanitize.Diagnostic(err.Error()))
	}
}
