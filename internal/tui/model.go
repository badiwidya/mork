package tui

import (
	"image"
	"io"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/badiwidya/mork/internal/config"
	"github.com/badiwidya/mork/internal/session"
	"github.com/badiwidya/mork/internal/watch"
)

const sixelSettleDelay = 80 * time.Millisecond

type sixelSettleMsg struct {
	gen uint64
}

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
	imageProtocol   tea.ImageProtocol
	sixelSettleGen  uint64
	sixelAdvertised bool
	sixelDeferred   bool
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
	case sixelSettleMsg:
		if msg.gen == m.sixelSettleGen {
			m.sixelDeferred = false
		}
		return m, nil
	case reloadMsg:
		if m.watcher == nil || msg.gen != m.watcher.gen || m.watcher.path == "" || m.session.FilePath() != m.watcher.path {
			return m, nil
		}
		if msg.Err != nil {
			m.session.ReloadFailed(msg.Err)
		} else {
			m.session.Reload(msg.Content)
			m = m.cancelSixelDeferral()
		}
		return m, waitReloadCmd(m.watcher.gen, m.watcher.reloads)
	case uv.PrimaryDeviceAttributesEvent:
		// Bubble Tea reports the forced protocol even if the terminal did not advertise it.
		m.sixelAdvertised = slices.Contains(msg, 4)
		return m, nil
	case tea.ImageSupportMsg:
		return m.setImageSupport(msg), nil
	case tea.WindowSizeMsg:
		before := m.sixelVisibleImages()
		m.session.Resize(msg.Width, msg.Height)
		return m.deferSixelIfMoved(before)
	case tea.KeyPressMsg:
		key := msg.String()
		if key == "ctrl+c" {
			m.stopWatcher()
			return m, tea.Quit
		}
		before := m.sixelVisibleImages()
		if m.session.HandleKey(key) {
			m.stopWatcher()
			return m, tea.Quit
		}
		watchCmd := m.syncWatcher()
		m, settleCmd := m.deferSixelIfMoved(before)
		return m, tea.Batch(watchCmd, settleCmd)
	case tea.MouseWheelMsg:
		before := m.sixelVisibleImages()
		switch msg.Button {
		case tea.MouseWheelUp:
			m.session.HandleWheel(msg.X, msg.Y, -1)
		case tea.MouseWheelDown:
			m.session.HandleWheel(msg.X, msg.Y, 1)
		default:
			return m, nil
		}
		return m.deferSixelIfMoved(before)
	case tea.MouseClickMsg:
		if msg.Button != tea.MouseLeft {
			return m, nil
		}
		m.session.HandleClick(msg.X, msg.Y)
		return m.cancelSixelDeferral(), m.syncWatcher()
	default:
		return m, nil
	}
}

func (m Model) cancelSixelDeferral() Model {
	m.sixelDeferred = false
	m.sixelSettleGen++
	return m
}

func (m Model) sixelVisibleImages() []session.InlineImage {
	if m.imageProtocol != tea.ImageProtocolSixel {
		return nil
	}
	return m.session.VisibleImages()
}

func (m Model) deferSixelIfMoved(before []session.InlineImage) (Model, tea.Cmd) {
	if m.imageProtocol != tea.ImageProtocolSixel {
		return m, nil
	}
	after := m.session.VisibleImages()
	if len(after) == 0 {
		return m.cancelSixelDeferral(), nil
	}
	if !inlineImagesMoved(before, after) {
		return m, nil
	}
	m.sixelDeferred = true
	m.sixelSettleGen++
	return m, sixelSettleCmd(m.sixelSettleGen)
}

func sixelSettleCmd(gen uint64) tea.Cmd {
	return tea.Tick(sixelSettleDelay, func(time.Time) tea.Msg {
		return sixelSettleMsg{gen: gen}
	})
}

func inlineImagesMoved(before, after []session.InlineImage) bool {
	if len(before) != len(after) {
		return true
	}
	for i, a := range before {
		b := after[i]
		if a.Key != b.Key || a.X != b.X || a.Y != b.Y ||
			a.Width != b.Width || a.Height != b.Height || a.Clip != b.Clip {
			return true
		}
	}
	return false
}

func (m Model) setImageSupport(msg tea.ImageSupportMsg) Model {
	supported := m.imageProtocolSupported(msg.Protocol)
	m.imageProtocol = msg.Protocol
	if !supported {
		m.imageProtocol = tea.ImageProtocolAuto
	}
	m.session.SetTerminalImageSupport(supported, msg.CellWidth, msg.CellHeight)
	if m.imageProtocol != tea.ImageProtocolSixel {
		return m.cancelSixelDeferral()
	}
	return m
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
		clip := img.Clip
		if m.sixelDeferred {
			// An empty clip skips Sixel encoding but lets Bubble Tea reuse
			// the fitted canvas and encoded sequences when movement stops.
			clip = image.Rectangle{}
		}
		view.Images = append(view.Images, tea.Image{
			Image: img.Image, Key: img.Key,
			X: img.X, Y: img.Y,
			Width: img.Width, Height: img.Height,
			Fit: tea.FitContain, Clip: &clip,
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
