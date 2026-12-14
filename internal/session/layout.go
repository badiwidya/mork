package session

// layout is the width-dependent view: logical lines wrapped to a width.
type layout struct {
	width int
	lines []string
}

func buildLayout(doc document, width int) layout {
	if width <= 0 || len(doc.lines) == 0 {
		return layout{width: width}
	}

	lay := layout{width: width}
	for _, line := range doc.lines {
		lay.lines = append(lay.lines, wrapLine(line, width)...)
	}
	return lay
}

func wrapLine(line string, width int) []string {
	if line == "" {
		return []string{""}
	}

	runes := []rune(line)
	var chunks []string
	for i := 0; i < len(runes); i += width {
		end := min(i+width, len(runes))
		chunks = append(chunks, string(runes[i:end]))
	}
	return chunks
}
