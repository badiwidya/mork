package session_test

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/badiwidya/mork/internal/config"
	"github.com/badiwidya/mork/internal/session"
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
	content := "Intro\n\nText\n\n![Logo](https://example.com/logo.png?x=1)\n\n![](http://example.com/a.jpg)\n\nEnd\n"
	s := newLinkedSession(dir, "README.md", content, 80)
	s.SetExternalOpener(recorder.open)

	s.HandleWheel(0, 4, 1)
	s.Resize(60, 6)
	imageWantTextContains(t, s, "[image: Logo]")
	imageWantTextContains(t, s, "[image: a.jpg]")
	wantOpenerCalls(t, recorder, nil)

	s.HandleClick(0, 1)
	wantOpenerCalls(t, recorder, []string{"https://example.com/logo.png?x=1"})

	s.HandleClick(0, 3)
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

func TestInlineImagesFollowTerminalSupport(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeInlineFixture(t, filepath.Join(dir, "diagram.png"), 200, 100, color.White)
	writeInlineFixture(t, filepath.Join(dir, "photo.jpg"), 160, 80, color.White)
	s := session.New([]byte("![Diagram](diagram.png)\n\n<img src=photo.jpg alt=Photo>\n"), 80, 20)
	s.SetBaseDir(dir)

	s.SetTerminalImageSupport(true, 10, 20)
	if len(s.VisibleImages()) != 0 {
		t.Fatal("default session displayed inline images")
	}
	s.SetImageMode(config.ImageModeAuto)
	imageWantTextContains(t, s, "[image: Diagram]")
	if len(s.VisibleImages()) != 0 {
		t.Fatal("auto displayed inline images before terminal support")
	}
	s.SetTerminalImageSupport(true, 10, 20)
	imgs := s.VisibleImages()
	if len(imgs) != 2 {
		t.Fatalf("VisibleImages() count = %d, want 2", len(imgs))
	}
	for i, want := range []image.Point{{X: 20, Y: 5}, {X: 16, Y: 4}} {
		img := imgs[i]
		if img.Image == nil || img.Width != want.X || img.Height != want.Y || img.Clip != image.Rect(0, 0, 80, 19) {
			t.Errorf("image %d = %+v, want dimensions %v and viewport clip", i, img, want)
		}
	}
	if got := imagePlainText(t, s); strings.Contains(got, "[image:") {
		t.Errorf("inline images still show placeholder text: %q", got)
	}
	s.SetImageMode(config.ImageModeNever)
	if len(s.VisibleImages()) != 0 {
		t.Fatal("never displayed inline images")
	}
	imageWantTextContains(t, s, "[image: Photo]")
}

func TestInlineImageAutomaticReadBoundary(t *testing.T) {
	t.Parallel()

	parent := t.TempDir()
	dir := filepath.Join(parent, "doc")
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(parent, "outside.png")
	writeInlineFixture(t, outside, 20, 20, color.White)
	writeInlineFixture(t, filepath.Join(dir, "sub", "inside.png"), 20, 20, color.White)
	imageSymlink(t, "sub/inside.png", filepath.Join(dir, "alias.png"))
	imageSymlink(t, "../outside.png", filepath.Join(dir, "escape.png"))
	if err := os.Mkdir(filepath.Join(dir, "directory.png"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe.png"), 0o600); err != nil {
		t.Fatal(err)
	}
	doc := fmt.Sprintf(`![outside](../outside.png)

![absolute](%s)

![escaped symlink](escape.png)

![directory](directory.png)

![pipe](pipe.png)

![remote](https://example.org/inside.png)

![query](sub/inside.png?x)

![fragment](sub/inside.png#x)

![encoded control](sub/ins%%00ide.png)

![inside](sub/inside.png)

![alias](alias.png)
`, outside)
	s := session.New([]byte(doc), 80, 40)
	s.SetBaseDir(dir)
	s.SetImageMode(config.ImageModeSixel)
	s.SetTerminalImageSupport(true, 10, 20)

	imgs := s.VisibleImages()
	if len(imgs) != 2 || imgs[0].Y != 18 || imgs[1].Y != 20 {
		t.Fatalf("VisibleImages() = %+v, want only the inside image and its alias", imgs)
	}
	for _, want := range []string{
		"[image: outside]", "[image: absolute]", "[image: escaped symlink]",
		"[image unavailable: directory]", "[image unavailable: pipe]",
		"[image: remote]", "[image: query]", "[image: fragment]", "[image: encoded control]",
	} {
		imageWantTextContains(t, s, want)
	}
}

func TestInlineImagesKeepIneligiblePlaceholders(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeInlineFixture(t, filepath.Join(dir, "a.png"), 20, 20, color.White)
	writeInlineFixture(t, filepath.Join(dir, "wide.png"), 4097, 1, color.White)
	writeGray16PNG(t, filepath.Join(dir, "deep.png"), 4096, 2049)
	writeInlineFixture(t, filepath.Join(dir, "large.png"), 20, 20, color.White)
	if err := os.Truncate(filepath.Join(dir, "large.png"), (20<<20)+1); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "corrupt.png"), "bad PNG")
	writeFile(t, filepath.Join(dir, "format.png"), "GIF89a")
	writeFile(t, filepath.Join(dir, "icon.svg"), "<svg/>")

	doc := `Before ![Mixed](a.png) after.

[![Wrapped](a.png)](https://example.org)

[![Same destination](a.png)](a.png)

<table><tr><td><img src="a.png" alt="HTML table"></td></tr></table>

<a href=""><img src="a.png" alt="HTML anchor"></a>

| Column |
| ------ |
| ![Table](a.png) |

![Wide](wide.png)

![Deep](deep.png)

![Large](large.png)

![Corrupt](corrupt.png)

![Format](format.png)

![Vector](icon.svg)
`
	s := session.New([]byte(doc), 80, 40)
	s.SetBaseDir(dir)
	s.SetImageMode(config.ImageModeAuto)
	s.SetTerminalImageSupport(true, 10, 20)
	if len(s.VisibleImages()) != 0 {
		t.Fatal("ineligible image rendered inline")
	}
	for _, label := range []string{"Mixed", "Wrapped", "Same destination", "HTML table", "HTML anchor", "Table", "Wide", "Deep", "Large", "Corrupt", "Format", "Vector"} {
		imageWantTextContains(t, s, "[image: "+label+"]")
	}
}

// Keep the PNG decodable so a missing budget check would render it. Compress
// repeated blank rows directly to avoid allocating and filtering the full image.
func writeGray16PNG(t *testing.T, path string, width, height int) {
	t.Helper()
	var data bytes.Buffer
	w, err := zlib.NewWriterLevel(&data, zlib.BestSpeed)
	if err != nil {
		t.Fatal(err)
	}
	row := make([]byte, 1+2*width) // filter byte and 16-bit grayscale samples
	for range height {
		if _, err := w.Write(row); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	pngData := []byte("\x89PNG\r\n\x1a\n")
	chunk := func(name string, payload []byte) {
		pngData = binary.BigEndian.AppendUint32(pngData, uint32(len(payload)))
		start := len(pngData)
		pngData = append(pngData, name...)
		pngData = append(pngData, payload...)
		pngData = binary.BigEndian.AppendUint32(pngData, crc32.ChecksumIEEE(pngData[start:]))
	}
	var header [13]byte
	binary.BigEndian.PutUint32(header[:4], uint32(width))
	binary.BigEndian.PutUint32(header[4:8], uint32(height))
	header[8] = 16
	chunk("IHDR", header[:])
	chunk("IDAT", data.Bytes())
	chunk("IEND", nil)
	if err := os.WriteFile(path, pngData, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestInlineImagesRespectDocumentBudget(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	img := image.NewPaletted(image.Rect(0, 0, 4096, 4096), color.Palette{color.Black, color.White})
	writeImageFile(t, filepath.Join(dir, "a.png"), img)

	s := session.New([]byte("![One](a.png)\n\n![Two](a.png)\n\n![Three](a.png)"), 20, 35)
	s.SetBaseDir(dir)
	s.SetImageMode(config.ImageModeAuto)
	s.SetTerminalImageSupport(true, 10, 20)
	if imgs := s.VisibleImages(); len(imgs) != 2 {
		t.Fatalf("VisibleImages() count = %d, want two 64 MiB image budgets", len(imgs))
	}
	imageWantTextContains(t, s, "[image: Three]")
}

func newMapSession(t *testing.T, doc string, width int) (*session.Session, *openerRecorder, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "map.png")
	writeInlineFixture(t, path, 120, 60, color.White)
	s := newLinkedSession(dir, "guide.md", doc, width)
	s.SetImageMode(config.ImageModeSixel)
	s.SetTerminalImageSupport(true, 10, 20)
	rec := &openerRecorder{}
	s.SetExternalOpener(rec.open)
	return s, rec, path
}

func TestInlineImageFocusWithZeroWidthAlt(t *testing.T) {
	t.Parallel()

	s, _, _ := newMapSession(t, "![&#8203;](map.png)", 40)
	pressKeys(t, s, "tab")
	wantTopContains(t, s, terminalFocus+"map.png")
}

func TestInlineImageFocusPreservesLayout(t *testing.T) {
	t.Parallel()

	s, rec, path := newMapSession(t, "![Map](map.png)\n\n[Next](next.md)", 40)
	original := s.VisibleLines()
	img := onlyVisibleImage(t, s)
	if img.Height != 3 || !strings.Contains(stripANSI(original[4]), "Next") {
		t.Fatalf("want three image rows followed by a gap and Next, got %q", original)
	}
	pressKeys(t, s, "g", "l")
	if lines := s.VisibleLines(); len(lines) != len(original) || !strings.HasPrefix(stripANSI(lines[4]), "Next") {
		t.Fatalf("hints moved the paragraph after the image: %q", lines)
	}
	pressKeys(t, s, "esc")
	wantUnchanged(t, s, original)

	for _, key := range []string{"tab", "shift+tab"} {
		pressKeys(t, s, key)
		wantStatusContains(t, s, "map.png")
		wantTopContains(t, s, terminalFocus+"Map")
		if len(s.VisibleImages()) != 0 || s.VisibleLines()[4] != original[4] {
			t.Fatalf("after %s, want placeholder with Next unchanged", key)
		}
		pressKeys(t, s, key)
		wantStatusContains(t, s, "next.md")
		if got := onlyVisibleImage(t, s); got != img {
			t.Fatalf("after %s, image moved: %+v", key, got)
		}
	}
	wantOpenerCalls(t, rec, nil)
	rec.err = errors.New("viewer failed")
	pressKeys(t, s, "tab", "enter")
	wantStatusContains(t, s, "viewer failed")
	wantOpenerCalls(t, rec, []string{path})
	wantTopContains(t, s, terminalFocus+"Map")
	rec.err = nil
	pressKeys(t, s, "enter")
	wantOpenerCalls(t, rec, []string{path, path})
	wantTopContains(t, s, terminalFocus+"Map")
	pressKeys(t, s, "esc")
	wantUnchanged(t, s, original)
}

func TestInlineImageFocusAfterReflow(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeInlineFixture(t, filepath.Join(dir, "a.png"), 100, 60, color.White)
	const doc = "![Transit map](a.png)\n\nAfter\n\nLast"
	s := newLinkedSession(dir, "guide.md", doc, 32)
	s.SetImageMode(config.ImageModeSixel)
	s.SetTerminalImageSupport(true, 10, 20)
	s.SetTheme(config.ThemeLight)
	pressKeys(t, s, "tab", "g", "l")
	s.Resize(8, 6)
	if got := stripANSI(topLine(t, s)); got != "Transit…" {
		t.Fatalf("after narrowing, want focused label fitted to eight cells, got %q", got)
	}
	s.Resize(16, 6)
	line := topLine(t, s)
	if stripANSI(line) != "Transit m…      " || strings.Contains(line, "\x1b[0m ") {
		t.Fatalf("want truncated label and light background after focus, got %q", line)
	}
	pressKeys(t, s, "j")
	if img := onlyVisibleImage(t, s); img.Y != -1 {
		t.Fatalf("after scrolling, image Y = %d, want -1", img.Y)
	}
	pressKeys(t, s, "shift+tab", "g", "l")
	s.Reload([]byte(doc))
	if img := onlyVisibleImage(t, s); img.Y != -1 {
		t.Fatalf("after reload, image Y = %d, want -1", img.Y)
	}
	wantStatusContains(t, s, "guide.md")
}

func TestInlineImageHintsWithClipping(t *testing.T) {
	t.Parallel()

	s, rec, path := newMapSession(t, "> ![Map](map.png)\n\n![](map.png)\n\nAfter", 32)
	pressKeys(t, s, "j")
	before := s.VisibleImages()
	if len(before) != 2 || before[0].Y != -1 || before[1].Y != 3 {
		t.Fatalf("want two clipped images, got %+v", before)
	}
	pressKeys(t, s, "g", "l")
	lines := s.VisibleLines()
	if len(s.VisibleImages()) != 0 || strings.Count(joinedVisible(s), terminalHint) != 2 {
		t.Fatalf("want one hint per image and no graphics, got %q", lines)
	}
	if !strings.HasPrefix(stripANSI(lines[0]), "│ Map") || !strings.HasPrefix(stripANSI(lines[3]), "map.png") {
		t.Fatalf("want alt text and filename on first visible rows, got %q", lines)
	}
	first, second := imageHint(t, lines[0]), imageHint(t, lines[3])
	if first == second {
		t.Fatalf("both images have hint %q", first)
	}
	pressKeys(t, s, strings.Split(first, "")...)
	wantTopContains(t, s, terminalFocus+"Map")
	wantStatusContains(t, s, "map.png")
	if onlyVisibleImage(t, s) != before[1] {
		t.Fatal("second image did not return in place")
	}
	pressKeys(t, s, "g", "l", "esc")
	wantTopContains(t, s, terminalFocus+"Map")
	pressKeys(t, s, "g", "l")
	pressKeys(t, s, strings.Split(second, "")...)
	wantVisibleContains(t, s, terminalFocus+"map.png")
	if onlyVisibleImage(t, s) != before[0] {
		t.Fatal("first image did not return in place")
	}
	wantOpenerCalls(t, rec, nil)
	pressKeys(t, s, "g", "l")
	s.HandleClick(11, 4)
	wantOpenerCalls(t, rec, []string{path})
	if !slices.Equal(s.VisibleImages(), before) {
		t.Fatal("click did not restore both graphics")
	}
}

func imageHint(t *testing.T, line string) string {
	t.Helper()
	_, rest, _ := strings.Cut(line, terminalHint)
	label, _, ok := strings.Cut(rest, "\x1b[0m")
	if !ok || label == "" {
		t.Fatalf("missing image hint in %q", line)
	}
	return label
}

func TestInlineImageClickPreservesVisit(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "a.png")
	writeInlineFixture(t, path, 200, 100, color.White)
	writeFile(t, filepath.Join(dir, "guide.md"), "# Guide\n\n> - ![Diagram](a.png)\n\nDescription")
	s := newLinkedSession(dir, "README.md", "[Guide](guide.md)", 80)
	s.SetImageMode(config.ImageModeSixel)
	s.SetTerminalImageSupport(true, 10, 20)
	s.HandleClick(0, 0)
	s.SetMaxWidth(40)
	s.Resize(80, 5)
	s.HandleWheel(24, 2, 1)
	img := onlyVisibleImage(t, s)
	if img.Y != -1 || img.X != 24 {
		t.Fatalf("image position = (%d,%d), want (24,-1) with prefix, margin and scroll", img.X, img.Y)
	}

	recorder := &openerRecorder{}
	s.SetExternalOpener(recorder.open)
	before := s.VisibleLines()
	status := s.StatusLine()
	s.HandleClick(img.X-1, 0)
	s.HandleClick(img.X+img.Width, 0)
	s.HandleClick(img.X, img.Clip.Max.Y)
	wantOpenerCalls(t, recorder, nil)
	s.HandleClick(img.X, 0)
	s.HandleClick(img.X+img.Width-1, img.Clip.Max.Y-1)
	wantOpenerCalls(t, recorder, []string{path, path})
	if !slices.Equal(s.VisibleLines(), before) || s.StatusLine() != status {
		t.Fatal("click changed the reading position")
	}
	pressKeys(t, s, "h")
	wantStatusContains(t, s, "README.md")
	pressKeys(t, s, "l")
	wantStatusContains(t, s, "guide.md")
	if !slices.Equal(s.VisibleLines(), before) {
		t.Fatal("forward visit did not restore the reading position")
	}
}

func TestInlineImageReflowsAndReloads(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "a.png")
	writeInlineFixture(t, path, 600, 400, color.White)
	doc := []byte("# Guide\n\n![Diagram](a.png)\n\nTail prose")
	s := session.New(doc, 80, 12)
	s.SetBaseDir(dir)
	s.SetImageMode(config.ImageModeAuto)
	s.SetTerminalImageSupport(true, 10, 20)
	orig := onlyVisibleImage(t, s)
	if orig.Width != 60 || orig.Height != 20 || orig.Clip.Max.Y != 11 {
		t.Fatalf("initial image box = %+v, want 60x20 clipped at row 11", orig)
	}

	s.Resize(20, 12)
	narrow := onlyVisibleImage(t, s)
	if narrow.Width != 20 || narrow.Height != 7 || narrow.Key != orig.Key {
		t.Fatalf("resized image box = %+v, want 20x7 with stable key", narrow)
	}
	s.Resize(80, 12)
	pressKeys(t, s, "t")
	toc := onlyVisibleImage(t, s)
	if toc.Clip.Min.X <= 0 || toc.X < toc.Clip.Min.X || toc.Width >= orig.Width {
		t.Fatalf("image box with TOC = %+v, want clipped to the reading pane", toc)
	}

	pressKeys(t, s, "t", "?")
	if len(s.VisibleImages()) != 0 {
		t.Fatal("image visible over help")
	}
	pressKeys(t, s, "q")
	writeInlineFixture(t, path, 600, 400, color.Black)
	s.Reload(doc)
	if got := onlyVisibleImage(t, s); got.Width != orig.Width || got.Key == orig.Key {
		t.Fatal("reload failed to refresh image pixels at the original size")
	}
}

func onlyVisibleImage(t *testing.T, s *session.Session) session.InlineImage {
	t.Helper()
	imgs := s.VisibleImages()
	if len(imgs) != 1 {
		t.Fatalf("VisibleImages() count = %d, want one", len(imgs))
	}
	return imgs[0]
}

func writeInlineFixture(t *testing.T, path string, width, height int, fill color.Color) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	img.Set(0, 0, fill)
	writeImageFile(t, path, img)
}

func writeImageFile(t *testing.T, path string, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if filepath.Ext(path) == ".jpg" {
		err = jpeg.Encode(f, img, nil)
	} else {
		err = png.Encode(f, img)
	}
	if err != nil {
		t.Fatal(err)
	}
}
