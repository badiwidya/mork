package tui_test

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/badiwidya/mork/internal/config"
	"github.com/badiwidya/mork/internal/session"
	"github.com/badiwidya/mork/internal/tui"
)

func updateModel(t *testing.T, m tui.Model, msg tea.Msg) (tui.Model, tea.Cmd) {
	t.Helper()

	updated, cmd := m.Update(msg)
	model, ok := updated.(tui.Model)
	if !ok {
		t.Fatalf("Update(%T) returned %T, want tui.Model", msg, updated)
	}
	return model, cmd
}

func updateNoCmd(t *testing.T, m tui.Model, msg tea.Msg) tui.Model {
	t.Helper()

	model, cmd := updateModel(t, m, msg)
	if cmd != nil {
		t.Fatalf("Update(%v) cmd = %v, want nil", msg, cmd)
	}
	return model
}

func keyMsg(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

func wantQuitCmd(t *testing.T, cmd tea.Cmd) {
	t.Helper()

	if cmd == nil {
		t.Fatal("cmd = nil, want quit command")
	}
	msg := cmd()
	if _, ok := msg.(tea.QuitMsg); !ok {
		t.Fatalf("quit cmd() = %T, want tea.QuitMsg", msg)
	}
}

func TestModelQuitKeys(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		msg     tea.KeyPressMsg
		wantCmd bool
	}{
		{name: "q quits", msg: keyMsg('q'), wantCmd: true},
		{name: "ctrl+c quits", msg: tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}, wantCmd: true},
		{name: "a ignored", msg: keyMsg('a'), wantCmd: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := session.New([]byte("hello\n"), 40, 10)
			m := tui.NewModel(s)
			if tt.wantCmd {
				_, cmd := updateModel(t, m, tt.msg)
				wantQuitCmd(t, cmd)
				return
			}
			updateNoCmd(t, m, tt.msg)
		})
	}
}

func TestModelViewUsesAltScreen(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("# Heading\nBody"), 0, 0)
	m := tui.NewModel(s)
	if cmd := m.Init(); cmd != nil {
		t.Fatalf("Init() = %v, want nil", cmd)
	}

	updatedModel := updateNoCmd(t, m, tea.WindowSizeMsg{Width: 40, Height: 4})

	view := updatedModel.View()
	if !view.AltScreen {
		t.Errorf("View().AltScreen = false, want true")
	}
	lines := strings.Split(view.Content, "\n")
	if len(lines) != 4 {
		t.Fatalf("View().Content lines = %d, want 4: %q", len(lines), view.Content)
	}
	if !strings.Contains(lines[0], "Heading") || strings.Contains(lines[0], "# Heading") {
		t.Errorf("lines[0] = %q, want styled Heading without raw delimiter", lines[0])
	}
	if lines[1] != "" {
		t.Errorf("lines[1] = %q, want blank separator between heading and body", lines[1])
	}
	if !strings.Contains(lines[2], "Body") {
		t.Errorf("lines[2] = %q, want containing Body", lines[2])
	}
	if strings.Contains(lines[3], "\x1b[7m") || !strings.HasSuffix(lines[3], "\x1b[30;46m All \x1b[0m") {
		t.Errorf("lines[3] = %q, want progress badge without reverse video", lines[3])
	}
	if !strings.Contains(lines[3], "All") {
		t.Errorf("lines[3] = %q, want containing All", lines[3])
	}
}

func TestModelViewAppliesSessionTheme(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		theme      config.Theme
		wantBG     string
		wantStatus string
	}{
		{
			name:       "light",
			theme:      config.ThemeLight,
			wantBG:     "48;2;250;250;248",
			wantStatus: "\x1b[48;2;226;230;236;38;2;36;41;47m",
		},
		{
			name:       "dark",
			theme:      config.ThemeDark,
			wantBG:     "48;2;24;26;31",
			wantStatus: "\x1b[48;2;44;49;60;38;2;220;223;228m",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := session.New([]byte("hello\n"), 40, 5)
			s.SetTheme(tt.theme)
			if strings.Contains(s.StatusLine(), "\x1b") {
				t.Fatalf("StatusLine() = %q, want no escape", s.StatusLine())
			}
			view := tui.NewModel(s).View()
			lines := strings.Split(view.Content, "\n")
			if len(lines) != 5 {
				t.Fatalf("View() lines = %d, want 5: %q", len(lines), view.Content)
			}
			for i := 1; i < 4; i++ {
				if !strings.Contains(lines[i], tt.wantBG) {
					t.Errorf("trailing row %d = %q, want containing bg %q", i, lines[i], tt.wantBG)
				}
			}
			if !strings.HasPrefix(lines[4], tt.wantStatus) || !strings.HasSuffix(lines[4], "\x1b[0m") {
				t.Errorf("status row = %q, want prefix %q and reset suffix", lines[4], tt.wantStatus)
			}
		})
	}
}

func TestRunExitsImmediatelyOnQ(t *testing.T) {
	t.Parallel()

	s := session.New([]byte("hello\n"), 40, 10)
	var out bytes.Buffer
	err := tui.Run(s, bytes.NewBufferString("q"), &out)
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
	if !strings.Contains(out.String(), "\x1b[?1049h") {
		t.Errorf("Run() output missing alt-screen enter, got %q", out.String())
	}
	if !strings.Contains(out.String(), "\x1b[?1049l") {
		t.Errorf("Run() output missing alt-screen exit, got %q", out.String())
	}
}

func TestRunMouseWheelFollowsPointer(t *testing.T) {
	t.Parallel()

	s := session.New(docContent(40), 80, 10)
	// Open the empty outline, wheel down over it and then over the preview.
	input := strings.NewReader("t\x1b[<65;2;2M\x1b[<65;40;2Mqq")
	var out bytes.Buffer
	p := tea.NewProgram(tui.NewModel(s), tea.WithInput(input), tea.WithOutput(&out), tea.WithWindowSize(80, 10))
	if _, err := p.Run(); err != nil {
		t.Fatal(err)
	}
	if lines := s.VisibleLines(); len(lines) < 2 || lines[0] != "" || lines[1] != "Line 03" {
		t.Fatalf("after terminal wheel events = %q, want preview scrolled once", lines)
	}
}

func imageFixtureDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 200, 100))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.png"), data.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func scrollingImageModel(t *testing.T, protocol tea.ImageProtocol) tui.Model {
	t.Helper()
	s := session.New([]byte("![alt](a.png)\n\n"+strings.Repeat("more\n\n", 10)), 0, 0)
	s.SetBaseDir(imageFixtureDir(t))
	s.SetImageMode(config.ImageModeAuto)
	m := updateNoCmd(t, tui.NewModel(s), tea.WindowSizeMsg{Width: 40, Height: 10})
	return updateNoCmd(t, m, tea.ImageSupportMsg{Protocol: protocol, CellWidth: 10, CellHeight: 20})
}

func wantImageClip(t *testing.T, m tui.Model, want image.Rectangle) tea.Image {
	t.Helper()
	imgs := m.View().Images
	if len(imgs) != 1 || imgs[0].Clip == nil || *imgs[0].Clip != want {
		t.Fatalf("View().Images = %+v, want one image clipped to %v", imgs, want)
	}
	return imgs[0]
}

func TestModelSixelScrollDefersRedraw(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m := scrollingImageModel(t, tea.ImageProtocolSixel)
		viewport := image.Rect(0, 0, 40, 9)
		before := wantImageClip(t, m, viewport)
		m, cmd := updateModel(t, m, keyMsg('j'))
		during := wantImageClip(t, m, image.Rectangle{})
		if during.Image == nil || during.Key != before.Key || during.Width != before.Width ||
			during.Height != before.Height || during.Fit != before.Fit || during.Y != -1 {
			t.Fatalf("scroll did not retain the image at its new position: %+v", during)
		}
		if cmd == nil {
			t.Fatal("scroll did not schedule a redraw")
		}
		m = updateNoCmd(t, m, cmd())
		wantImageClip(t, m, viewport)
	})
}

func TestModelSixelIgnoresStaleRedraw(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m := scrollingImageModel(t, tea.ImageProtocolSixel)
		m, first := updateModel(t, m, keyMsg('j'))
		m, second := updateModel(t, m, tea.MouseWheelMsg{Button: tea.MouseWheelDown})
		if first == nil || second == nil {
			t.Fatal("each scroll should schedule a redraw")
		}
		m = updateNoCmd(t, m, first())
		wantImageClip(t, m, image.Rectangle{})
		m = updateNoCmd(t, m, second())
		if img := wantImageClip(t, m, image.Rect(0, 0, 40, 9)); img.Y != -4 {
			t.Errorf("image Y after key and wheel scroll = %d, want -4", img.Y)
		}
	})
}

func TestModelInlineImageImmediateKeys(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name     string
		protocol tea.ImageProtocol
		key      rune
		wantY    int
	}{
		{"sixel at top", tea.ImageProtocolSixel, 'k', 0},
		{"kitty scroll", tea.ImageProtocolKitty, 'j', -1},
		{"iterm scroll", tea.ImageProtocolITerm2, 'j', -1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := scrollingImageModel(t, tt.protocol)
			m = updateNoCmd(t, m, keyMsg(tt.key))
			img := wantImageClip(t, m, image.Rect(0, 0, 40, 9))
			if img.Y != tt.wantY {
				t.Fatalf("image Y = %d, want %d", img.Y, tt.wantY)
			}
		})
	}
}

func TestModelSixelRestoresImageImmediatelyAfterSelection(t *testing.T) {
	t.Parallel()

	m := scrollingImageModel(t, tea.ImageProtocolSixel)
	m = updateNoCmd(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	if len(m.View().Images) != 0 {
		t.Fatal("focused image covers its placeholder")
	}
	m, _ = updateModel(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})
	wantImageClip(t, m, image.Rect(0, 0, 40, 9))
}

func TestModelSixelResizeDefersRedraw(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m := scrollingImageModel(t, tea.ImageProtocolSixel)
		m, cmd := updateModel(t, m, tea.WindowSizeMsg{Width: 30, Height: 10})
		wantImageClip(t, m, image.Rectangle{})
		if cmd == nil {
			t.Fatal("resize did not schedule a redraw")
		}
		m = updateNoCmd(t, m, cmd())
		wantImageClip(t, m, image.Rect(0, 0, 30, 9))
	})
}

func TestModelSixelOffscreenNeedsNoRedraw(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m := scrollingImageModel(t, tea.ImageProtocolSixel)
		m, _ = updateModel(t, m, keyMsg('j'))
		wantImageClip(t, m, image.Rectangle{})
		m = updateNoCmd(t, m, keyMsg('G'))
		if imgs := m.View().Images; len(imgs) != 0 {
			t.Fatalf("View().Images = %+v, want no images at end", imgs)
		}
	})
}

func TestModelSixelSwitchProtocolDuringScroll(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m := scrollingImageModel(t, tea.ImageProtocolSixel)
		m, _ = updateModel(t, m, keyMsg('j'))
		wantImageClip(t, m, image.Rectangle{})
		m = updateNoCmd(t, m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
		wantImageClip(t, m, image.Rect(0, 0, 40, 9))
	})
}

func TestModelInlineImageProtocols(t *testing.T) {
	t.Parallel()
	dir := imageFixtureDir(t)

	for _, tt := range []struct {
		name       string
		mode       config.ImageMode
		protocol   tea.ImageProtocol
		attributes uv.PrimaryDeviceAttributesEvent
		wantImages bool
	}{
		{"auto unresolved", config.ImageModeAuto, tea.ImageProtocolAuto, nil, false},
		{"auto half blocks", config.ImageModeAuto, tea.ImageProtocolHalfBlocks, nil, false},
		{"auto sixel", config.ImageModeAuto, tea.ImageProtocolSixel, nil, true},
		{"auto kitty", config.ImageModeAuto, tea.ImageProtocolKitty, nil, true},
		{"auto iterm", config.ImageModeAuto, tea.ImageProtocolITerm2, nil, true},
		{"forced sixel", config.ImageModeSixel, tea.ImageProtocolSixel, uv.PrimaryDeviceAttributesEvent{62, 4}, true},
		{"forced sixel unsupported", config.ImageModeSixel, tea.ImageProtocolSixel, uv.PrimaryDeviceAttributesEvent{62, 22}, false},
		{"forced sixel no reply", config.ImageModeSixel, tea.ImageProtocolSixel, nil, false},
		{"forced sixel half blocks", config.ImageModeSixel, tea.ImageProtocolHalfBlocks, nil, false},
		{"never", config.ImageModeNever, tea.ImageProtocolSixel, nil, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := session.New([]byte("![alt](a.png)"), 0, 0)
			s.SetBaseDir(dir)
			s.SetImageMode(tt.mode)
			m := tui.NewModel(s)
			cmd := m.Init()
			if tt.mode == config.ImageModeNever {
				if cmd != nil {
					t.Fatal("never requested terminal image support")
				}
			} else if cmd == nil || cmd() != tea.RequestImageSupport() {
				t.Fatal("Init did not request terminal image support")
			}

			m = updateNoCmd(t, m, tea.WindowSizeMsg{Width: 40, Height: 10})
			if tt.attributes != nil {
				m = updateNoCmd(t, m, tt.attributes)
			}
			m = updateNoCmd(t, m, tea.ImageSupportMsg{Protocol: tt.protocol, CellWidth: 10, CellHeight: 20})
			view := m.View()
			if !tt.wantImages {
				if len(view.Images) != 0 || !strings.Contains(view.Content, "[image: alt]") {
					t.Fatal("want only the image placeholder")
				}
				return
			}
			if len(view.Images) != 1 || view.Images[0].Fit != tea.FitContain ||
				view.Images[0].Clip == nil || *view.Images[0].Clip != image.Rect(0, 0, 40, 9) {
				t.Fatalf("View().Images = %+v, want one image clipped to the viewport", view.Images)
			}
		})
	}
}
