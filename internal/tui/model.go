package tui

import (
	"io"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/badiwidya/mdr/internal/config"
	"github.com/badiwidya/mdr/internal/session"
	"github.com/badiwidya/mdr/internal/watch"
)

type reloadMsg struct {
	gen uint64
	watch.Result
}

type Option func(*Model)

type WatcherFunc func(path string) (reloads <-chan watch.Result, stop func(), err error)

func WithWatcher(fn WatcherFunc) Option {
	return func(m *Model) {
		if fn != nil {
			m.watcher = &watchState{start: fn}
		}
	}
}

type watchState struct {
	start   WatcherFunc
	path    string
	gen     uint64
	reloads <-chan watch.Result
	stop    func()
}

type Model struct {
	session         *session.Session
	watcher         *watchState
	sixelAdvertised bool
}

func NewModel(s *session.Session, opts ...Option) Model {
	m := Model{session: s}
	for _, opt := range opts {
		opt(&m)
	}
	return m
}

func (m Model) Init() tea.Cmd {
	watchCmd := m.syncWatcher()
	if m.session.ImageMode() == config.ImageModeNever {
		return watchCmd
	}
	return tea.Batch(watchCmd, tea.RequestImageSupport)
}

func (m Model) syncWatcher() tea.Cmd {
	if m.watcher == nil || m.watcher.start == nil {
		return nil
	}
	target := m.session.FilePath()
	if target == m.watcher.path {
		return nil
	}
	m.stopWatcher()
	if target == "" {
		return nil
	}
	ch, stop, err := m.watcher.start(target)
	if err != nil || ch == nil {
		// Hot reload is best-effort; keep reading without a watcher if it cannot start.
		if stop != nil {
			stop()
		}
		m.watcher.path = target
		return nil
	}
	m.watcher.path = target
	m.watcher.reloads = ch
	m.watcher.stop = stop
	return waitReloadCmd(m.watcher.gen, ch)
}

func (m Model) stopWatcher() {
	if m.watcher == nil {
		return
	}
	if m.watcher.stop != nil {
		m.watcher.stop()
	}
	m.watcher.stop = nil
	m.watcher.reloads = nil
	m.watcher.path = ""
	m.watcher.gen++
}

func waitReloadCmd(gen uint64, ch <-chan watch.Result) tea.Cmd {
	if ch == nil {
		return nil
	}
	return func() tea.Msg {
		result, ok := <-ch
		if !ok {
			return nil
		}
		return reloadMsg{gen: gen, Result: result}
	}
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case reloadMsg:
		if m.watcher == nil || msg.gen != m.watcher.gen || m.watcher.path == "" || m.session.FilePath() != m.watcher.path {
			return m, nil
		}
		if msg.Err != nil {
			m.session.ReloadFailed(msg.Err)
		} else {
			m.session.Reload(msg.Content)
		}
		return m, waitReloadCmd(m.watcher.gen, m.watcher.reloads)
	case uv.PrimaryDeviceAttributesEvent:
		// Bubble Tea reports the forced protocol even if the terminal did not advertise it.
		m.sixelAdvertised = slices.Contains(msg, 4)
		return m, nil
	case tea.ImageSupportMsg:
		m.session.SetTerminalImageSupport(m.imageProtocolSupported(msg.Protocol), msg.CellWidth, msg.CellHeight)
		return m, nil
	case tea.WindowSizeMsg:
		m.session.Resize(msg.Width, msg.Height)
		return m, nil
	case tea.KeyPressMsg:
		key := msg.String()
		if key == "ctrl+c" {
			m.stopWatcher()
			return m, tea.Quit
		}
		if m.session.HandleKey(key) {
			m.stopWatcher()
			return m, tea.Quit
		}
		return m, m.syncWatcher()
	case tea.MouseClickMsg:
		if msg.Button != tea.MouseLeft {
			return m, nil
		}
		m.session.HandleClick(msg.X, msg.Y)
		return m, m.syncWatcher()
	default:
		return m, nil
	}
}

func (m Model) imageProtocolSupported(protocol tea.ImageProtocol) bool {
	switch m.session.ImageMode() {
	case config.ImageModeAuto:
		return protocol == tea.ImageProtocolKitty || protocol == tea.ImageProtocolSixel || protocol == tea.ImageProtocolITerm2
	case config.ImageModeSixel:
		return protocol == tea.ImageProtocolSixel && m.sixelAdvertised
	default:
		return false
	}
}

func (m Model) View() tea.View {
	view := tea.NewView("")
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion

	vh := m.session.ViewportHeight()
	status := m.session.StatusLine()
	if vh == 0 && status == "" {
		return view
	}

	rows := make([]string, 0, vh+1)
	rows = append(rows, m.session.VisibleLines()...)
	emptyRow := m.session.EmptyRow()
	for len(rows) < vh {
		rows = append(rows, emptyRow)
	}
	if status != "" {
		open, reset := m.session.StatusBarStyle()
		rows = append(rows, open+status+reset)
	}

	view.Content = strings.Join(rows, "\n")
	for _, img := range m.session.VisibleImages() {
		view.Images = append(view.Images, tea.Image{
			Image: img.Image, Key: img.Key,
			X: img.X, Y: img.Y,
			Width: img.Width, Height: img.Height,
			Fit: tea.FitContain, Clip: &img.Clip,
		})
	}
	return view
}

func Run(s *session.Session, input io.Reader, output io.Writer, opts ...Option) error {
	programOpts := []tea.ProgramOption{tea.WithInput(input), tea.WithOutput(output)}
	if s.ImageMode() == config.ImageModeSixel {
		programOpts = append(programOpts, tea.WithImageProtocol(tea.ImageProtocolSixel))
	}
	_, err := tea.NewProgram(NewModel(s, opts...), programOpts...).Run()
	return err
}
