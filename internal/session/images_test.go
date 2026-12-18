package session_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/badiwidya/mdr/internal/session"
)

func imagePlainText(t *testing.T, s *session.Session) string {
	t.Helper()
	return stripANSI(joinedVisible(s))
}

func imageWantTextContains(t *testing.T, s *session.Session, want string) {
	t.Helper()
	if got := imagePlainText(t, s); !strings.Contains(got, want) {
		t.Errorf("VisibleLines() = %q, want containing %q", got, want)
	}
}

func imageSymlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("Symlink(%q, %q) error = %v", target, link, err)
	}
}

func TestImagePlaceholderLabels(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		files   []string
		content string
		want    []string
	}{
		{
			name:    "alt text",
			files:   []string{"arch.png"},
			content: "![Architecture diagram](arch.png)\n",
			want:    []string{"[image: Architecture diagram]"},
		},
		{
			name:    "formatted alt",
			files:   []string{"arch.png"},
			content: "![*Bold* `code`](arch.png)\n",
			want:    []string{"[image: Bold code]"},
		},
		{
			name:    "filename fallback",
			files:   []string{"diagrams/arch.png"},
			content: "![](diagrams/arch.png)\n",
			want:    []string{"[image: arch.png]"},
		},
		{
			name:    "remote filename fallback",
			content: "![](https://example.com/a/logo.svg?v=1)\n",
			want:    []string{"[image: logo.svg]"},
		},
		{
			name:    "empty fallback",
			content: "![](https://example.com/)\n",
			want:    []string{"[image: image]"},
		},
		{
			name:    "unsupported inline formats .svg/.webp/.gif",
			files:   []string{"diagram.svg", "photo.webp", "anim.gif"},
			content: "![Vector](diagram.svg)\n\n![Photo](photo.webp)\n\n![Anim](anim.gif)\n",
			want:    []string{"[image: Vector]", "[image: Photo]", "[image: Anim]"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			for _, file := range tt.files {
				writeFile(t, filepath.Join(dir, file), "img\n")
			}
			s := newLinkedSession(dir, "README.md", tt.content, 80)
			for _, want := range tt.want {
				imageWantTextContains(t, s, want)
			}
		})
	}
}

func TestImageLocalClickOpensViewer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		files   []string
		content string
		x       int
		want    []string
	}{
		{
			name:    "local placeholder",
			files:   []string{"pic.png"},
			content: "![Pic](pic.png)\n",
			x:       0,
			want:    []string{"pic.png"},
		},
		{
			name:    "local image link",
			files:   []string{"pic.png"},
			content: "[Open pic](pic.png)\n",
			x:       0,
			want:    []string{"pic.png"},
		},
		{
			name:    "nested subdir",
			files:   []string{"sub/diagram.webp"},
			content: "![Diagram](sub/diagram.webp)\n",
			x:       0,
			want:    []string{"sub", "diagram.webp"},
		},
		{
			name:    "unsupported inline .svg",
			files:   []string{"icon.svg"},
			content: "![Icon](icon.svg)\n",
			x:       0,
			want:    []string{"icon.svg"},
		},
		{
			name:    "wrapped placeholder",
			files:   []string{"pic.png"},
			content: "See ![Pic](pic.png) end\n",
			x:       4,
			want:    []string{"pic.png"},
		},
		{
			name:    "adjacent text does not open",
			files:   []string{"pic.png"},
			content: "See ![Pic](pic.png).\n",
			x:       0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			for _, file := range tt.files {
				writeFile(t, filepath.Join(dir, file), "img\n")
			}
			recorder := &openerRecorder{}
			s := newLinkedSession(dir, "README.md", tt.content, 80)
			s.SetExternalOpener(recorder.open)
			before := s.VisibleLines()
			s.HandleClick(tt.x, 0)
			var want []string
			if tt.want != nil {
				want = []string{filepath.Join(append([]string{dir}, tt.want...)...)}
			}
			wantOpenerCalls(t, recorder, want)
			wantUnchanged(t, s, before)
		})
	}
}

func TestImageMissingMarkedUnavailable(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "missing_dir"), 0o755); err != nil {
		t.Fatalf("Mkdir(missing_dir) error = %v", err)
	}

	recorder := &openerRecorder{}
	content := "Before ![Ghost](missing.png) after.\n\n![](missing_dir)\n"
	s := newLinkedSession(dir, "README.md", content, 200)
	s.SetExternalOpener(recorder.open)
	imageWantTextContains(t, s, "Before [image unavailable: Ghost] after.")
	imageWantTextContains(t, s, "[image unavailable: missing_dir]")

	before := s.VisibleLines()
	s.HandleClick(57, 0)
	wantOpenerCalls(t, recorder, nil)
	wantUnchanged(t, s, before)
	wantStatusContains(t, s, "README.md", "does not exist")
}

func TestImageRemotePlaceholderAndClick(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	recorder := &openerRecorder{}
	content := "![Logo](https://example.com/logo.png?x=1)\n\n![](http://example.com/a.jpg)\n"
	s := newLinkedSession(dir, "README.md", content, 80)
	s.SetExternalOpener(recorder.open)

	imageWantTextContains(t, s, "[image: Logo]")
	imageWantTextContains(t, s, "[image: a.jpg]")
	wantOpenerCalls(t, recorder, nil)

	s.HandleClick(0, 0)
	wantOpenerCalls(t, recorder, []string{"https://example.com/logo.png?x=1"})

	s.HandleClick(0, 2)
	wantOpenerCalls(t, recorder, []string{
		"https://example.com/logo.png?x=1",
		"http://example.com/a.jpg",
	})
}

func TestImageWrappedInLinkOpensOuterLink(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "badge.svg"), "<svg/>\n")

	recorder := &openerRecorder{}
	s := newLinkedSession(dir, "README.md", "[![Badge](badge.svg)](https://example.com/build)\n", 80)
	s.SetExternalOpener(recorder.open)
	imageWantTextContains(t, s, "[image: Badge]")

	s.HandleClick(0, 0)
	wantOpenerCalls(t, recorder, []string{"https://example.com/build"})
}

func TestImageWrappedMissingInnerOpensOuterLink(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	recorder := &openerRecorder{}
	s := newLinkedSession(dir, "README.md", "[![Badge](missing.png)](https://example.com/build)\n", 80)
	s.SetExternalOpener(recorder.open)
	imageWantTextContains(t, s, "[image: Badge]")
	if got := imagePlainText(t, s); strings.Contains(got, "[image unavailable:") {
		t.Errorf("VisibleLines() = %q, want no unavailable marker for wrapped image", got)
	}

	s.HandleClick(0, 0)
	wantOpenerCalls(t, recorder, []string{"https://example.com/build"})
}

func TestImageAutomaticReadBoundary(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("MkdirAll(sub) error = %v", err)
	}
	writeFile(t, filepath.Join(dir, "outside.png"), "img\n")
	writeFile(t, filepath.Join(sub, "inside.png"), "img\n")
	imageSymlink(t, filepath.Join("..", "outside.png"), filepath.Join(sub, "esc-exist.png"))
	imageSymlink(t, filepath.Join("..", "nope.png"), filepath.Join(sub, "esc-miss.png"))
	imageSymlink(t, "inside-missing.png", filepath.Join(sub, "in-miss.png"))
	imageSymlink(t, "inside.png", filepath.Join(sub, "in-exist.png"))

	absMissing := filepath.Join(dir, "absent.png")
	content := fmt.Sprintf(
		"![PM](../nope.png)\n\n![PE](../outside.png)\n\n![AM](%s)\n\n![SE](esc-exist.png)\n\n![SM](esc-miss.png)\n\n![IM](in-miss.png)\n\n![IE](in-exist.png)\n",
		absMissing,
	)

	recorder := &openerRecorder{}
	s := session.New([]byte(content), 80, 20)
	s.SetBaseDir(sub)
	s.SetDocumentName("README.md")
	s.SetExternalOpener(recorder.open)

	for _, want := range []string{
		"[image: PM]", "[image: PE]", "[image: AM]",
		"[image: SE]", "[image: SM]", "[image: IE]",
		"[image unavailable: IM]",
	} {
		imageWantTextContains(t, s, want)
	}
	wantOpenerCalls(t, recorder, nil)

	s.HandleClick(0, 2)
	wantOpenerCalls(t, recorder, []string{filepath.Join(dir, "outside.png")})

	s.HandleClick(0, 6)
	wantOpenerCalls(t, recorder, []string{
		filepath.Join(dir, "outside.png"),
		filepath.Join(sub, "esc-exist.png"),
	})
}

func TestImageClickPreservesPositionHistoryAndSanitizesErrors(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	guide := "# Guide\n\nFiller one\n\n![Diag](diag.png)\n\nTail one\n\nTail two\n\nTail three\n\nTail four\n"
	writeFile(t, filepath.Join(dir, "guide.md"), guide)
	writeFile(t, filepath.Join(dir, "diag.png"), "img\n")

	recorder := &openerRecorder{}
	s := newLinkedSession(dir, "README.md", "[guide](guide.md)\n", 80)
	s.SetExternalOpener(recorder.open)
	s.HandleClick(0, 0)
	wantVisibleContains(t, s, "Guide")
	wantStatusContains(t, s, "guide.md")

	pressKeys(t, s, "j", "j", "j", "j")
	imageWantTextContains(t, s, "[image: Diag]")
	assertExternalOpenPreservesState(t, s, recorder, externalOpenCheck{
		target:   filepath.Join(dir, "diag.png"),
		errMsg:   "fail \x1b[31mred\x1b[0m\r\nnext",
		wantErr:  "fail red",
		staleErr: "fail red",
	})
}
