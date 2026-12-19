package ytdlp

import (
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

const maxNameRunes = 120

// SanitizeName makes s safe for use as a single path component (channel,
// playlist, or file name). It strips separators, control characters, and
// characters problematic across platforms, and can never yield "..",
// "/", "%", or an empty string. Percent signs become "-" because names
// flow into yt-dlp output templates, where %(field)s would be expanded
// against remote metadata.
func SanitizeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' ||
			r == '"' || r == '<' || r == '>' || r == '|' || r == '%' ||
			unicode.IsControl(r):
			b.WriteRune('-')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	// Collapse dot runs so ".." can never survive (traversal guard).
	for strings.Contains(out, "..") {
		out = strings.ReplaceAll(out, "..", ".")
	}
	out = strings.Trim(out, " .")
	if runeLen(out) > maxNameRunes {
		runes := []rune(out)
		out = strings.Trim(string(runes[:maxNameRunes]), " .")
	}
	if out == "" {
		return "untitled"
	}
	return out
}

func runeLen(s string) int {
	n := 0
	for range s {
		n++
	}
	return n
}

// JoinUnder joins elems onto root and reports whether the result stays
// inside root (defense in depth against path traversal).
func JoinUnder(root string, elems ...string) (string, bool) {
	clean := filepath.Clean(root)
	joined := filepath.Clean(filepath.Join(append([]string{root}, elems...)...))
	if joined == clean {
		return joined, false
	}
	return joined, strings.HasPrefix(joined, clean+string(os.PathSeparator))
}
