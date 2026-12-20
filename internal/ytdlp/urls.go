package ytdlp

import (
	"net/url"
	"path"
	"strings"
)

// ChannelFeedURL normalizes a YouTube channel URL to its Videos tab.
// A bare channel root (https://www.youtube.com/@chan, /channel/UC...,
// /user/name, /c/name) makes `yt-dlp --flat-playlist` enumerate the
// channel's tabs instead of individual videos, with the channel ID as
// the entry ID. URLs that already address a tab are returned unchanged.
func ChannelFeedURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	switch strings.ToLower(u.Host) {
	case "youtube.com", "www.youtube.com", "m.youtube.com":
	default:
		return raw
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	switch {
	case len(parts) == 1 && strings.HasPrefix(parts[0], "@"):
		u.Path = path.Join(u.Path, "videos")
	case len(parts) == 2:
		switch parts[0] {
		case "channel", "user", "c":
			u.Path = path.Join(u.Path, "videos")
		}
	}
	return u.String()
}
