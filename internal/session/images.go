package session

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	_ "image/jpeg" // Register JPEG with image.Decode.
	_ "image/png"  // Register PNG with image.Decode.
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/badiwidya/mork/internal/config"
	"github.com/badiwidya/mork/internal/sanitize"
)

const (
	maxImageFileBytes     = 20 << 20
	maxImageDimension     = 4096
	maxImageDecodedBytes  = 64 << 20
	maxDocumentImageBytes = 128 << 20
	defaultCellWidthPx    = 10
	defaultCellHeightPx   = 20
	maxImageRows          = 40
)

type InlineImage struct {
	Image         image.Image
	Key           string
	X, Y          int
	Width, Height int
	Clip          image.Rectangle
	target        *linkTarget
}

type decodedImage struct {
	img    image.Image
	key    string
	bytes  int64
	target *linkTarget
	label  string
}

func localImageRelPath(baseDir, src string) (string, bool) {
	if baseDir == "" || sanitize.Diagnostic(src) != src {
		return "", false
	}
	src = strings.TrimSpace(src)
	if src == "" || strings.ContainsAny(src, "#?") {
		return "", false
	}
	u, err := url.Parse(src)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Opaque != "" || sanitize.Diagnostic(u.Path) != u.Path {
		return "", false
	}
	rel := filepath.Clean(u.Path)
	return rel, filepath.IsLocal(rel)
}

func loadEligibleInlineImage(baseDir string, span inlineSpan, budget int64) *decodedImage {
	rel, ok := localImageRelPath(baseDir, span.imageSrc)
	if !ok || budget <= 0 {
		return nil
	}
	switch strings.ToLower(filepath.Ext(rel)) {
	case ".png", ".jpg", ".jpeg":
	default:
		return nil
	}

	data := readImageFile(baseDir, rel)
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "png" && format != "jpeg") {
		return nil
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxImageDimension || cfg.Height > maxImageDimension {
		return nil
	}
	bytesPerPixel := int64(4)
	switch cfg.ColorModel {
	// A gray 16-bit PNG can also decode to NRGBA64 when it has transparency.
	case color.Gray16Model, color.RGBA64Model, color.NRGBA64Model:
		bytesPerPixel = 8
	}
	size := int64(cfg.Width) * int64(cfg.Height) * bytesPerPixel
	if size > min(maxImageDecodedBytes, budget) {
		return nil
	}

	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	label := span.imageLabel
	if cellWidth(label) == 0 {
		label = filepath.Base(rel)
	}
	sum := sha256.Sum256(data)
	return &decodedImage{
		img: img, key: rel + ":" + hex.EncodeToString(sum[:8]), bytes: size,
		target: span.target, label: label,
	}
}

func readImageFile(baseDir, rel string) []byte {
	root, err := os.OpenRoot(baseDir)
	if err != nil {
		return nil
	}
	defer func() { _ = root.Close() }()
	if info, err := root.Stat(rel); err != nil || !info.Mode().IsRegular() {
		return nil
	}
	// A path replaced by a FIFO after Stat must not block before f.Stat.
	f, err := root.OpenFile(rel, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxImageFileBytes {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(f, maxImageFileBytes+1))
	if err != nil || len(data) > maxImageFileBytes {
		return nil
	}
	return data
}

func (b block) standaloneImage() (inlineSpan, bool) {
	if b.kind != blockParagraph {
		return inlineSpan{}, false
	}
	var found inlineSpan
	for _, span := range b.spans {
		if span.imageSrc == "" && !span.hardBreak && strings.TrimSpace(span.text) == "" {
			continue
		}
		if found.imageSrc != "" || span.imageSrc == "" || span.imageLinked || span.imageInTable {
			return inlineSpan{}, false
		}
		found = span
	}
	return found, found.imageSrc != ""
}

func imageBoxCells(bounds image.Rectangle, maxCols int, cell image.Point) (cols, rows int) {
	pw, ph := float64(bounds.Dx()), float64(bounds.Dy())
	cw, ch := float64(cell.X), float64(cell.Y)
	scale := min(1, float64(maxCols)*cw/pw, maxImageRows*ch/ph)
	return max(1, int(math.Round(pw*scale/cw))), max(1, int(math.Round(ph*scale/ch)))
}

func (s *Session) ImageMode() config.ImageMode {
	return s.imageMode
}

func (s *Session) SetImageMode(mode config.ImageMode) {
	if mode == config.ImageModeUnknown {
		mode = config.ImageModeAuto
	}
	s.imageMode = mode
	if mode == config.ImageModeNever {
		s.SetTerminalImageSupport(false, 0, 0)
	}
}

func (s *Session) SetTerminalImageSupport(supported bool, cellWidth, cellHeight int) {
	var cell image.Point
	if supported && s.imageMode != config.ImageModeNever {
		if cellWidth <= 0 {
			cellWidth = defaultCellWidthPx
		}
		if cellHeight <= 0 {
			cellHeight = defaultCellHeightPx
		}
		cell = image.Pt(cellWidth, cellHeight)
	}
	if cell == s.imageCell {
		return
	}

	s.anchor, s.hasAnchor = s.currentAnchor()
	wasActive := s.imageCell != (image.Point{})
	s.imageCell = cell
	if wasActive != (cell != (image.Point{})) {
		s.resolveImages()
	}
	s.rebuildLayout()
	s.restoreOffset()
	s.clampTOCState()
	s.syncAfterLayout()
}

func (s *Session) resolveImages() {
	resolveDocumentImages(&s.doc, s.baseDir)
	s.inlineImages = nil
	if s.imageCell == (image.Point{}) {
		return
	}
	remaining := int64(maxDocumentImageBytes)
	for i, b := range s.doc.blocks {
		if span, ok := b.standaloneImage(); ok {
			if img := loadEligibleInlineImage(s.baseDir, span, remaining); img != nil {
				if s.inlineImages == nil {
					s.inlineImages = make(map[int]*decodedImage)
				}
				s.inlineImages[i] = img
				remaining -= img.bytes
			}
		}
	}
}

func (s *Session) VisibleImages() []InlineImage {
	if s.hints != nil {
		return nil
	}
	images := s.ImagePlacements()
	if s.focus == nil {
		return images
	}
	return slices.DeleteFunc(images, func(img InlineImage) bool {
		return img.target == s.focus.target
	})
}

// ImagePlacements includes graphics temporarily replaced by link labels so
// the terminal can distinguish a selection change from a scroll or resize.
func (s *Session) ImagePlacements() []InlineImage {
	vh := s.ViewportHeight()
	if s.helpOpen || s.width <= 0 || vh <= 0 || len(s.layout.images) == 0 {
		return nil
	}
	clip := image.Rect(s.width-s.viewportWidth(), 0, s.width, vh)
	var visible []InlineImage
	for _, img := range s.layout.images {
		img.X += clip.Min.X
		img.Y -= s.offset
		box := image.Rect(img.X, img.Y, img.X+img.Width, img.Y+img.Height)
		if box.Overlaps(clip) {
			img.Clip = clip
			visible = append(visible, img)
		}
	}
	return visible
}
