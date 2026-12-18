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
	linkSameDocAnchor
	linkExternalURL
	linkExternalPDF
	linkExternalImage
)

type resolvedLink struct {
	kind     linkKind
	target   string
	fragment string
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
	if strings.Contains(trimmed, "?") || u.Host != "" || u.Opaque != "" {
		return resolvedLink{}, unsupportedDestinationError(trimmed)
	}
	if u.Path == "" {
		if u.Fragment == "" || !strings.HasPrefix(trimmed, "#") {
			return resolvedLink{}, unsupportedDestinationError(trimmed)
		}
		return resolvedLink{kind: linkSameDocAnchor, fragment: u.Fragment}, nil
	}
	target := resolveLocalPath(baseDir, u.Path)
	kind := linkLocalMarkdown
	switch {
	case strings.EqualFold(filepath.Ext(target), ".pdf"):
		kind = linkExternalPDF
	case isImageExt(target):
		kind = linkExternalImage
	}
	hasFragment := u.Fragment != "" || strings.HasSuffix(trimmed, "#")
	if hasFragment {
		if u.Fragment == "" || kind != linkLocalMarkdown {
			return resolvedLink{}, unsupportedDestinationError(trimmed)
		}
		return resolvedLink{kind: linkLocalMarkdown, target: target, fragment: u.Fragment}, nil
	}
	if kind != linkLocalMarkdown {
		safeTarget, err := validateLocalExternalFile(target)
		if err != nil {
			return resolvedLink{}, err
		}
		return resolvedLink{kind: kind, target: safeTarget}, nil
	}
	return resolvedLink{kind: linkLocalMarkdown, target: target}, nil
}

func isImageExt(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".bmp", ".ico", ".tif", ".tiff", ".avif":
		return true
	default:
		return false
	}
}

func resolveLocalPath(baseDir, path string) string {
	if filepath.IsAbs(path) || baseDir == "" {
		return filepath.Clean(path)
	}
	return filepath.Join(baseDir, path)
}

func validateLocalExternalFile(path string) (string, error) {
	cleanPath := filepath.Clean(path)
	safePath := sanitize.Diagnostic(cleanPath)
	absPath, err := filepath.Abs(cleanPath)
	if err != nil {
		return "", wrapLocalExternalError(safePath, err)
	}
	// Document links may reference any local file, so the allowed root is
	// the filesystem root; Abs above has already removed dot segments.
	root, err := os.OpenRoot(string(filepath.Separator))
	if err != nil {
		return "", wrapLocalExternalError(safePath, err)
	}
	defer func() { _ = root.Close() }()
	info, err := root.Stat(strings.TrimPrefix(absPath, string(filepath.Separator)))
	if err != nil {
		return "", wrapLocalExternalError(safePath, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("cannot open %q: %w", safePath, source.ErrIsDirectory)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("cannot open %q: not a regular file", safePath)
	}
	// A leading dash would be parsed as a flag by xdg-open.
	if !filepath.IsAbs(cleanPath) && strings.HasPrefix(cleanPath, "-") {
		return "./" + cleanPath, nil
	}
	return cleanPath, nil
}

func wrapLocalExternalError(safePath string, err error) error {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("cannot open %q: %w", safePath, fs.ErrNotExist)
	case errors.Is(err, fs.ErrPermission):
		return fmt.Errorf("cannot open %q: %w", safePath, fs.ErrPermission)
	default:
		return fmt.Errorf("cannot open %q: %s", safePath, sanitize.Diagnostic(err.Error()))
	}
}

// isLocalImageUnavailable reports whether imgSrc refers to a local path within
// baseDir and its descendants that is missing or not a regular file.
// Remote URLs, non-local paths (absolute or parent traversal), and symlinks
// escaping baseDir return false so they remain normal placeholders without
// probing outside baseDir.
func isLocalImageUnavailable(baseDir, imgSrc string) bool {
	trimmed := strings.TrimSpace(imgSrc)
	if trimmed == "" || baseDir == "" {
		return false
	}
	if sanitize.Diagnostic(trimmed) != trimmed || strings.ContainsRune(trimmed, '\x00') {
		return false
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Opaque != "" || strings.ContainsAny(trimmed, "#?") {
		return false
	}
	rel := filepath.Clean(u.Path)
	if !filepath.IsLocal(rel) {
		return false
	}
	root, err := os.OpenRoot(baseDir)
	if err != nil {
		return false
	}
	defer func() { _ = root.Close() }()
	info, err := root.Stat(rel)
	if err != nil {
		return errors.Is(err, fs.ErrNotExist)
	}
	return !info.Mode().IsRegular()
}
