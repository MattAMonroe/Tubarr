package ytdlp

import (
	"strings"
	"testing"
)

func TestBuildFormat(t *testing.T) {
	tests := []struct {
		name string
		opts FormatOptions
		want string
	}{
		{
			name: "default best",
			opts: FormatOptions{},
			want: "bestvideo*+bestaudio/best",
		},
		{
			name: "height capped",
			opts: FormatOptions{MaxHeight: 1080},
			want: "bestvideo[height<=1080]+bestaudio/best[height<=1080]",
		},
		{
			name: "explicit override wins",
			opts: FormatOptions{MaxHeight: 1080, Format: "bv*[height<=720]+ba"},
			want: "bv*[height<=720]+ba",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := BuildFormat(tt.opts); got != tt.want {
				t.Errorf("BuildFormat() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSanitizeName(t *testing.T) {
	tests := []struct {
		name  string
		input string
		check func(t *testing.T, got string)
	}{
		{"plain", "My Channel", func(t *testing.T, got string) {
			if got != "My Channel" {
				t.Errorf("got %q", got)
			}
		}},
		{"traversal", "../../etc/passwd", func(t *testing.T, got string) {
			if strings.Contains(got, "/") || strings.Contains(got, "..") {
				t.Errorf("traversal survived: %q", got)
			}
		}},
		{"empty", "", func(t *testing.T, got string) {
			if got != "untitled" {
				t.Errorf("got %q, want untitled", got)
			}
		}},
		{"dots only", "...", func(t *testing.T, got string) {
			if got != "untitled" {
				t.Errorf("got %q, want untitled", got)
			}
		}},
		{"forbidden chars", `a:b*c?"<>|`, func(t *testing.T, got string) {
			for _, r := range `:*?"<>|` {
				if strings.ContainsRune(got, r) {
					t.Errorf("char %q survived in %q", r, got)
				}
			}
		}},
		{"control chars", "bad\x00name\x1b", func(t *testing.T, got string) {
			if strings.ContainsAny(got, "\x00\x1b") {
				t.Errorf("control chars survived: %q", got)
			}
		}},
		{"collapse spaces", "too   many    spaces", func(t *testing.T, got string) {
			if got != "too many spaces" {
				t.Errorf("got %q", got)
			}
		}},
		{"long truncation", strings.Repeat("x", 300), func(t *testing.T, got string) {
			if len([]rune(got)) > 120 {
				t.Errorf("length = %d, want <= 120", len([]rune(got)))
			}
		}},
		{"percent becomes dash", "100% done", func(t *testing.T, got string) {
			if got != "100- done" {
				t.Errorf("got %q, want %q", got, "100- done")
			}
		}},
		{"template expansion neutralized", "%(ext)s", func(t *testing.T, got string) {
			if strings.Contains(got, "%") {
				t.Errorf("percent survived in %q (yt-dlp template injection)", got)
			}
		}},
		{"surrounding spaces trimmed", "  Hello   World  ", func(t *testing.T, got string) {
			if got != "Hello World" {
				t.Errorf("got %q, want %q", got, "Hello World")
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.check(t, SanitizeName(tt.input))
		})
	}
}

func TestJoinUnder(t *testing.T) {
	root := "/data/downloads"
	tests := []struct {
		name    string
		elems   []string
		wantOK  bool
		wantAbs string
	}{
		{"inside", []string{"Channel", "Playlist", "01_x.webm"}, true,
			"/data/downloads/Channel/Playlist/01_x.webm"},
		{"traversal escape", []string{"../../etc/passwd"}, false, ""},
		{"equals root", []string{"."}, false, ""},
		{"parent", []string{".."}, false, ""},
		{"sibling prefix lookalike", []string{"../downloads_evil/x"}, false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := JoinUnder(root, tt.elems...)
			if ok != tt.wantOK {
				t.Errorf("ok = %v, want %v (got %q)", ok, tt.wantOK, got)
			}
			if tt.wantOK && got != tt.wantAbs {
				t.Errorf("got %q, want %q", got, tt.wantAbs)
			}
		})
	}
}
