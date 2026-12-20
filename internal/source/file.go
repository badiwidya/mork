package source

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/badiwidya/mork/internal/sanitize"
)

const MaxInputBytes int64 = 20 << 20

var ErrUnsupportedFormat = errors.New("unsupported file format")

var ErrInputTooLarge = errors.New("input exceeds 20 MiB limit")

var ErrIsDirectory = errors.New("path is a directory")

func LoadTarget(path string) (string, []byte, error) {
	cleanPath, safePath, info, err := statTarget(path)
	if err != nil {
		return "", nil, err
	}
	if info.IsDir() {
		readmePath := filepath.Join(cleanPath, "README.md")
		data, err := LoadFile(readmePath)
		if err != nil {
			return "", nil, err
		}
		return readmePath, data, nil
	}

	data, err := loadCheckedFile(cleanPath, safePath, info)
	if err != nil {
		return "", nil, err
	}
	return cleanPath, data, nil
}

func LoadFile(path string) ([]byte, error) {
	cleanPath, safePath, info, err := statTarget(path)
	if err != nil {
		return nil, err
	}
	if err := directoryError(safePath, info); err != nil {
		return nil, err
	}

	return loadCheckedFile(cleanPath, safePath, info)
}

func statTarget(path string) (cleanPath, safePath string, info os.FileInfo, err error) {
	if path == "" {
		return "", "", nil, errors.New("cannot open file: empty path")
	}

	cleanPath = filepath.Clean(path)
	safePath = sanitize.Diagnostic(path)

	info, err = os.Stat(cleanPath)
	if err != nil {
		return "", "", nil, wrapOpenError(safePath, err)
	}
	return cleanPath, safePath, info, nil
}

func loadCheckedFile(cleanPath, safePath string, info os.FileInfo) ([]byte, error) {
	if ext := filepath.Ext(cleanPath); !strings.EqualFold(ext, ".md") && !strings.EqualFold(ext, ".markdown") {
		return nil, fmt.Errorf("%w for %q: only .md and .markdown files are supported", ErrUnsupportedFormat, safePath)
	}

	if err := tooLargeError(safePath, info); err != nil {
		return nil, err
	}

	file, err := os.Open(filepath.Clean(cleanPath))
	if err != nil {
		return nil, wrapOpenError(safePath, err)
	}
	defer func() { _ = file.Close() }()

	fdInfo, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("cannot read %q: %s", safePath, sanitize.Diagnostic(err.Error()))
	}
	if err := directoryError(safePath, fdInfo); err != nil {
		return nil, err
	}
	if err := tooLargeError(safePath, fdInfo); err != nil {
		return nil, err
	}

	return readChecked(file, MaxInputBytes, fmt.Sprintf("%q", safePath))
}

func LoadStdin(r io.Reader) ([]byte, error) {
	if r == nil {
		return nil, errors.New("cannot read stdin: missing input stream")
	}
	return readChecked(r, MaxInputBytes, "stdin")
}

func readChecked(r io.Reader, limit int64, label string) ([]byte, error) {
	data, err := ReadBounded(r, limit)
	if err != nil {
		if errors.Is(err, ErrInputTooLarge) {
			return nil, fmt.Errorf("cannot read %s: %w", label, ErrInputTooLarge)
		}
		return nil, fmt.Errorf("cannot read %s: %s", label, sanitize.Diagnostic(err.Error()))
	}
	return data, nil
}

// ReadBounded reads r up to limit bytes, failing as soon as limit+1 bytes
// have been seen without waiting for EOF.
func ReadBounded(r io.Reader, limit int64) ([]byte, error) {
	if limit < 0 {
		return nil, ErrInputTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, ErrInputTooLarge
	}
	return data, nil
}

func directoryError(safePath string, info os.FileInfo) error {
	if info.IsDir() {
		return fmt.Errorf("cannot open %q: %w (expected a .md or .markdown file)", safePath, ErrIsDirectory)
	}
	return nil
}

func tooLargeError(safePath string, info os.FileInfo) error {
	if info.Mode().IsRegular() && info.Size() > MaxInputBytes {
		return fmt.Errorf("cannot read %q: %w", safePath, ErrInputTooLarge)
	}
	return nil
}

func wrapOpenError(safePath string, err error) error {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("cannot open %q: %w", safePath, fs.ErrNotExist)
	case errors.Is(err, fs.ErrPermission):
		return fmt.Errorf("cannot open %q: %w", safePath, fs.ErrPermission)
	default:
		return fmt.Errorf("cannot open %q: %s", safePath, sanitize.Diagnostic(err.Error()))
	}
}
