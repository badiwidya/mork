package session

import (
	"strings"

	"github.com/badiwidya/mdr/internal/sanitize"
)

// document is the width-independent content: logical lines before wrapping.
type document struct {
	lines []string
}

func parseDocument(content []byte) document {
	clean := sanitize.Text(string(content))
	if clean == "" {
		return document{}
	}
	return document{lines: strings.Split(strings.TrimSuffix(clean, "\n"), "\n")}
}
