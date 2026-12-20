// Package ytdlp wraps the yt-dlp CLI behind a small Go interface. This is
// the only place in the codebase that shells out to yt-dlp.
package ytdlp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"regexp"
	"strconv"
	"syscall"
	"time"
)

const metadataTimeout = 2 * time.Minute

// FormatOptions control how yt-dlp selects streams.
type FormatOptions struct {
	// MaxHeight caps video height in pixels; 0 means unlimited.
	MaxHeight int
	// Format overrides the computed format selector when non-empty.
	Format string
	// Subtitles writes English-sidecar subtitles when true.
	Subtitles bool
}

// FlatEntry is one entry from a flat playlist/channel listing.
type FlatEntry struct {
	ID    string `json:"id"`
	URL   string `json:"url"`
	Title string `json:"title"`
	// Type is yt-dlp's entry kind: "url" for individual videos,
	// "playlist" for nested playlists or channel tabs.
	Type string `json:"_type"`
}

// FlatMeta is the result of a cheap flat enumeration.
type FlatMeta struct {
	Title   string      `json:"title"`
	Entries []FlatEntry `json:"entries"`
}

// VideoMeta is full single-video metadata.
type VideoMeta struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	UploadDate string `json:"upload_date"` // YYYYMMDD, empty if unknown
	Duration   int    `json:"duration"`
	Channel    string `json:"channel"`
	// Thumbnails lists the video's thumbnail variants; the top-level
	// thumbnail URL is always also the first entry.
	Thumbnails []Thumbnail `json:"thumbnails"`
}

// Client runs the yt-dlp binary.
type Client struct {
	bin string
	log *slog.Logger
}

func New(bin string, log *slog.Logger) *Client {
	return &Client{bin: bin, log: log}
}

// FlatMetadata enumerates a channel or playlist cheaply with
// `yt-dlp -J --flat-playlist`. Entry order matches the source order.
func (c *Client) FlatMetadata(ctx context.Context, url string) (*FlatMeta, error) {
	ctx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()

	out, err := c.run(ctx, []string{"-J", "--flat-playlist", "--no-warnings",
		"--", url})
	if err != nil {
		return nil, fmt.Errorf("flat metadata %s: %w", url, err)
	}
	var meta FlatMeta
	if err := json.Unmarshal(out, &meta); err != nil {
		return nil, fmt.Errorf("decode flat metadata: %w", err)
	}
	if meta.Entries == nil {
		meta.Entries = []FlatEntry{}
	}
	return &meta, nil
}

// VideoMetadata fetches full metadata for a single video, including
// upload_date.
func (c *Client) VideoMetadata(ctx context.Context, url string) (*VideoMeta, error) {
	ctx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()

	out, err := c.run(ctx, []string{"-J", "--no-playlist", "--no-warnings",
		"--", url})
	if err != nil {
		return nil, fmt.Errorf("video metadata %s: %w", url, err)
	}
	var meta VideoMeta
	if err := json.Unmarshal(out, &meta); err != nil {
		return nil, fmt.Errorf("decode video metadata: %w", err)
	}
	return &meta, nil
}

// ChannelMetadata fetches the channel page for its artwork. The video
// list is not enumerated (--playlist-items 0), so this stays cheap.
func (c *Client) ChannelMetadata(ctx context.Context, url string) (*ChannelMeta, error) {
	ctx, cancel := context.WithTimeout(ctx, metadataTimeout)
	defer cancel()

	out, err := c.run(ctx, []string{"-J", "--playlist-items", "0",
		"--no-warnings", "--", url})
	if err != nil {
		return nil, fmt.Errorf("channel metadata %s: %w", url, err)
	}
	var meta ChannelMeta
	if err := json.Unmarshal(out, &meta); err != nil {
		return nil, fmt.Errorf("decode channel metadata: %w", err)
	}
	return &meta, nil
}

// FetchImage downloads an image URL; see the package-level FetchImage.
func (c *Client) FetchImage(ctx context.Context, url string) ([]byte, error) {
	return FetchImage(ctx, url)
}

var progressRe = regexp.MustCompile(`\[download\]\s+([0-9.]+)%`)

// DownloadError wraps a failed yt-dlp run. Error() carries the short
// truncated summary stored in videos.error; Log keeps the tool's full
// stderr so callers can persist it for the log view.
type DownloadError struct {
	Err error
	Log string
}

func (e *DownloadError) Error() string {
	return fmt.Sprintf("yt-dlp: %v: %s", e.Err, tailString(e.Log, 500))
}

func (e *DownloadError) Unwrap() error { return e.Err }

// Download fetches one video URL into outPath, a yt-dlp output template
// (e.g. "/data/downloads/Chan/PL/01_Title.%(ext)s"). onProgress, if set,
// receives whole percent values parsed from yt-dlp output.
func (c *Client) Download(ctx context.Context, url, outPath string,
	opts FormatOptions, onProgress func(pct int)) error {

	args := []string{
		"-f", BuildFormat(opts),
		"--merge-output-format", "webm",
		"--no-playlist",
		"--newline",
		"-o", outPath,
	}
	if opts.Subtitles {
		args = append(args, "--write-subs", "--sub-langs", "en.*")
	}
	// "--" terminates option parsing so the URL can never be read as a
	// yt-dlp flag.
	args = append(args, "--", url)

	cmd := exec.CommandContext(ctx, c.bin, args...)
	setProcGroup(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	c.log.Info("downloading", "url", url, "out", outPath)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start yt-dlp: %w", err)
	}

	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		line := scanner.Text()
		if onProgress == nil {
			continue
		}
		if m := progressRe.FindStringSubmatch(line); m != nil {
			// yt-dlp prints decimal percentages ("45.3%"); parse as float.
			if f, err := strconv.ParseFloat(m[1], 64); err == nil &&
				f >= 0 && f <= 100 {
				onProgress(int(f))
			}
		}
	}

	if err := cmd.Wait(); err != nil {
		return &DownloadError{Err: err, Log: stderr.String()}
	}
	return nil
}

// BuildFormat computes the yt-dlp format selector for the options.
func BuildFormat(opts FormatOptions) string {
	if opts.Format != "" {
		return opts.Format
	}
	if opts.MaxHeight > 0 {
		return fmt.Sprintf("bestvideo[height<=%d]+bestaudio/best[height<=%d]",
			opts.MaxHeight, opts.MaxHeight)
	}
	return "bestvideo*+bestaudio/best"
}

func (c *Client) run(ctx context.Context, args []string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, c.bin, args...)
	setProcGroup(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return nil, fmt.Errorf("%w: %s", err, tailString(stderr.String(), 500))
		}
		return nil, err
	}
	return stdout.Bytes(), nil
}

// setProcGroup puts the child in its own process group so cancellation can
// kill yt-dlp and its ffmpeg children together.
func setProcGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func tailString(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "..." + s[len(s)-n:]
}
