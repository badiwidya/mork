package session

import (
	"slices"
	"strings"

	"github.com/badiwidya/mork/internal/config"
)

type inlineStyle uint8

const (
	stylePlain inlineStyle = 0
	styleBold  inlineStyle = 1 << iota
	styleItalic
	styleStrike
	styleCode
	styleLink
	styleFootnote
)

const (
	sgrReset     = "\x1b[0m"
	taskBoxWidth = 4 // terminal cells for "[ ] " or "[x] "

	lightHighlightOpen = "\x1b[48;2;226;230;236;38;2;36;41;47m"
	darkHighlightOpen  = "\x1b[48;2;44;49;60;38;2;220;223;228m"
)

type palette struct {
	bgParam           string
	fgParam           string
	quoteBarParam     string
	ruleParam         string
	listMarkerParam   string
	taskUnchecked     string
	taskChecked       string
	codeParam         string
	linkParam         string
	footnoteParam     string
	alertParams       [alertCaution + 1]string
	codeBgParam       string
	codeKeywordParam  string
	codeStringParam   string
	codeCommentParam  string
	codeNumberParam   string
	codeFuncParam     string
	codeTypeParam     string
	codeOperatorParam string
	headingParams     [6][]string
	statusOpen        string
	tocCursorOpen     string
	focusOpen         string
	hintOpen          string
	searchMatchOpen   string
	searchActiveOpen  string
}

func paletteForTheme(t config.Theme) palette {
	switch t {
	case config.ThemeLight:
		return palette{
			bgParam:         "48;2;250;250;248",
			fgParam:         "38;2;36;41;47",
			quoteBarParam:   "38;2;110;119;129",
			ruleParam:       "38;2;175;184;193",
			listMarkerParam: "38;2;87;96;106",
			taskUnchecked:   "38;2;110;119;129",
			taskChecked:     "38;2;26;127;55",
			codeParam:       "38;2;149;56;0",
			linkParam:       "38;2;9;105;218",
			footnoteParam:   "38;2;87;96;106",
			alertParams: [alertCaution + 1]string{
				alertNote:      "38;2;9;105;218",
				alertTip:       "38;2;26;127;55",
				alertImportant: "38;2;130;80;223",
				alertWarning:   "38;2;154;103;0",
				alertCaution:   "38;2;207;34;46",
			},
			codeBgParam:       "48;2;240;242;245",
			codeKeywordParam:  "38;2;130;80;223",
			codeStringParam:   "38;2;26;127;55",
			codeCommentParam:  "38;2;110;119;129",
			codeNumberParam:   "38;2;149;56;0",
			codeFuncParam:     "38;2;9;105;218",
			codeTypeParam:     "38;2;191;57;137",
			codeOperatorParam: "38;2;87;96;106",
			headingParams: [6][]string{
				{"1", "4", "38;2;9;105;218"},
				{"1", "38;2;130;80;223"},
				{"1", "38;2;26;127;55"},
				{"1", "38;2;154;103;0"},
				{"1", "38;2;191;57;137"},
				{"1", "38;2;87;96;106"},
			},
			statusOpen:       lightHighlightOpen,
			tocCursorOpen:    lightHighlightOpen,
			focusOpen:        "\x1b[1;38;2;250;250;248;48;2;9;105;218m",
			hintOpen:         "\x1b[1;38;2;250;250;248;48;2;191;57;137m",
			searchMatchOpen:  "\x1b[48;2;158;219;250;38;2;36;41;47m",
			searchActiveOpen: "\x1b[48;2;245;166;35;38;2;24;26;31;1m",
		}
	case config.ThemeDark:
		return palette{
			bgParam:         "48;2;24;26;31",
			fgParam:         "38;2;220;223;228",
			quoteBarParam:   "38;2;127;132;142",
			ruleParam:       "38;2;75;82;99",
			listMarkerParam: "38;2;157;165;180",
			taskUnchecked:   "38;2;127;132;142",
			taskChecked:     "38;2;152;195;121",
			codeParam:       "38;2;229;192;123",
			linkParam:       "38;2;97;175;239",
			footnoteParam:   "38;2;157;165;180",
			alertParams: [alertCaution + 1]string{
				alertNote:      "38;2;97;175;239",
				alertTip:       "38;2;152;195;121",
				alertImportant: "38;2;198;120;221",
				alertWarning:   "38;2;229;192;123",
				alertCaution:   "38;2;224;108;117",
			},
			codeBgParam:       "48;2;33;37;43",
			codeKeywordParam:  "38;2;198;120;221",
			codeStringParam:   "38;2;152;195;121",
			codeCommentParam:  "38;2;127;132;142",
			codeNumberParam:   "38;2;229;192;123",
			codeFuncParam:     "38;2;97;175;239",
			codeTypeParam:     "38;2;86;182;194",
			codeOperatorParam: "38;2;86;182;194",
			headingParams: [6][]string{
				{"1", "4", "38;2;86;182;194"},
				{"1", "38;2;97;175;239"},
				{"1", "38;2;152;195;121"},
				{"1", "38;2;229;192;123"},
				{"1", "38;2;198;120;221"},
				{"1", "38;2;157;165;180"},
			},
			statusOpen:       darkHighlightOpen,
			tocCursorOpen:    darkHighlightOpen,
			focusOpen:        "\x1b[1;38;2;24;26;31;48;2;97;175;239m",
			hintOpen:         "\x1b[1;38;2;24;26;31;48;2;198;120;221m",
			searchMatchOpen:  "\x1b[48;2;45;92;128;38;2;240;244;248m",
			searchActiveOpen: "\x1b[48;2;229;192;123;38;2;24;26;31;1m",
		}
	default:
		return terminalPalette()
	}
}

func terminalPalette() palette {
	return palette{
		quoteBarParam:   "2",
		ruleParam:       "2",
		listMarkerParam: "2",
		taskUnchecked:   "2",
		taskChecked:     "32",
		codeParam:       "33",
		linkParam:       "36",
		footnoteParam:   "2",
		alertParams: [alertCaution + 1]string{
			alertNote:      "34",
			alertTip:       "32",
			alertImportant: "35",
			alertWarning:   "33",
			alertCaution:   "31",
		},
		codeKeywordParam:  "35",
		codeStringParam:   "32",
		codeCommentParam:  "2",
		codeNumberParam:   "33",
		codeFuncParam:     "34",
		codeTypeParam:     "36",
		codeOperatorParam: "36",
		headingParams: [6][]string{
			{"1", "4", "36"},
			{"1", "34"},
			{"1", "32"},
			{"1", "33"},
			{"1", "35"},
			{"1", "2"},
		},
		tocCursorOpen:    "\x1b[1;36m",
		focusOpen:        "\x1b[1;30;46m",
		hintOpen:         "\x1b[1;30;105m",
		searchMatchOpen:  "\x1b[1;4m",
		searchActiveOpen: "\x1b[1;43;30m",
	}
}

func (p palette) hasSurface() bool {
	return p.bgParam != "" || p.fgParam != ""
}

func (p palette) baseOpen() string {
	if !p.hasSurface() {
		return ""
	}
	var params []string
	if p.bgParam != "" {
		params = append(params, p.bgParam)
	}
	if p.fgParam != "" {
		params = append(params, p.fgParam)
	}
	return "\x1b[" + strings.Join(params, ";") + "m"
}

func (p palette) sgr(params ...string) string {
	all := make([]string, 0, len(params)+1)
	if p.bgParam != "" {
		all = append(all, p.bgParam)
	}
	for _, param := range params {
		if param != "" {
			all = append(all, param)
		}
	}
	if len(all) == 0 {
		return ""
	}
	return "\x1b[" + strings.Join(all, ";") + "m"
}

func (p palette) codeSGR(fgParam string) string {
	var params []string
	bg := p.codeBgParam
	if bg == "" {
		bg = p.bgParam
	}
	if bg != "" {
		params = append(params, bg)
	}
	if fgParam != "" {
		params = append(params, fgParam)
	} else if p.hasSurface() && p.fgParam != "" {
		params = append(params, p.fgParam)
	}
	if len(params) == 0 {
		return ""
	}
	return "\x1b[" + strings.Join(params, ";") + "m"
}

func (p palette) codeLinePad(content string, visualWidth, availWidth int) (string, int) {
	if p.codeBgParam == "" {
		return content, visualWidth
	}
	pad := max(0, availWidth-visualWidth)
	if pad == 0 {
		return content, visualWidth
	}
	return content + p.apply(p.codeSGR(""), strings.Repeat(" ", pad)), availWidth
}

func (p palette) apply(open, text string) string {
	if text == "" || open == "" {
		return text
	}
	if p.hasSurface() {
		return open + text + sgrReset + p.baseOpen()
	}
	return open + text + sgrReset
}

func (p palette) quotePrefix() string {
	return p.apply(p.sgr(p.quoteBarParam), "│ ")
}

func (p palette) alertParam(kind alertKind) string {
	if kind > alertCaution {
		return ""
	}
	return p.alertParams[kind]
}

func (p palette) alertPrefix(kind alertKind) string {
	return p.apply(p.sgr(p.alertParam(kind)), "│ ")
}

func (p palette) padSurfaceLine(line string, visualWidth, fullWidth int) string {
	if !p.hasSurface() {
		return line
	}
	rightPad := max(0, fullWidth-visualWidth)
	return p.baseOpen() + line + strings.Repeat(" ", rightPad) + sgrReset
}

func (p palette) emptyRow(width int) string {
	if !p.hasSurface() || width <= 0 {
		return ""
	}
	return p.baseOpen() + strings.Repeat(" ", width) + sgrReset
}

func addSGRParam(params []string, param string) []string {
	if slices.Contains(params, param) {
		return params
	}
	return append(params, param)
}

func (p palette) spanSGR(headingLevel int, st inlineStyle, hasDest bool) string {
	var params []string
	hasFG := false
	if headingLevel >= 1 && headingLevel <= 6 {
		params = append(params, p.headingParams[headingLevel-1]...)
		hasFG = true
	}
	if st&styleBold != 0 {
		params = addSGRParam(params, "1")
	}
	if st&styleItalic != 0 {
		params = addSGRParam(params, "3")
	}
	if st&styleStrike != 0 {
		params = addSGRParam(params, "9")
	}
	if st&styleCode != 0 {
		params = addSGRParam(params, p.codeParam)
		hasFG = true
	}
	if st&styleLink != 0 || hasDest {
		params = addSGRParam(params, "4")
		params = addSGRParam(params, p.linkParam)
		hasFG = true
	}
	if st&styleFootnote != 0 && !hasFG {
		params = addSGRParam(params, p.footnoteParam)
		hasFG = true
	}
	if p.hasSurface() && !hasFG {
		params = addSGRParam(params, p.fgParam)
	}
	if len(params) == 0 {
		return ""
	}
	return p.sgr(params...)
}
