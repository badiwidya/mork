package sanitize_test

import (
	"strings"
	"testing"

	"github.com/badiwidya/mork/internal/sanitize"
)

func TestTextStripsTerminalControls(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "csi color", input: "\x1b[31mred\x1b[0m", want: "red"},
		{name: "csi clear", input: "a\x1b[2Jb", want: "ab"},
		{name: "csi private", input: "a\x1b[c b", want: "a b"},
		{name: "osc bel", input: "a\x1b]52;c;YQ==\x07b", want: "ab"},
		{name: "osc st", input: "a\x1b]0;pwn\x1b\\b", want: "ab"},
		{name: "dcs tmux", input: "a\x1bPtmux;\x1b\x1b[31m\x1b\\b", want: "ab"},
		{name: "sos", input: "a\x1bXpayload\x1b\\b", want: "ab"},
		{name: "pm", input: "a\x1b^payload\x1b\\b", want: "ab"},
		{name: "apc", input: "a\x1b_Gpayload\x1b\\b", want: "ab"},
		{name: "two byte esc", input: "a\x1bcb", want: "ab"},
		{name: "esc charset", input: "a\x1b(0b", want: "ab"},
		{name: "esc save cursor", input: "a\x1b7b", want: "ab"},
		{name: "trailing lone esc", input: "ab\x1b", want: "ab"},
		{name: "unterminated osc", input: "ab\x1b]0;evil", want: "ab"},
		{name: "unterminated csi", input: "ab\x1b[31", want: "ab"},
		{name: "c1 csi", input: "a\u009b31mb", want: "ab"},
		{name: "c1 osc", input: "a\u009d0;x\u009cb", want: "ab"},
		{name: "c1 dcs", input: "a\u0090x\u009cb", want: "ab"},
		{name: "c1 other", input: "a\u0085b", want: "ab"},
		{name: "c0 controls", input: "a\x00\x07\x08\x0b\x0c\x0e\x0fb", want: "ab"},
		{name: "lone cr", input: "a\rb", want: "ab"},
		{name: "del", input: "a\x7fb", want: "ab"},
		{name: "invalid utf8", input: "a\xffb", want: "a\uFFFDb"},
		{name: "crlf", input: "a\r\nb", want: "a\nb"},
		{name: "lf preserved", input: "a\nb", want: "a\nb"},
		{name: "tab expanded", input: "a\tb", want: "a    b"},
		{name: "plain unicode", input: "héllo \u4e16\u754c \U0001F600", want: "héllo \u4e16\u754c \U0001F600"},
		{name: "empty", input: "", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := sanitize.Text(tt.input); got != tt.want {
				t.Errorf("Text(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestDiagnosticSingleLineSafe(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "newline to space", input: "a\nb", want: "a b"},
		{name: "crlf to single space", input: "a\r\nb", want: "a b"},
		{name: "lone cr to space", input: "a\rb", want: "a b"},
		{name: "tab to space", input: "a\tb", want: "a b"},
		{name: "bidi stripped", input: "a\u202eb\u2066c\u200ed\u061ce", want: "abcde"},
		{name: "esc stripped", input: "a\x1b[31mb", want: "ab"},
		{name: "c0 stripped", input: "a\x00\x07b", want: "ab"},
		{name: "path example", input: "bad\x1b]52;c;x\x07\nline2\r\t\u202e.pdf", want: "bad line2  .pdf"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := sanitize.Diagnostic(tt.input)
			if got != tt.want {
				t.Errorf("Diagnostic(%q) = %q, want %q", tt.input, got, tt.want)
			}
			if strings.ContainsAny(got, "\n\r\t\x1b\x07") {
				t.Errorf("Diagnostic(%q) = %q contains forbidden control", tt.input, got)
			}
		})
	}
}
