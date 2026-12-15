package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"

	"github.com/badiwidya/mdr/internal/sanitize"
	"github.com/badiwidya/mdr/internal/session"
	"github.com/badiwidya/mdr/internal/source"
	"github.com/badiwidya/mdr/internal/tui"
)

type Runner func(s *session.Session, input io.Reader, output io.Writer) error

type Deps struct {
	Stdin      io.Reader
	Stdout     io.Writer
	Stderr     io.Writer
	IsTerminal func(fd uintptr) bool
	Getwd      func() (string, error)
	RunSession Runner
}

func DefaultDeps() Deps {
	return Deps{
		Stdin:      os.Stdin,
		Stdout:     os.Stdout,
		Stderr:     os.Stderr,
		IsTerminal: term.IsTerminal,
		Getwd:      os.Getwd,
		RunSession: tui.Run,
	}
}

func Run(args []string, deps Deps) int {
	fs := flag.NewFlagSet("mdr", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	showVersion := fs.Bool("version", false, "show version")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			writeUsage(deps.Stdout)
			return 0
		}
		writeError(deps.Stderr, err)
		return 1
	}
	if *showVersion {
		writeVersion(deps.Stdout)
		return 0
	}

	posArgs := fs.Args()
	if len(posArgs) > 1 {
		writeError(deps.Stderr, errors.New("usage: mdr [file.md | dir] (at most one path)"))
		return 1
	}

	if !isTerminalStream(deps.Stdout, deps.IsTerminal) {
		writeError(deps.Stderr, errors.New("interactive terminal required: standard output must be a terminal"))
		return 1
	}
	if !isTerminalStream(deps.Stdin, deps.IsTerminal) {
		writeError(deps.Stderr, errors.New("interactive terminal required: standard input must be a terminal"))
		return 1
	}

	targetPath, content, err := loadTarget(posArgs, deps.Getwd)
	if err != nil {
		writeError(deps.Stderr, err)
		return 1
	}

	sess := session.New(content, 0, 0)
	sess.SetDocumentName(filepath.Base(filepath.Clean(targetPath)))
	if err := deps.RunSession(sess, deps.Stdin, deps.Stdout); err != nil {
		if errors.Is(err, tea.ErrInterrupted) {
			return 1
		}
		writeError(deps.Stderr, err)
		return 1
	}
	return 0
}

func loadTarget(posArgs []string, getwd func() (string, error)) (string, []byte, error) {
	if len(posArgs) == 1 {
		return source.LoadTarget(posArgs[0])
	}
	if getwd == nil {
		getwd = os.Getwd
	}
	wd, err := getwd()
	if err != nil {
		return "", nil, fmt.Errorf("determine working directory: %w", err)
	}
	return source.LoadTarget(wd)
}

func writeUsage(w io.Writer) {
	_, _ = fmt.Fprint(w, `usage: mdr [options] [file.md | dir]

Open a Markdown file, a directory's README.md, or README.md in the working directory.

Options:
  -h, --help     Show this help message and exit
  --version      Print version information and exit
`)
}

func isTerminalStream(stream any, isTerminal func(fd uintptr) bool) bool {
	if isTerminal == nil {
		return false
	}
	f, ok := stream.(interface{ Fd() uintptr })
	if !ok {
		return false
	}
	return isTerminal(f.Fd())
}

func writeError(w io.Writer, err error) {
	_, _ = fmt.Fprintf(w, "mdr: %s\n", sanitize.Diagnostic(err.Error()))
}
