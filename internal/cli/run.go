package cli

import (
	"errors"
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
	RunSession Runner
}

func DefaultDeps() Deps {
	return Deps{
		Stdin:      os.Stdin,
		Stdout:     os.Stdout,
		Stderr:     os.Stderr,
		IsTerminal: term.IsTerminal,
		RunSession: tui.Run,
	}
}

func Run(args []string, deps Deps) int {
	if len(args) != 1 {
		writeError(deps.Stderr, usageError(len(args)))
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

	content, err := source.LoadFile(args[0])
	if err != nil {
		writeError(deps.Stderr, err)
		return 1
	}

	sess := session.New(content, 0, 0)
	sess.SetDocumentName(filepath.Base(filepath.Clean(args[0])))
	if err := deps.RunSession(sess, deps.Stdin, deps.Stdout); err != nil {
		if errors.Is(err, tea.ErrInterrupted) {
			return 1
		}
		writeError(deps.Stderr, err)
		return 1
	}
	return 0
}

func usageError(argCount int) error {
	if argCount == 0 {
		return errors.New("usage: mdr <file.md>")
	}
	return errors.New("usage: mdr <file.md> (exactly one file)")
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
