package model

// User is an account that can own channels and playlists.
type User struct {
	ID           string `json:"id" db:"id"`
	Username     string `json:"username" db:"username"`
	PasswordHash string `json:"-" db:"password_hash"`
	Role         string `json:"role" db:"role"`
	CreatedAt    string `json:"created_at" db:"created_at"`
}

const (
	RoleAdmin = "admin"
	RoleUser  = "user"
)

// Channel is a registered YouTube channel tracked for new videos.
type Channel struct {
	ID                   string `json:"id" db:"id"`
	Name                 string `json:"name" db:"name"`
	URL                  string `json:"url" db:"url"`
	OwnerID              string `json:"owner_id" db:"owner_id"`
	CheckIntervalSeconds int    `json:"check_interval_seconds" db:"check_interval_seconds"`
	MaxHeight            int    `json:"max_height" db:"max_height"`
	Format               string `json:"format" db:"format"`
	Subtitles            bool   `json:"subtitles" db:"subtitles"`
	// DateAfter, when set (YYYY-MM-DD), is the earliest publication date
	// checks will queue; empty means no limit.
	DateAfter string `json:"date_after" db:"date_after"`
	// PlaylistsOnly skips the channel's uploads feed; only registered
	// playlists are synced and downloaded.
	PlaylistsOnly bool    `json:"playlists_only" db:"playlists_only"`
	LastCheckedAt *string `json:"last_checked_at" db:"last_checked_at"`
	CreatedAt     string  `json:"created_at" db:"created_at"`
}

// Playlist is a registered playlist belonging to a channel.
type Playlist struct {
	ID                   string  `json:"id" db:"id"`
	ChannelID            string  `json:"channel_id" db:"channel_id"`
	Name                 string  `json:"name" db:"name"`
	URL                  string  `json:"url" db:"url"`
	OwnerID              string  `json:"owner_id" db:"owner_id"`
	CheckIntervalSeconds int     `json:"check_interval_seconds" db:"check_interval_seconds"`
	MaxHeight            int     `json:"max_height" db:"max_height"`
	Format               string  `json:"format" db:"format"`
	Subtitles            bool    `json:"subtitles" db:"subtitles"`
	LastCheckedAt        *string `json:"last_checked_at" db:"last_checked_at"`
	CreatedAt            string  `json:"created_at" db:"created_at"`
}

// Video is a single tracked video. Status transitions:
// queued -> downloading -> done | failed. Failed videos with attempts left
// return to queued. playlist_id NULL means the channel "Uploads" folder.
type Video struct {
	ID         string  `json:"id" db:"id"`
	ChannelID  string  `json:"channel_id" db:"channel_id"`
	PlaylistID *string `json:"playlist_id" db:"playlist_id"`
	YtID       string  `json:"yt_id" db:"yt_id"`
	Title      string  `json:"title" db:"title"`
	Position   int     `json:"position" db:"position"`
	Priority   int     `json:"priority" db:"priority"`
	FilePath   string  `json:"file_path" db:"file_path"`
	Status     string  `json:"status" db:"status"`
	Progress   int     `json:"progress" db:"progress"`
	Attempts   int     `json:"attempts" db:"attempts"`
	Error      string  `json:"error" db:"error"`
	// ErrorLog is the full yt-dlp stderr for the latest failure. Only
	// loaded by the per-video log endpoint, never in list queries.
	ErrorLog     string  `json:"error_log,omitempty" db:"error_log"`
	PublishedAt  string  `json:"published_at" db:"published_at"`
	DownloadedAt *string `json:"downloaded_at" db:"downloaded_at"`
	CreatedAt    string  `json:"created_at" db:"created_at"`

	// Joined for display; not columns on videos.
	ChannelName  string `json:"channel_name,omitempty" db:"channel_name"`
	PlaylistName string `json:"playlist_name,omitempty" db:"playlist_name"`
}

const (
	StatusQueued      = "queued"
	StatusDownloading = "downloading"
	StatusDone        = "done"
	StatusFailed      = "failed"
)

// UploadsFolder is the pseudo-playlist folder for channel videos that
// belong to no registered playlist.
const UploadsFolder = "Uploads"

// DownloadJob is one tracked run: a periodic check or a manual download
// trigger.
type DownloadJob struct {
	ID     string `json:"id" db:"id"`
	Kind   string `json:"kind" db:"kind"`
	RefID  string `json:"ref_id" db:"ref_id"`
	Status string `json:"status" db:"status"`
	// Progress is 0-100, or -1 while indeterminate (listing fetch).
	Progress   int     `json:"progress" db:"progress"`
	Detail     string  `json:"detail" db:"detail"`
	StartedAt  string  `json:"started_at" db:"started_at"`
	FinishedAt *string `json:"finished_at" db:"finished_at"`
	Error      string  `json:"error" db:"error"`
}

const (
	JobRunning = "running"
	JobDone    = "done"
	JobFailed  = "failed"
)

const (
	JobKindCheck            = "check"
	JobKindChannelDownload  = "channel_download"
	JobKindPlaylistDownload = "playlist_download"
)

// JobLog is a line of progress detail attached to a job.
type JobLog struct {
	ID      string `json:"id" db:"id"`
	JobID   string `json:"job_id" db:"job_id"`
	Level   string `json:"level" db:"level"`
	Message string `json:"message" db:"message"`
	TS      string `json:"ts" db:"ts"`
}
