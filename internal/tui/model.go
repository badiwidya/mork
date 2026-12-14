package tui

import (
	"io"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/badiwidya/mdr/internal/session"
)

type Model struct {
	session *session.Session
}

func NewModel(s *session.Session) Model {
	return Model{session: s}
}

func (m Model) Init() tea.Cmd {
	return nil
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.session.Resize(msg.Width, msg.Height)
		return m, nil
	case tea.KeyPressMsg:
		if msg.String() == "q" || msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		return m, nil
	default:
		return m, nil
	}
}

func (m Model) View() tea.View {
	v := tea.NewView(strings.Join(m.session.VisibleLines(), "\n"))
	v.AltScreen = true
	return v
}

func Run(s *session.Session, input io.Reader, output io.Writer) error {
	_, err := tea.NewProgram(NewModel(s), tea.WithInput(input), tea.WithOutput(output)).Run()
	return err
}
