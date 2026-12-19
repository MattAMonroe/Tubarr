package ytdlp

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fakeBin writes a shell script that records its arguments one per line to
// $ARG_FILE, prints $STDOUT_TEXT to stdout and $STDERR_TEXT to stderr, and
// exits $EXIT_CODE. It stands in for the yt-dlp binary so argument
// construction can be tested end to end.
func fakeBin(t *testing.T, stdoutText string) (bin, argFile string) {
	t.Helper()
	dir := t.TempDir()
	bin = filepath.Join(dir, "yt-dlp")
	argFile = filepath.Join(dir, "args.txt")
	script := "#!/bin/sh\n" +
		"for a in \"$@\"; do printf '%s\\n' \"$a\" >> \"$ARG_FILE\"; done\n" +
		"printf '%s\\n' \"$STDOUT_TEXT\"\n" +
		"printf '%s\\n' \"$STDERR_TEXT\" >&2\n" +
		"exit ${EXIT_CODE:-0}\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARG_FILE", argFile)
	t.Setenv("STDOUT_TEXT", stdoutText)
	t.Setenv("STDERR_TEXT", "")
	return bin, argFile
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// recordedArgs reads back the argument file written by fakeBin.
func recordedArgs(t *testing.T, argFile string) []string {
	t.Helper()
	data, err := os.ReadFile(argFile)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.TrimSuffix(string(data), "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

func TestDownloadArgs(t *testing.T) {
	const url = "https://www.youtube.com/watch?v=abc"
	const out = "/data/downloads/Chan/Uploads/01_Title.%(ext)s"

	tests := []struct {
		name string
		opts FormatOptions
		url  string
		want []string
	}{
		{
			name: "defaults",
			opts: FormatOptions{},
			url:  url,
			want: []string{
				"-f", "bestvideo*+bestaudio/best",
				"--merge-output-format", "webm",
				"--no-playlist",
				"--newline",
				"-o", out,
				"--", url,
			},
		},
		{
			name: "height cap and subtitles",
			opts: FormatOptions{MaxHeight: 1080, Subtitles: true},
			url:  url,
			want: []string{
				"-f", "bestvideo[height<=1080]+bestaudio/best[height<=1080]",
				"--merge-output-format", "webm",
				"--no-playlist",
				"--newline",
				"-o", out,
				"--write-subs", "--sub-langs", "en.*",
				"--", url,
			},
		},
		{
			name: "explicit format overrides height cap",
			opts: FormatOptions{MaxHeight: 1080, Format: "bv*+ba"},
			url:  url,
			want: []string{
				"-f", "bv*+ba",
				"--merge-output-format", "webm",
				"--no-playlist",
				"--newline",
				"-o", out,
				"--", url,
			},
		},
		{
			name: "url starting with dash stays after terminator",
			opts: FormatOptions{},
			url:  "--evil-flag",
			want: []string{
				"-f", "bestvideo*+bestaudio/best",
				"--merge-output-format", "webm",
				"--no-playlist",
				"--newline",
				"-o", out,
				"--", "--evil-flag",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bin, argFile := fakeBin(t, "")
			c := New(bin, discardLogger())
			if err := c.Download(context.Background(), tt.url, out,
				tt.opts, nil); err != nil {
				t.Fatal(err)
			}
			got := recordedArgs(t, argFile)
			if !slices.Equal(got, tt.want) {
				t.Errorf("args:\n got %v\nwant %v", got, tt.want)
			}
		})
	}
}

func TestDownloadProgressParsing(t *testing.T) {
	bin, _ := fakeBin(t,
		"[download]   0.1% of  10.00MiB at  1.00MiB/s ETA 00:10\n"+
			"[download]  45.3% of  10.00MiB at  1.00MiB/s ETA 00:05\n"+
			"[download] 100.0% of  10.00MiB at  1.00MiB/s\n")
	c := New(bin, discardLogger())

	var got []int
	err := c.Download(context.Background(), "https://w/v", "/tmp/out.%(ext)s",
		FormatOptions{}, func(pct int) { got = append(got, pct) })
	if err != nil {
		t.Fatal(err)
	}
	// Decimal percentages must be truncated to whole percents, not dropped.
	if !slices.Equal(got, []int{0, 45, 100}) {
		t.Errorf("progress = %v, want [0 45 100]", got)
	}
}

func TestDownloadErrorSurfaced(t *testing.T) {
	bin, _ := fakeBin(t, "")
	t.Setenv("EXIT_CODE", "1")
	t.Setenv("STDERR_TEXT", "ERROR: unable to download: geo restriction")

	c := New(bin, discardLogger())
	err := c.Download(context.Background(), "https://w/v", "/tmp/o.%(ext)s",
		FormatOptions{}, nil)
	if err == nil {
		t.Fatal("expected error from failing binary")
	}
	if !strings.Contains(err.Error(), "geo restriction") {
		t.Errorf("error = %q, want it to carry the stderr tail", err)
	}
}

func TestFlatMetadataArgs(t *testing.T) {
	const url = "https://www.youtube.com/@chan/videos"
	bin, argFile := fakeBin(t, `{"title":"Chan","entries":[`+
		`{"id":"a","url":"https://w/a","title":"A"}]}`)
	c := New(bin, discardLogger())

	meta, err := c.FlatMetadata(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	if len(meta.Entries) != 1 || meta.Entries[0].ID != "a" {
		t.Fatalf("entries = %+v", meta.Entries)
	}
	want := []string{"-J", "--flat-playlist", "--no-warnings", "--", url}
	if got := recordedArgs(t, argFile); !slices.Equal(got, want) {
		t.Errorf("args:\n got %v\nwant %v", got, want)
	}
}

func TestVideoMetadataArgs(t *testing.T) {
	const url = "https://www.youtube.com/watch?v=abc"
	bin, argFile := fakeBin(t,
		`{"id":"abc","title":"T","upload_date":"20260115","duration":19}`)
	c := New(bin, discardLogger())

	meta, err := c.VideoMetadata(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	if meta.UploadDate != "20260115" {
		t.Errorf("upload_date = %q", meta.UploadDate)
	}
	want := []string{"-J", "--no-playlist", "--no-warnings", "--", url}
	if got := recordedArgs(t, argFile); !slices.Equal(got, want) {
		t.Errorf("args:\n got %v\nwant %v", got, want)
	}
}
