package ytdlp

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Thumbnail is one image variant reported by yt-dlp. Width and Height
// are 0 for the uncropped variants, which carry no dimensions.
type Thumbnail struct {
	ID     string `json:"id"`
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// ChannelMeta is the artwork subset of a channel page fetch.
type ChannelMeta struct {
	Thumbnails []Thumbnail `json:"thumbnails"`
}

// AvatarURL picks the channel avatar: the uncropped variant when
// present, else the largest square thumbnail.
func (m *ChannelMeta) AvatarURL() string {
	if m == nil {
		return ""
	}
	for _, t := range m.Thumbnails {
		if t.ID == "avatar_uncropped" {
			return t.URL
		}
	}
	best, bestArea := "", 0
	for _, t := range m.Thumbnails {
		if t.Width > 0 && t.Width == t.Height && t.Width*t.Height > bestArea {
			best, bestArea = t.URL, t.Width*t.Height
		}
	}
	return best
}

// BannerURL picks the channel banner: the uncropped variant when
// present, else the widest thumbnail.
func (m *ChannelMeta) BannerURL() string {
	if m == nil {
		return ""
	}
	for _, t := range m.Thumbnails {
		if t.ID == "banner_uncropped" {
			return t.URL
		}
	}
	best, bestWidth := "", 0
	for _, t := range m.Thumbnails {
		if t.Width > bestWidth {
			best, bestWidth = t.URL, t.Width
		}
	}
	return best
}

// PickVideoThumbnail chooses the best video thumbnail URL, preferring
// the named YouTube variants from high to low resolution, then the
// largest thumbnail with known dimensions.
func PickVideoThumbnail(thumbs []Thumbnail) string {
	for _, name := range []string{"maxresdefault", "sddefault", "hqdefault"} {
		for _, t := range thumbs {
			if strings.Contains(t.URL, name) {
				return t.URL
			}
		}
	}
	best, bestArea := "", 0
	for _, t := range thumbs {
		if t.Width*t.Height > bestArea {
			best, bestArea = t.URL, t.Width*t.Height
		}
	}
	return best
}

const (
	imageFetchTimeout = 60 * time.Second
	maxImageBytes     = 16 << 20 // 16 MiB
)

// FetchImage downloads an image over plain HTTP. yt-dlp only reports
// the URLs; the bytes come straight from the CDN.
func FetchImage(ctx context.Context, url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, imageFetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch image %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch image %s: %s", url, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxImageBytes {
		return nil, fmt.Errorf("image %s exceeds %d bytes", url, maxImageBytes)
	}
	return data, nil
}
