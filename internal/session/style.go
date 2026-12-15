package session

import (
	"slices"
	"strings"
)

type inlineStyle uint8

const (
	stylePlain inlineStyle = 0
	styleBold  inlineStyle = 1 << iota
	styleItalic
	styleStrike
	styleCode
	styleLink
)

const (
	sgrReset    = "\x1b[0m"
	quotePrefix = "\x1b[2m│ \x1b[0m"
	ruleOpen    = "\x1b[2m"
)

const (
	listMarkerOpen    = "\x1b[2m"
	taskUncheckedText = "\x1b[2m[ ]\x1b[0m "
	taskCheckedText   = "\x1b[32m[x]\x1b[0m "
	taskBoxWidth      = 4 // terminal cells for "[ ] " or "[x] "
)

func headingSGRParams(level int) []string {
	level = min(6, max(1, level))
	switch level {
	case 1:
		return []string{"1", "4", "36"}
	case 2:
		return []string{"1", "34"}
	case 3:
		return []string{"1", "32"}
	case 4:
		return []string{"1", "33"}
	case 5:
		return []string{"1", "35"}
	default:
		return []string{"1", "2"}
	}
}

func addSGRParam(params []string, param string) []string {
	if slices.Contains(params, param) {
		return params
	}
	return append(params, param)
}

func spanSGR(headingLevel int, st inlineStyle, hasDest bool) string {
	var params []string
	if headingLevel >= 1 && headingLevel <= 6 {
		params = append(params, headingSGRParams(headingLevel)...)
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
		params = addSGRParam(params, "33")
	}
	if st&styleLink != 0 || hasDest {
		params = addSGRParam(params, "4")
		params = addSGRParam(params, "36")
	}
	if len(params) == 0 {
		return ""
	}
	return "\x1b[" + strings.Join(params, ";") + "m"
}

func applySGR(open, text string) string {
	if text == "" || open == "" {
		return text
	}
	return open + text + sgrReset
}
