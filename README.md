# Tubarr

Self-hosted YouTube downloader. Register channels and playlists; Tubarr
periodically checks them with yt-dlp and downloads new videos into:

```
downloads/ChannelName/PlaylistName/01_Video Title.webm
```

Videos outside any registered playlist land in `ChannelName/Uploads/`.
A channel can be set to playlists-only mode to skip its uploads feed
entirely and download only its registered playlists.

Tubarr writes Jellyfin-friendly artwork alongside the media: channel
avatar and banner are saved as `poster.jpg`, `folder.jpg`, and
`fanart.jpg` in the channel folder, and each downloaded video gets a
`<video>-poster.<ext>` thumbnail next to its file, so a Jellyfin
library scan recognizes everything without extra metadata.

![Tubarr dashboard](docs/screenshot.png)

## Stack

- Go: gin (HTTP), viper (config), slog (logging), sqlx + SQLite/Postgres
- yt-dlp for enumeration and downloads
- React + Vite + Tailwind frontend, embedded in the Go binary
- Multi-stage Docker build

## Quick start (Docker)

```bash
docker build -t tubarr:latest .
docker run -d --name tubarr \
  -p 8080:8080 \
  -v ./data:/data \
  -v ./config:/config \
  -e TUBARR_AUTH_SESSION_SECRET=$(openssl rand -hex 32) \
  tubarr:latest
```

Open http://localhost:8080. The first account you register becomes the
admin. Set `TUBARR_AUTH_SESSION_SECRET` so sessions survive restarts.

See `docker-compose.example.yml` for a compose setup, including the
Postgres variant.

## Quick start (dev)

```bash
make dev-client   # Vite on :5173, proxies /api to :8080
make dev-server   # API + worker on :8080
```

Requires `yt-dlp` and `ffmpeg` on PATH (or set `ytdlp.path`).

## Configuration

Copy `config.example.yaml`; every key also works as a `TUBARR_`-prefixed
env var (dots become underscores), e.g. `TUBARR_WORKER_MAX_CONCURRENT=2`.

| Key | Default | Meaning |
|-----|---------|---------|
| `app.port` | 8080 | Listen port |
| `database.driver` | sqlite | `sqlite` or `postgres` |
| `database.dsn` | ./data/tubarr.db | File path or postgres URL |
| `downloads.dir` | ./downloads | Video root folder |
| `ytdlp.path` | yt-dlp | yt-dlp binary |
| `worker.max_concurrent` | 1 | Parallel downloads |
| `worker.default_check_interval` | 6h | Fallback check interval |
| `worker.poll_interval` | 30s | Scheduler tick |
| `worker.max_attempts` | 3 | Retries before marking failed |
| `auth.open_registration` | false | Open signup after bootstrap |
| `auth.session_ttl` | 168h | Session cookie lifetime |
| `auth.session_secret` | (random) | Session signing key |

## Usage

1. Register an account (first account is admin).
2. Add a channel (name + URL). Optionally set its check interval and
   format settings (max resolution, custom format selector, subtitles).
3. Add playlists under a channel (name + URL, same per-item settings).
4. "Download all" fetches everything not yet tracked; a date filter
   limits it to videos published on/after that date.
5. Watch progress in History; failed videos can be retried or deleted
   (deleting a video removes its file).

Each channel and playlist is checked on its own interval. New videos are
queued and downloaded by a worker pool.

## API

REST under `/api/v1`-style paths (no version prefix): `/api/auth/*`,
`/api/channels*`, `/api/playlists/*`, `/api/videos*`, `/api/jobs*`,
`/api/stats`. Session cookie auth. See `internal/api` for routes.

## Build

```bash
make build    # react-client/dist + tubarr binary
make test     # Go tests
make lint     # go vet + gofmt check
make docker   # container image
```

## Notes and limits

- SQLite is the default; set `database.driver=postgres` and a DSN to
  switch. Schema is portable (text UUID keys, no dialect-specific DDL).
- Deleting a channel or playlist removes DB rows; downloaded files stay
  on disk.
- First sync of a large channel queues its entire history. Use the
  date filter on the download trigger if you only want recent videos.
