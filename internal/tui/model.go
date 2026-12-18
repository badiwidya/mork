package tui

import (
	"io"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/badiwidya/mdr/internal/session"
	"github.com/badiwidya/mdr/internal/watch"
)

type reloadMsg struct {
	watch.Result
}

type Option func(*Model)

func WithReloads(ch <-chan watch.Result) Option {
	return func(m *Model) {
		m.reloads = ch
	}
}

type Model struct {
	session *session.Session
	reloads <-chan watch.Result
}

func NewModel(s *session.Session, opts ...Option) Model {
	m := Model{session: s}
	for _, opt := range opts {
		opt(&m)
	}
	return m
}

func (m Model) Init() tea.Cmd {
	return waitReloadCmd(m.reloads)
}

func waitReloadCmd(ch <-chan watch.Result) tea.Cmd {
	if ch == nil {
		return nil
	}
	return func() tea.Msg {
		result, ok := <-ch
		if !ok {
			return nil
		}
		return reloadMsg{Result: result}
	}
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case reloadMsg:
		if msg.Err != nil {
			m.session.ReloadFailed(msg.Err)
		} else {
			m.session.Reload(msg.Content)
		}
		return m, waitReloadCmd(m.reloads)
	case tea.WindowSizeMsg:
		m.session.Resize(msg.Width, msg.Height)
		return m, nil
	case tea.KeyPressMsg:
		key := msg.String()
		if key == "ctrl+c" {
			return m, tea.Quit
		}
		if m.session.HandleKey(key) {
			return m, tea.Quit
		}
		return m, nil
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			m.session.HandleClick(msg.X, msg.Y)
		}
		return m, nil
	default:
		return m, nil
	}
}

func (m Model) View() tea.View {
	vh := m.session.ViewportHeight()
	status := m.session.StatusLine()
	if vh == 0 && status == "" {
		v := tea.NewView("")
		v.AltScreen = true
		v.MouseMode = tea.MouseModeCellMotion
		return v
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

	v := tea.NewView(strings.Join(rows, "\n"))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

func Run(s *session.Session, input io.Reader, output io.Writer, opts ...Option) error {
	_, err := tea.NewProgram(NewModel(s, opts...), tea.WithInput(input), tea.WithOutput(output)).Run()
	return err
}
