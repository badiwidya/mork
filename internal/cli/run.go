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

	"github.com/badiwidya/mork/internal/config"
	"github.com/badiwidya/mork/internal/opener"
	"github.com/badiwidya/mork/internal/sanitize"
	"github.com/badiwidya/mork/internal/session"
	"github.com/badiwidya/mork/internal/source"
	"github.com/badiwidya/mork/internal/tui"
	"github.com/badiwidya/mork/internal/watch"
)

type Runner func(s *session.Session, input io.Reader, output io.Writer, opts ...tui.Option) error

type Deps struct {
	Stdin        io.Reader
	Stdout       io.Writer
	Stderr       io.Writer
	IsTerminal   func(fd uintptr) bool
	OpenTTY      func() (io.ReadCloser, error)
	Getwd        func() (string, error)
	Getenv       func(key string) string
	UserHomeDir  func() (string, error)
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
		Getenv:       os.Getenv,
		UserHomeDir:  os.UserHomeDir,
		RunSession:   tui.Run,
		OpenExternal: opener.Open,
	}
}

type flagValues struct {
	showVersion *bool
	theme       *string
	noHotReload *bool
	images      *string
	width       *int
}

func registerFlags(fs *flag.FlagSet) flagValues {
	return flagValues{
		showVersion: fs.Bool("version", false, "show version"),
		theme:       fs.String("theme", "", "color theme (terminal, light, dark)"),
		noHotReload: fs.Bool("no-hot-reload", false, "disable automatic file reload"),
		images:      fs.String("images", "", "image mode (auto, never, sixel)"),
		width:       fs.Int("width", config.DefaultMaxWidth, "maximum reading width in columns (0 for full width)"),
	}
}

func (v flagValues) overrides(fs *flag.FlagSet) config.Overrides {
	ov := config.Overrides{}
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "theme":
			ov.Theme = v.theme
		case "no-hot-reload":
			ov.NoHotReload = *v.noHotReload
		case "images":
			ov.Images = v.images
		case "width":
			ov.MaxWidth = v.width
		default:
		}
	})
	return ov
}

func resolveConfig(deps Deps, ov config.Overrides) (config.Config, error) {
	base, err := config.Load(deps.Getenv, deps.UserHomeDir)
	if err != nil {
		return config.Config{}, err
	}
	return config.ApplyOverrides(base, ov)
}

var errExtraPath = errors.New("usage: mork [file.md | dir] (at most one path)")

func parseArgs(fs *flag.FlagSet, args []string) ([]string, error) {
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	rest := fs.Args()
	if len(rest) <= 1 {
		return rest, nil
	}

	// Parse consumes the terminator. No option accepts "--" as a valid value.
	consumed := len(args) - len(rest)
	if consumed > 0 && args[consumed-1] == "--" {
		return nil, errExtraPath
	}

	// Parse stops at the path. Reuse the flag set so later options win.
	if err := fs.Parse(rest[1:]); err != nil {
		return nil, err
	}
	if len(fs.Args()) != 0 {
		return nil, errExtraPath
	}
	return rest[:1], nil
}

func Run(args []string, deps Deps) int {
	fs := flag.NewFlagSet("mork", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	flags := registerFlags(fs)

	posArgs, err := parseArgs(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			writeUsage(deps.Stdout)
			return 0
		}
		writeError(deps.Stderr, err)
		return 1
	}
	if *flags.showVersion {
		writeVersion(deps.Stdout)
		return 0
	}

	cfg, err := resolveConfig(deps, flags.overrides(fs))
	if err != nil {
		writeError(deps.Stderr, err)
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

	runOpts, cancelWatch := watcherOptions(cfg.HotReload)
	defer cancelWatch()

	sess := session.New(doc.content, 0, 0)
	sess.SetTheme(cfg.Theme)
	sess.SetMaxWidth(cfg.MaxWidth)
	sess.SetImageMode(cfg.Images)
	sess.SetDocumentName(doc.name)
	sess.SetBaseDir(doc.baseDir)
	if doc.watchPath != "" {
		sess.SetFilePath(doc.watchPath)
	} else {
		sess.SetSnapshot()
	}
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

func watcherOptions(enabled bool) ([]tui.Option, context.CancelFunc) {
	if !enabled {
		return nil, func() {}
	}
	watchCtx, cancelWatch := context.WithCancel(context.Background())
	opts := []tui.Option{tui.WithWatcher(func(path string) (<-chan watch.Result, func(), error) {
		fileCtx, cancelFile := context.WithCancel(watchCtx)
		reloads, err := watch.File(fileCtx, path)
		if err != nil {
			cancelFile()
			return nil, nil, err
		}
		return reloads, cancelFile, nil
	})}
	return opts, cancelWatch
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
	_, _ = fmt.Fprint(w, `usage: mork [options] [file.md | dir] [options]

Read Markdown in the terminal.

Examples:
  mork docs/
  mork --theme dark guide.md --width=80
  mork -- -draft.md
  git show HEAD:README.md | mork

Options:
  -h, --help         Show this help message and exit
  --version          Print version information and exit
  --theme string     color theme (terminal, light, dark)
  --no-hot-reload    disable automatic file reload
  --images string    image mode (auto, never, sixel)
  --width int        maximum reading width in columns (0 for full width) (default 100)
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
	_, _ = fmt.Fprintf(w, "mork: %s\n", sanitize.Diagnostic(err.Error()))
}
