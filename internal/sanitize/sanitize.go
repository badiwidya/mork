package sanitize

import (
	"strings"
	"unicode/utf8"
)

// Text returns input safe to render as document text in a terminal.
func Text(input string) string {
	return sanitize(input, false)
}

// Diagnostic returns input safe to emit on a single stderr line.
func Diagnostic(input string) string {
	return sanitize(input, true)
}

type sanitizer struct {
	b          strings.Builder
	singleLine bool
}

func sanitize(input string, singleLine bool) string {
	in := strings.ToValidUTF8(input, "\uFFFD")

	s := &sanitizer{singleLine: singleLine}
	s.b.Grow(len(in))

	for i := 0; i < len(in); {
		c := in[i]
		if c == 0x1b {
			i = skipEscapeSequence(in, i)
			continue
		}
		if c < 0x80 {
			i = s.writeASCII(in, i)
			continue
		}
		i = s.writeRune(in, i)
	}
	return s.b.String()
}

func (s *sanitizer) writeASCII(in string, i int) int {
	switch in[i] {
	case '\r':
		return s.writeCR(in, i)
	case '\n':
		s.writeNewline()
		return i + 1
	case '\t':
		s.writeTab()
		return i + 1
	default:
		if in[i] >= 0x20 && in[i] != 0x7f {
			s.b.WriteByte(in[i])
		}
		return i + 1
	}
}

func (s *sanitizer) writeCR(in string, i int) int {
	if i+1 < len(in) && in[i+1] == '\n' {
		s.writeNewline()
		return i + 2
	}
	if s.singleLine {
		s.b.WriteByte(' ')
	}
	return i + 1
}

func (s *sanitizer) writeNewline() {
	if s.singleLine {
		s.b.WriteByte(' ')
		return
	}
	s.b.WriteByte('\n')
}

func (s *sanitizer) writeTab() {
	if s.singleLine {
		s.b.WriteByte(' ')
		return
	}
	s.b.WriteString("    ")
}

func (s *sanitizer) writeRune(in string, i int) int {
	r, size := utf8.DecodeRuneInString(in[i:])
	if r >= 0x80 && r <= 0x9f {
		return skipC1Sequence(in, i, size, r)
	}
	if s.singleLine && isBidiControl(r) {
		return i + size
	}
	s.b.WriteString(in[i : i+size])
	return i + size
}

func isBidiControl(r rune) bool {
	return r == 0x200E || r == 0x200F || r == 0x061C ||
		(r >= 0x202A && r <= 0x202E) ||
		(r >= 0x2066 && r <= 0x2069)
}

func skipEscapeSequence(in string, i int) int {
	if i+1 >= len(in) {
		return len(in)
	}
	switch in[i+1] {
	case '[':
		return skipCSI(in, i+2)
	case ']', 'P', 'X', '^', '_':
		return skipStringSequence(in, i+2)
	default:
		return skipSimpleEscape(in, i+1)
	}
}

func skipSimpleEscape(in string, i int) int {
	j := i
	for j < len(in) && in[j] >= 0x20 && in[j] <= 0x2f {
		j++
	}
	if j < len(in) && in[j] >= 0x30 && in[j] <= 0x7e {
		return j + 1
	}
	return j
}

func skipCSI(in string, i int) int {
	j := i
	for j < len(in) && in[j] >= 0x30 && in[j] <= 0x3f {
		j++
	}
	for j < len(in) && in[j] >= 0x20 && in[j] <= 0x2f {
		j++
	}
	if j < len(in) && in[j] >= 0x40 && in[j] <= 0x7e {
		j++
	}
	return j
}

func skipStringSequence(in string, i int) int {
	for j := i; j < len(in); {
		switch {
		case in[j] == 0x07:
			return j + 1
		case in[j] == 0x1b && j+1 < len(in) && in[j+1] == '\\':
			return j + 2
		case in[j] == 0xc2 && j+1 < len(in) && in[j+1] == 0x9c:
			return j + 2
		default:
			j++
		}
	}
	return len(in)
}

func skipC1Sequence(in string, i, size int, r rune) int {
	after := i + size
	switch r {
	case 0x9B:
		return skipCSI(in, after)
	case 0x9D, 0x90, 0x98, 0x9E, 0x9F:
		return skipStringSequence(in, after)
	default:
		return after
	}
}
