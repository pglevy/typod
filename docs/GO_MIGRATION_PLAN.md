# Plan: Typod backend in Go

Status: **live at https://typod.vercel.app since 2026-12-24.**

> **Changed on 2026-12-24: Vercel instead of Fly.io.** The GroceryGetter Go spike already runs on
> Vercel, and the account and CLI are set up. The rest of this document is the original Fly.io plan.
> What differs in the code:
>
> - **No scheduler.** A Vercel server doesn't run between requests. Data expires at 5 PM ET, and the
>   first request after that fetches the feeds again. All 8 feeds take about 0.6 seconds.
> - **Nothing is written to disk.** Data is kept in memory, and Vercel's CDN caches responses. A new
>   instance fetches the feeds again. This settles the open question about where last good data lives:
>   in memory, plus the CDN's copy for up to a day if the feeds can't be fetched.
> - **Artwork is converted when it is first requested**, not during the refresh.
> - **No Dockerfile, `fly.toml` or deploy workflow.** `vercel.json` has the build command, which also
>   runs the tests.
> - **No sample data in `public/data/`.** The Vite dev server passes `/data` on to the Go server.
>
> Phase results: `gen2brain/vpx` works for WebP (pure Go, sizes close to `sharp`'s). Compared with the
> TypeScript script on the real feeds, all 74 episodes matched in the same order; the only differences
> were trailing whitespace and entities such as `&#038;`, which Go decodes and the old script didn't.
>
> Remaining: delete the Deno Deploy app (phase 7), and connect the GitHub repo to the Vercel project so
> that pushes deploy. So far it has been deployed with `vercel deploy --prod`.
>
> Known issue: Vercel may start a separate instance for each simultaneous request, and each new instance
> fetches every feed. When no artwork is in the CDN cache, one page load fetches all the feeds about
> once per podcast.

This is also the first Go project; the GroceryGetter migration (see that repo's
`docs/GO_MIGRATION_PLAN.md`) reuses the setup and deploy pipeline learned here.

## Where things stand

- Typod is a Vite/TypeScript frontend (about 300 lines in `src/`) plus a build-time script
  (`scripts/fetch-feeds.ts`, about 280 lines) that fetches the gist, fetches RSS feeds, downloads
  artwork, converts it to WebP with `sharp`, and writes `public/data/episodes.json`.
- It used to deploy to GitHub Pages via a daily GitHub Action. That workflow is **disabled** and Pages
  returns 404. A partial Deno Deploy copy at `typod.pglevy.deno.net` is stale (frozen Sept 6 build).
  There is currently no live, updating deployment.
- Decision: **not** returning to GitHub Pages and **not** finishing the Deno Deploy move.

## Goal

A single Go binary on Fly.io that serves the existing frontend and refreshes the episode data itself
on a schedule. No CI cron, no build-time data generation.

## Architecture

- **Go binary** embeds the built frontend (`//go:embed dist`) and serves it.
- **Refresher** (goroutine) runs on startup and then on a schedule (default daily at 5 PM ET, as today):
  fetch the gist, fetch feeds concurrently, resize/convert artwork, build `episodes.json`.
- **Data lives at runtime, not in the build.** Output is written to a temp directory and swapped in
  atomically, then served under `/data/` (same URLs the frontend already uses:
  `data/episodes.json`, `data/artwork/<slug>-96.webp`). If a refresh fails, keep serving the last good data.
- **No database.** Everything is regenerable from the gist. Playback position stays in the browser's
  `localStorage`, as today.
- **Frontend stays TypeScript.** Only `fetch-feeds.ts` and `server.ts` are replaced. Sample data in
  `public/data/` stays for `vite` dev.

## Go replacements for the TS pieces

| Today (TS/Deno) | Go |
|---|---|
| `fetch` + `AbortController` timeout | `net/http` client with `context` timeouts |
| `fast-xml-parser` | `encoding/xml` with struct tags (standard library) |
| Sequential feed loop | Goroutines with a small concurrency limit (`errgroup`) |
| `sharp(...).resize().webp()` | `golang.org/x/image/draw` to resize + a pure-Go WebP encoder (see below) |
| `Deno.serve` + `serveDir` | `net/http` file server over the embedded filesystem |
| GitHub Actions cron | In-process scheduler (`time.Ticker` or next-5PM calculation) |
| `deno test` | `go test` (table-driven tests; port the existing cases) |

## WebP encoding

Go's standard library cannot encode WebP. Candidate: **`github.com/gen2brain/vpx`**. Its README
(as read on 2026-10-11) says it is a pure-Go port of libwebp, with no cgo, supporting lossy and lossless
WebP encoding via `webp.Encode(w, img, webp.EncodeOptions{Quality: ...})`, plus VP8 video. It has
assembly fast paths with a `-tags noasm` pure-Go fallback. Its sibling `github.com/gen2brain/webp`
(libwebp compiled to WASM, transpiled to Go) is the backup. If neither behaves, fall back to PNG/JPEG
via stdlib at 48px/96px, where the size difference is small.

This is based on the READMEs only; phase 1 verifies it for real before we commit to it.

## Phases

0. **Setup**: install Go (latest stable from go.dev/dl), confirm `go version`, set up `gopls` in Zed.
   `go mod init github.com/pglevy/typod`. Learn the layout: `main.go`, `internal/` packages, `go test`.
1. **WebP spike** (small throwaway program): download one real podcast image, resize to 48 and 96,
   encode with `gen2brain/vpx`. Compare file size and look against current `sharp` output. Confirm
   `CGO_ENABLED=0 go build` works, check binary size, and check it builds inside Docker. If it fails,
   try `gen2brain/webp`, then PNG/JPEG.
2. **Parsing port**: structs with XML tags for RSS (title, `itunes:image`, `itunes:duration`, enclosure,
   guid fallback rules), `toSlug`, `parseDuration`, `mergeAndSort`, and the 10-episode cap. Port
   `scripts/__tests__/fetch-feeds.test.ts` to Go tests. Golden check: run Go and TS against the same
   feed list and diff `episodes.json`.
3. **Fetch pipeline**: gist fetch, concurrent feed and artwork fetch with timeouts and the `Typod/1.0`
   User-Agent, artwork fallback to the remote URL on failure (current behavior), atomic publish of the
   output directory, last-good retention on failure.
4. **Server**: embed `dist`, serve `/data/`, `/healthz`, caching headers for artwork, scheduler,
   graceful shutdown, logging. The machine is allowed to sleep (Fly auto-stop), so also refresh on wake
   when the data is stale (older than the last scheduled 5 PM ET refresh time), serving the last
   good data meanwhile if a refresh is slow.
5. **Frontend tidy (Deno -> Node)**: keep `base: '/'` in `vite.config.ts` (already set by `b055940`).
   Add a `package.json` with npm scripts for `dev`, `build` (Vite only, no `deno check`), and `test`
   (Vitest); move dependencies (`vite`, `vitest`, `jsdom`, `typescript`) over from the `deno.json`
   imports; add a lockfile. Remove `deno.json`. Keep the Vitest state tests.
6. **Deploy to Fly.io**: multi-stage Dockerfile (Node frontend build stage, Go build stage, minimal
   runtime image), `fly.toml` (auto-stop enabled), `fly secrets set FEED_GIST_URL=...`, health check,
   first deploy by hand. Use the default `*.fly.dev` URL for now. Then a small GitHub Actions workflow
   running `flyctl deploy` on push (needs a Fly deploy token as a repo secret).
7. **Cleanup**: remove `scripts/fetch-feeds.ts`, its Deno tests, `server.ts`, `sharp`,
   `fast-xml-parser`, the old `build.yml` Pages workflow (currently disabled), and the Deno config
   (`deno.json`, Deno entries in `.zed/` if any). Delete the Deno Deploy app (done in the Deno
   dashboard). Update the README to match the new setup, as part of the work rather than before.

## Risks

- **WebP output differs slightly** from `sharp` (resampling, compression). Acceptable if it looks fine
  at 48/96 px; the spike checks this.
- **Feed quirks**: real feeds vary (missing guid, odd dates, namespaces). The golden comparison against
  the current output is the safety net. Note that `new Date(String(pubDate))` in JS accepts formats that
  Go's `time.Parse` will not without trying several layouts.
- **Frontend build tooling**: Vite needs Node at build time (Docker build stage only; no Node in the
  runtime image). Moving off Deno means recreating the dependency list in `package.json`.
- **Cold starts**: a sleeping Fly machine takes a moment to wake, and the first request after a long
  idle may trigger a refresh. The last good data must be available immediately; persist it so a wake
  doesn't start from nothing (decide in phase 4: a small Fly volume vs. regenerating on boot).
- **Gap in service**: there is no live site until phase 6. Accepted for now.

## Decisions

- [x] Machine **sleeps** (Fly auto-stop); refresh on wake when stale.
- [x] README is updated as part of the implementation work, not before.
- [x] Frontend build uses **Node + npm**. Deno is dropped entirely.
- [x] Custom domain deferred; use `*.fly.dev` for now.
- [x] Keep the **5 PM ET** daily refresh.

## Still to settle during implementation

- Where the last good data lives across sleeps: a small Fly volume or regenerate on boot (phase 4).
