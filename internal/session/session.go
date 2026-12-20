package session

import (
	"crypto/sha256"
	"fmt"
	"image"
	"path/filepath"
	"slices"
	"strings"

	"github.com/badiwidya/mork/internal/config"
	"github.com/badiwidya/mork/internal/sanitize"
	"github.com/badiwidya/mork/internal/source"
)

type visit struct {
	doc       document
	anchor    lineAnchor
	topAnchor lineAnchor
	docName   string
	baseDir   string
	filePath  string
	offset    int
	hasAnchor bool
	snapshot  bool
}

type Session struct {
	doc           document
	layout        layout
	anchor        lineAnchor
	theme         config.Theme
	docName       string
	baseDir       string
	filePath      string
	feedback      string
	reloadWarning string
	openExternal  func(target string) error
	visits        []visit
	width         int
	height        int
	maxWidth      int
	offset        int
	visitIndex    int
	pendingKey    string
	helpOpen      bool
	tocOpen       bool
	tocCursor     int
	tocScroll     int
	hasAnchor     bool
	snapshot      bool
	search        searchState
	imageMode     config.ImageMode
	imageCell     image.Point
	inlineImages  map[int]*decodedImage
}

func New(content []byte, width, height int) *Session {
	doc := parseDocument(content)
	s := &Session{
		doc:       doc,
		theme:     config.ThemeTerminal,
		imageMode: config.ImageModeNever,
		maxWidth:  config.DefaultMaxWidth,
		visits:    []visit{{doc: doc}},
	}
	s.Resize(width, height)
	return s
}

func (s *Session) SetTheme(theme config.Theme) {
	if theme == config.ThemeUnknown {
		theme = config.ThemeTerminal
	}
	s.theme = theme
	s.rebuildLayout()
	s.syncSearchAfterLayout()
}

func (s *Session) SetMaxWidth(maxWidth int) {
	if anch, ok := s.currentAnchor(); ok {
		s.anchor = anch
		s.hasAnchor = true
	}
	s.maxWidth = max(0, maxWidth)
	s.rebuildLayout()
	s.restoreOffset()
	s.syncSearchAfterLayout()
}

func (s *Session) StatusBarStyle() (string, string) {
	return paletteForTheme(s.theme).statusOpen, sgrReset
}

func (s *Session) EmptyRow() string {
	return paletteForTheme(s.theme).emptyRow(s.width)
}

func (s *Session) SetDocumentName(name string) {
	s.docName = sanitize.Diagnostic(name)
}

func (s *Session) SetBaseDir(dir string) {
	s.baseDir = dir
	s.resolveImages()
	if len(s.visits) > 0 {
		s.visits[s.visitIndex].baseDir = dir
		s.visits[s.visitIndex].doc = s.doc
	}
	s.rebuildLayout()
	s.clampOffset()
	s.syncSearchAfterLayout()
}

func (s *Session) SetFilePath(path string) {
	if path == "" {
		s.filePath = ""
	} else {
		s.filePath = filepath.Clean(path)
		s.snapshot = false
	}
	if len(s.visits) > 0 {
		s.visits[s.visitIndex].filePath = s.filePath
		s.visits[s.visitIndex].snapshot = s.snapshot
	}
}

func (s *Session) SetSnapshot() {
	s.snapshot = true
	s.filePath = ""
	if len(s.visits) > 0 {
		s.visits[s.visitIndex].snapshot = true
		s.visits[s.visitIndex].filePath = ""
	}
}

func (s *Session) FilePath() string {
	return s.filePath
}

func (s *Session) SetExternalOpener(fn func(target string) error) {
	s.openExternal = fn
}

func (s *Session) inReadingArea(x, y int) bool {
	return !s.helpOpen && x >= 0 && x < s.width && y >= 0 && y < s.ViewportHeight()
}

func (s *Session) HandleWheel(x, y, direction int) {
	if !s.inReadingArea(x, y) || s.search.editing() {
		return
	}
	const wheelStep = 3
	delta := direction * wheelStep
	if s.tocOpen {
		panelW, sepW, _ := tocLayoutWidths(s.width)
		if x < panelW {
			s.scrollTOCBy(delta)
			return
		}
		if x < panelW+sepW {
			return
		}
	}
	// A blocked wheel step must not clear the anchor saved before reflow.
	if (delta < 0 && s.offset == 0) || (delta > 0 && s.offset == s.maxOffset()) {
		return
	}
	s.scrollBy(delta)
}

func (s *Session) HandleClick(x, y int) {
	if !s.inReadingArea(x, y) {
		return
	}
	if s.tocOpen {
		var handled bool
		x, handled = s.handleTOCClick(x, y)
		if handled {
			return
		}
	}
	dest, ok := s.layout.linkAt(s.offset+y, x)
	if !ok {
		return
	}
	resolved, err := resolveLink(s.baseDir, dest)
	if err != nil {
		s.feedback = sanitize.Diagnostic(err.Error())
		return
	}
	switch resolved.kind {
	case linkLocalMarkdown:
		s.openLocalMarkdown(resolved.target, resolved.fragment)
	case linkSameDocAnchor:
		s.followSameDocAnchor(resolved.fragment)
	case linkExternalURL, linkExternalPDF, linkExternalImage:
		s.openExternalTarget(resolved.target)
	default:
		s.feedback = sanitize.Diagnostic(errUnsupportedDestination.Error())
	}
}

func (s *Session) followSameDocAnchor(fragment string) {
	blockIdx, ok := s.doc.headingBlockIndex(fragment)
	if !ok {
		s.feedback = sanitize.Diagnostic(fmt.Sprintf("heading not found: #%s", fragment))
		return
	}
	s.pushVisit(visit{
		doc:       s.doc,
		docName:   s.docName,
		baseDir:   s.baseDir,
		filePath:  s.filePath,
		snapshot:  s.snapshot,
		anchor:    lineAnchor{blockIdx: blockIdx, textOffset: 0},
		hasAnchor: true,
	})
}

func (s *Session) openLocalMarkdown(targetPath, fragment string) {
	content, err := source.LoadFile(targetPath)
	if err != nil {
		s.feedback = sanitize.Diagnostic(err.Error())
		return
	}
	doc := parseDocument(content)
	var anchor lineAnchor
	hasAnchor := false
	if fragment != "" {
		blockIdx, ok := doc.headingBlockIndex(fragment)
		if !ok {
			s.feedback = sanitize.Diagnostic(fmt.Sprintf("heading not found: #%s", fragment))
			return
		}
		anchor = lineAnchor{blockIdx: blockIdx, textOffset: 0}
		hasAnchor = true
	}
	clean := filepath.Clean(targetPath)
	s.pushVisit(visit{
		doc:       doc,
		anchor:    anchor,
		docName:   sanitize.Diagnostic(filepath.Base(clean)),
		baseDir:   filepath.Dir(clean),
		filePath:  clean,
		snapshot:  false,
		hasAnchor: hasAnchor,
	})
}

func (s *Session) pushVisit(next visit) {
	s.saveCurrentVisit()
	s.visits = append(s.visits[:s.visitIndex+1], next)
	s.visitIndex++
	s.restoreVisit(next, next.doc)
	s.pendingKey = ""
	s.clearSearch()
	s.feedback = ""
}

func (s *Session) openExternalTarget(target string) {
	if s.openExternal == nil {
		s.feedback = "external viewer unavailable"
		return
	}
	if err := s.openExternal(target); err != nil {
		s.feedback = sanitize.Diagnostic(err.Error())
		return
	}
	s.feedback = ""
}

func (s *Session) viewportWidth() int {
	if !s.tocOpen {
		return s.width
	}
	_, _, vpW := tocLayoutWidths(s.width)
	return vpW
}

func (s *Session) rebuildLayout() {
	if vpW := s.viewportWidth(); vpW > 0 {
		s.layout = buildLayout(s.doc, vpW, s.maxWidth, s.theme, s.imageCell, s.inlineImages)
	} else {
		s.layout = layout{}
	}
}

func (s *Session) currentAnchor() (lineAnchor, bool) {
	if s.hasAnchor {
		return s.anchor, true
	}
	anchor := s.topAnchor()
	return anchor, anchor.blockIdx >= 0
}

func (s *Session) topAnchor() lineAnchor {
	if s.ViewportHeight() == 0 || len(s.layout.anchors) == 0 {
		return lineAnchor{blockIdx: -1}
	}
	return s.layout.anchors[min(s.offset, len(s.layout.anchors)-1)]
}

func (s *Session) snapshotVisit() visit {
	anchor, hasAnchor := s.currentAnchor()
	top := s.topAnchor()
	if top.blockIdx < 0 && hasAnchor {
		top = anchor
	}
	return visit{
		doc:       s.doc,
		anchor:    anchor,
		topAnchor: top,
		docName:   s.docName,
		baseDir:   s.baseDir,
		filePath:  s.filePath,
		offset:    s.offset,
		hasAnchor: hasAnchor,
		snapshot:  s.snapshot,
	}
}

func (s *Session) saveCurrentVisit() {
	s.visits[s.visitIndex] = s.snapshotVisit()
}

func (s *Session) restoreVisit(v visit, doc document) {
	s.docName = v.docName
	s.baseDir = v.baseDir
	s.filePath = v.filePath
	s.snapshot = v.snapshot
	s.restoreDocument(v, doc)
	if s.tocOpen {
		s.syncTOCCursorToViewport()
	} else {
		s.clampTOCState()
	}
}

func (s *Session) restoreDocument(v visit, doc document) {
	s.doc = doc
	s.reloadWarning = ""
	s.resolveImages()
	s.rebuildLayout()
	s.anchor = v.anchor
	s.hasAnchor = v.hasAnchor
	if v.doc.revision != s.doc.revision {
		// A saved reflow anchor can sit below the top of a clamped viewport.
		s.anchor, s.hasAnchor = v.doc.remapAnchor(v.topAnchor, s.doc)
	}
	s.offset = v.offset
	s.restoreOffset()
}

func (s *Session) restoreOffset() {
	// Keep the last displayed offset until there is a visible page to clamp to.
	if s.width == 0 || s.ViewportHeight() == 0 {
		return
	}
	if s.hasAnchor && len(s.layout.anchors) > 0 {
		s.offset = s.layout.lineForAnchor(s.anchor)
	}
	s.clampOffset()
}

func (s *Session) goBack() {
	if s.visitIndex > 0 {
		s.moveTo(s.visitIndex - 1)
	}
}

func (s *Session) goForward() {
	if s.visitIndex < len(s.visits)-1 {
		s.moveTo(s.visitIndex + 1)
	}
}

func (s *Session) moveTo(target int) {
	s.saveCurrentVisit()
	s.visitIndex = target
	v := s.visits[target]
	doc, err := v.loadDocument()
	s.restoreVisit(v, doc)
	s.pendingKey = ""
	s.clearSearch()
	s.feedback = ""
	if err != nil {
		s.ReloadFailed(err)
	}
}

func (v visit) loadDocument() (document, error) {
	if v.filePath == "" {
		return v.doc, nil
	}
	content, err := source.LoadFile(v.filePath)
	if err != nil || sha256.Sum256(content) == v.doc.revision {
		return v.doc, err
	}
	return parseDocument(content), nil
}

func (s *Session) Reload(content []byte) {
	if s.snapshot {
		return
	}
	prev := s.snapshotVisit()
	s.restoreDocument(prev, parseDocument(content))
	if len(s.visits) > 0 {
		s.saveCurrentVisit()
	}
	s.clampTOCState()
	s.remapSearchStart(prev.doc)
	s.syncSearchAfterLayout()
}

func (s *Session) ReloadFailed(err error) {
	if s.snapshot {
		return
	}
	if err == nil {
		return
	}
	if !s.helpOpen && s.pendingKey == "" && !s.search.active() {
		s.feedback = ""
	}
	s.reloadWarning = "reload failed: " + sanitize.Diagnostic(err.Error())
}

func (s *Session) Resize(width, height int) {
	if anchor, ok := s.currentAnchor(); ok {
		s.anchor = anchor
		s.hasAnchor = true
	}
	s.width = max(0, width)
	s.height = max(0, height)
	if panelW, _, _ := tocLayoutWidths(s.width); s.tocOpen && panelW <= 0 {
		s.tocOpen = false
	}
	if s.viewportWidth() != s.layout.width || s.maxWidth != s.layout.maxWidth || s.theme != s.layout.theme {
		s.rebuildLayout()
	}
	s.restoreOffset()
	s.clampTOCState()
	s.syncSearchAfterLayout()
}

func (s *Session) ViewportHeight() int {
	return max(0, s.height-1)
}

func (s *Session) VisibleLines() []string {
	vh := s.ViewportHeight()
	if s.width <= 0 || vh <= 0 {
		return nil
	}
	if s.helpOpen {
		return helpLines(s.width, vh, paletteForTheme(s.theme))
	}
	start := min(s.offset, len(s.layout.lines))
	end := min(start+vh, len(s.layout.lines))
	s.highlightVisibleCode(start, end)
	docLines := s.layout.lines[start:end]
	if s.search.active() {
		docLines = s.highlightVisibleLines(docLines, start)
	}
	if s.tocOpen {
		panelW, _, vpW := tocLayoutWidths(s.width)
		if panelW > 0 {
			return tocView{
				entries: tocEntries(s.doc),
				cursor:  s.tocCursor,
				scroll:  s.tocScroll,
				panelW:  panelW,
				vpW:     vpW,
				vh:      vh,
				pal:     paletteForTheme(s.theme),
			}.render(docLines)
		}
	}
	if s.search.active() {
		return docLines
	}
	return slices.Clone(docLines)
}

func (s *Session) StatusLine() string {
	if s.width <= 0 || s.height <= 0 {
		return ""
	}
	right := s.progressText()
	if !s.helpOpen && s.pendingKey == "" {
		if count := s.search.countText(); count != "" && cellWidth(count)+1+cellWidth(right) <= s.width {
			right = count + " " + right
		}
	}
	return formatStatusLine(s.width, s.leftText(), right)
}

func (s *Session) leftText() string {
	detail := s.feedback
	if s.reloadWarning != "" {
		switch {
		case detail == "":
			detail = s.reloadWarning
		case s.search.active() && !s.helpOpen && s.pendingKey == "":
			detail += " · " + s.reloadWarning
		}
	}
	if s.docName != "" && detail != "" {
		return s.docName + " · " + detail
	}
	if detail != "" {
		return detail
	}
	return s.docName
}

func (s *Session) progressText() string {
	maxOff := s.maxOffset()
	switch {
	case len(s.layout.lines) == 0 || maxOff == 0:
		return "All"
	case s.offset == 0:
		return "Top"
	case s.offset >= maxOff:
		return "Bot"
	default:
		pct := min(99, max(1, (s.offset*100+maxOff/2)/maxOff))
		return fmt.Sprintf("%d%%", pct)
	}
}

func formatStatusLine(width int, left, right string) string {
	rightWidth := cellWidth(right)
	if width <= rightWidth {
		return truncateRunes(right, width)
	}
	if width == rightWidth+1 {
		return " " + right
	}

	available := width - rightWidth - 2
	left = truncateCells(left, available-1)
	gap := available - cellWidth(left)
	return " " + left + strings.Repeat(" ", gap) + right + " "
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	if maxRunes == 1 {
		return string(runes[:1])
	}
	return string(runes[:maxRunes-1]) + "…"
}

func (s *Session) HandleKey(key string) bool {
	if s.helpOpen {
		return s.handleHelpKey(key)
	}
	if s.tocOpen {
		return s.handleTOCKey(key)
	}
	if s.search.editing() {
		return s.handleSearchKey(key)
	}
	return s.handleReadingKey(key)
}

func (s *Session) handleHelpKey(key string) bool {
	if key == "q" || key == "esc" {
		s.helpOpen = false
		s.feedback = s.search.statusText()
	}
	return false
}

func (s *Session) handleReadingKey(key string) bool {
	if pending := s.pendingKey; pending != "" {
		s.pendingKey = ""
		s.feedback = s.search.statusText()
		switch {
		case pending == "g" && key == "g":
			s.setOffset(0)
			return false
		case pending == "]" && key == "h":
			s.stepBlock(blockHeading, 1)
			return false
		case pending == "[" && key == "h":
			s.stepBlock(blockHeading, -1)
			return false
		case pending == "]" && key == "c":
			s.stepBlock(blockCode, 1)
			return false
		case pending == "[" && key == "c":
			s.stepBlock(blockCode, -1)
			return false
		case key == "esc":
			return false
		}
	}
	if key == "g" || key == "]" || key == "[" {
		s.pendingKey = key
		s.feedback = key
		return false
	}

	switch key {
	case "q":
		return true
	case "?":
		s.helpOpen = true
		s.feedback = "Help — q/Esc to close"
	case "t":
		s.toggleTOC(true)
	case "/":
		s.startSearch()
	case "n":
		s.stepSearch(1)
	case "N":
		s.stepSearch(-1)
	case "esc":
		if s.search.confirmed() {
			s.clearSearch()
		}
	case "j":
		s.scrollBy(1)
	case "k":
		s.scrollBy(-1)
	case "ctrl+d":
		s.scrollBy(s.halfPageStep())
	case "ctrl+u":
		s.scrollBy(-s.halfPageStep())
	case "f", "ctrl+f":
		s.scrollBy(s.ViewportHeight())
	case "b", "ctrl+b":
		s.scrollBy(-s.ViewportHeight())
	case "G", "shift+g":
		s.setOffset(s.maxOffset())
	case "h":
		s.goBack()
	case "l":
		s.goForward()
	}
	return false
}

func (s *Session) stepBlock(kind blockKind, dir int) {
	if len(s.layout.lines) == 0 {
		return
	}
	var lines []int
	lastBlock := -1
	for lineIdx, a := range s.layout.anchors {
		if a.textOffset < 0 || a.blockIdx == lastBlock || s.doc.blocks[a.blockIdx].kind != kind {
			continue
		}
		lastBlock = a.blockIdx
		lines = append(lines, lineIdx)
	}
	if dir > 0 {
		for _, line := range lines {
			if line > s.offset {
				s.setOffset(line)
				return
			}
		}
		return
	}
	for _, line := range slices.Backward(lines) {
		if line < s.offset {
			s.setOffset(line)
			return
		}
	}
}

func (s *Session) maxOffset() int {
	vh := s.ViewportHeight()
	if vh <= 0 || len(s.layout.lines) <= vh {
		return 0
	}
	return len(s.layout.lines) - vh
}

func (s *Session) clampOffset() {
	s.offset = min(max(0, s.offset), s.maxOffset())
}

func (s *Session) setOffset(offset int) {
	s.offset = offset
	s.clampOffset()
	s.hasAnchor = false
}

func (s *Session) scrollBy(delta int) {
	s.setOffset(s.offset + delta)
}

func (s *Session) halfPageStep() int {
	vh := s.ViewportHeight()
	if vh <= 0 {
		return 0
	}
	return max(1, vh/2)
}
