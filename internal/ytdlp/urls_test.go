package ytdlp

import "testing"

func TestChannelFeedURL(t *testing.T) {
	cases := []struct{ in, want string }{
		// Channel roots get the Videos tab appended.
		{"https://www.youtube.com/@NileRed", "https://www.youtube.com/@NileRed/videos"},
		{"https://www.youtube.com/@NileRed/", "https://www.youtube.com/@NileRed/videos"},
		{"https://m.youtube.com/@NileRed", "https://m.youtube.com/@NileRed/videos"},
		{"https://youtube.com/channel/UCabc123", "https://youtube.com/channel/UCabc123/videos"},
		{"https://www.youtube.com/user/someuser", "https://www.youtube.com/user/someuser/videos"},
		{"https://www.youtube.com/c/somechannel", "https://www.youtube.com/c/somechannel/videos"},
		// Existing tabs are untouched.
		{"https://www.youtube.com/@NileRed/videos", "https://www.youtube.com/@NileRed/videos"},
		{"https://www.youtube.com/@NileRed/shorts", "https://www.youtube.com/@NileRed/shorts"},
		{"https://www.youtube.com/channel/UCabc/streams", "https://www.youtube.com/channel/UCabc/streams"},
		// Playlists and other URLs pass through.
		{"https://www.youtube.com/playlist?list=PL123", "https://www.youtube.com/playlist?list=PL123"},
		{"https://www.youtube.com/watch?v=abc", "https://www.youtube.com/watch?v=abc"},
		{"https://example.com/@chan", "https://example.com/@chan"},
		{"", ""},
		{"://bad", "://bad"},
	}
	for _, c := range cases {
		if got := ChannelFeedURL(c.in); got != c.want {
			t.Errorf("ChannelFeedURL(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
