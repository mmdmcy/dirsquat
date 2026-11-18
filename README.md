# dirsquat

Fast, lightweight disk space visualizer: a portable WinDirStat-style treemap you build yourself. No installer, no telemetry, no bundled junk.

- **Parallel scanner** (a work queue over every CPU core)
- **Live progress** while scanning
- **Squarified treemap** coloured by file extension
- **Zoom** into folders (double-click or breadcrumbs; right-click zooms out)
- **Reveal in Files** opens the selection in Explorer, Finder or your Linux file manager
- One static binary written in Go with the standard library only, for Windows, Linux and macOS

## A browser tab instead of a window

dirsquat serves its interface on `127.0.0.1`, on a free port, and opens it in your default browser. There is no GUI toolkit to install and nothing to compile but Go.

```
$ dirsquat
dirsquat: http://127.0.0.1:41893/?token=…
```

- `--no-browser` prints the address without opening a browser; open it yourself.
- **Quit** in the page ends dirsquat. Closing the tab ends it too: the page says goodbye when it closes (dirsquat then waits 15 seconds for a reload), and without any request from the page for 3 minutes it ends by itself. Ctrl+C in the terminal also ends it.

**Security.** Only this machine can reach the server, and only a page that knows the random token it printed: the token goes from the address into an HttpOnly, SameSite=Strict cookie. Requests with another `Host` than `127.0.0.1:PORT` or `localhost:PORT`, or with any other `Origin`, are refused, and no CORS headers are sent, so other sites open in the same browser can neither read nor drive it.

## Build

Requires [Go](https://go.dev/dl/) 1.26 or newer. No other dependencies.

```bash
git clone https://github.com/mmdmcy/dirsquat.git
cd dirsquat
go build -trimpath -ldflags="-s -w" .
```

| Platform | Binary |
|---|---|
| Linux / macOS | `./dirsquat` |
| Windows | `.\dirsquat.exe` |

Copy that file anywhere and run it; no install step. To build for another system, set `GOOS` and `GOARCH`, for example:

```bash
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dirsquat.exe .
CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build -trimpath -ldflags="-s -w" .
```

Tests: `go vet ./... && go test ./...`.

## Usage

1. Run `dirsquat`; the page opens in your browser
2. Type a path, or **Browse…** to pick a folder or drive
3. Click **Scan** (or press Enter; **Cancel** stops it)
4. Hover tiles for path and size; click to select; double-click a folder tile to zoom in
5. Use the breadcrumbs or right-click the map to zoom out
6. **Reveal in Files** (or right-click a row in the Contents list) opens the selection in your file manager

## What it counts

- Sizes are logical file sizes, shown in powers of 1024 (KB, MB, GB).
- Symbolic links are never followed nor counted, so link loops are harmless.
- A file with several hard links counts its bytes once (Linux and macOS).
- Folders on another filesystem (mount points) are not entered (Linux and macOS).
- Folders that cannot be read, and names that are not valid UTF-8, are counted as errors and skipped.
- Sockets, pipes and device nodes are skipped.

## Platforms

| Platform | Status |
|---|---|
| Linux | main platform; reveal through the file manager's FileManager1 interface, else `xdg-open` on the folder |
| Windows | supported; reveal through `explorer /select,`; no mount-point or hard-link check |
| macOS | best effort; reveal through `open -R` |

## Project layout

```
main.go     the command: flags, the listener, the browser
core/       scanner, arena tree, squarified treemap, size formats (no UI)
ui/         the local web server, the page (ui/web, embedded), colours, reveal, free space
```

## Performance notes

The scan is a parallel directory walk (not the NTFS MFT). That is already far faster than classic WinDirStat on SSDs; an optional admin MFT fast path on Windows is left for later.

## License

MIT
