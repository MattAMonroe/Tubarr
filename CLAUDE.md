# CLAUDE.md

Guidance for AI agents working in this repository.

## Project

Tubarr: self-hosted YouTube downloader. Registers YouTube channels and
playlists, periodically checks for new videos with yt-dlp, and downloads them
to a mounted volume as `ChannelName/PlaylistName/Index_Name.webm`.

- Backend: Go (gin, viper, slog); SQLite default, Postgres optional
- Frontend: React + Vite + Tailwind in `react-client/`, embedded in the binary
- Delivery: multi-stage Docker build; configurable port; mountable volumes

Plans live in `docs/claude_plan/` (gitignored).

## Commands

Use Makefile targets, not raw commands:

- `make build` - build server binary with embedded frontend
- `make test` - Go tests, race detector on the worker package
- `make lint` - go vet, gofmt check, and golangci-lint (config in
  `.golangci.yml`; skipped when golangci-lint is not installed)
- `make dev` - backend plus Vite dev server
- `make docker` - build the container image

## Conventions

- Config via viper; `config.example.yaml` is the reference, env overrides
  supported with the `TUBARR_` prefix
- yt-dlp is invoked only through the `internal/ytdlp` interface; never shell
  out elsewhere
- Sanitize filenames before joining to the download directory (no traversal)
- Logging via slog only; no `fmt.Println` in server code
- UI style: constructivism base, Swiss grid; one border, radius, and shadow
  treatment app-wide (see plan for palette and tokens)
