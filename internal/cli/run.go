package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"

	"github.com/badiwidya/mdr/internal/opener"
	"github.com/badiwidya/mdr/internal/sanitize"
	"github.com/badiwidya/mdr/internal/session"
	"github.com/badiwidya/mdr/internal/source"
	"github.com/badiwidya/mdr/internal/tui"
	"github.com/badiwidya/mdr/internal/watch"
)

type Runner func(s *session.Session, input io.Reader, output io.Writer, opts ...tui.Option) error

type Deps struct {
	Stdin        io.Reader
	Stdout       io.Writer
	Stderr       io.Writer
	IsTerminal   func(fd uintptr) bool
	OpenTTY      func() (io.ReadCloser, error)
	Getwd        func() (string, error)
	RunSession   Runner
	OpenExternal func(target string) error
}

func DefaultDeps() Deps {
	return Deps{
		Stdin:        os.Stdin,
		Stdout:       os.Stdout,
		Stderr:       os.Stderr,
		IsTerminal:   term.IsTerminal,
		OpenTTY:      func() (io.ReadCloser, error) { return os.Open("/dev/tty") },
		Getwd:        os.Getwd,
		RunSession:   tui.Run,
		OpenExternal: opener.Open,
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

	stdinIsTTY := isTerminalStream(deps.Stdin, deps.IsTerminal)
	inputReader := deps.Stdin
	if !stdinIsTTY {
		tty, err := openControllingTTY(deps.OpenTTY, deps.IsTerminal)
		if err != nil {
			writeError(deps.Stderr, err)
			return 1
		}
		defer func() { _ = tty.Close() }()
		inputReader = tty
	}

	doc, err := loadInput(posArgs, stdinIsTTY, deps.Stdin, deps.Getwd)
	if err != nil {
		writeError(deps.Stderr, err)
		return 1
	}

	var runOpts []tui.Option
	if doc.watchPath != "" {
		watchCtx, cancelWatch := context.WithCancel(context.Background())
		defer cancelWatch()
		if reloads, err := watch.File(watchCtx, doc.watchPath); err == nil {
			runOpts = append(runOpts, tui.WithReloads(reloads))
		}
	}

	sess := session.New(doc.content, 0, 0)
	sess.SetDocumentName(doc.name)
	sess.SetBaseDir(doc.baseDir)
	if deps.OpenExternal != nil {
		sess.SetExternalOpener(deps.OpenExternal)
	}
	if err := deps.RunSession(sess, inputReader, deps.Stdout, runOpts...); err != nil {
		if errors.Is(err, tea.ErrInterrupted) {
			return 1
		}
		writeError(deps.Stderr, err)
		return 1
	}
	return 0
}

type loadedInput struct {
	name      string
	baseDir   string
	watchPath string
	content   []byte
}

func openControllingTTY(openTTY func() (io.ReadCloser, error), isTerminal func(fd uintptr) bool) (io.ReadCloser, error) {
	if openTTY == nil {
		return nil, errors.New("interactive terminal required: standard input must be a terminal")
	}
	tty, err := openTTY()
	if err != nil {
		return nil, errors.New("interactive terminal required: standard input is not a terminal and controlling terminal is unavailable")
	}
	if !isTerminalStream(tty, isTerminal) {
		_ = tty.Close()
		return nil, errors.New("interactive terminal required: controlling terminal is not a terminal")
	}
	return tty, nil
}

func loadInput(posArgs []string, stdinIsTTY bool, stdin io.Reader, getwd func() (string, error)) (loadedInput, error) {
	if len(posArgs) == 1 {
		return loadTargetInput(posArgs[0])
	}

	wd, err := currentWorkingDir(getwd)
	if err != nil {
		return loadedInput{}, err
	}

	if !stdinIsTTY {
		content, err := source.LoadStdin(stdin)
		if err != nil {
			return loadedInput{}, err
		}
		return loadedInput{
			name:    "stdin",
			baseDir: wd,
			content: content,
		}, nil
	}

	return loadTargetInput(wd)
}

func loadTargetInput(target string) (loadedInput, error) {
	targetPath, content, err := source.LoadTarget(target)
	if err != nil {
		return loadedInput{}, err
	}
	clean := filepath.Clean(targetPath)
	return loadedInput{
		name:      filepath.Base(clean),
		baseDir:   filepath.Dir(clean),
		watchPath: clean,
		content:   content,
	}, nil
}

func currentWorkingDir(getwd func() (string, error)) (string, error) {
	if getwd == nil {
		getwd = os.Getwd
	}
	wd, err := getwd()
	if err != nil {
		return "", fmt.Errorf("determine working directory: %w", err)
	}
	return wd, nil
}

func writeUsage(w io.Writer) {
	_, _ = fmt.Fprint(w, `usage: mdr [options] [file.md | dir]

Open a Markdown file, a directory's README.md, piped standard input, or README.md in the working directory.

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
