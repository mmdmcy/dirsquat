# dirsquat

dirsquat shows how disk space is used: it scans a folder and draws the sizes as a treemap, in the style of WinDirStat. It is one Go program with the standard library only, and it serves its interface on the local machine, in the browser.


## Layout

- `main.go`: The command: flags, the listener on `127.0.0.1`, and opening the browser.
- `core/`: The scanner, the tree, the squarified treemap and the size formats. It has no UI.
- `ui/`: The local web server, the page (`ui/web/`, embedded in the binary), the colours, the reveal in the file manager, and free space.


## Status

| Check                              | Linux | macOS | Windows |
|------------------------------------|-------|-------|---------|
| `go vet ./...`                     | Y     | N     | N       |
| `go test ./...` (`core`, `ui`)     | Y     | N     | N       |

N: not run there. `main` has no tests of its own. The platform notes below say what differs by system.


## Build

It needs Go 1.26 or newer.

```sh
go build -trimpath -ldflags="-s -w" .
```

The result is `./dirsquat` on Linux and macOS, and `dirsquat.exe` on Windows. Copy the file anywhere; no install step is needed.

For another system, set `GOOS` and `GOARCH`:

```sh
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o dirsquat.exe .
```

Tests:

```sh
go vet ./... && go test ./...
```


## Use

```sh
dirsquat
```

dirsquat prints an address with a random token, such as `http://127.0.0.1:41893/?token=...`, and opens it in the default browser. `--no-browser` only prints the address.

In the page:

1. Type a path, or choose **Browse** to pick a folder or drive.
2. Choose **Scan**, or press Enter. **Cancel** stops the scan.
3. Hover a tile for its path and size. Click to select it; double-click a folder tile to zoom in.
4. Use the breadcrumbs, or right-click the map, to zoom out.
5. **Reveal in Files**, or right-click a row in the Contents list, opens the selection in the file manager.

**Quit** in the page ends dirsquat, and so does Ctrl+C in the terminal. When the page is closed, dirsquat waits 15 seconds for a reload and then ends. Without a request from the page for 3 minutes, it ends by itself.


## Security

The server accepts requests only from `127.0.0.1` or `localhost` with its own port, and only from a page that has the token. The token is set in an HttpOnly, SameSite=Strict cookie. Requests with another `Origin` are refused, and no CORS headers are sent.


## What it counts

- Sizes are logical file sizes, in powers of 1024 (KB, MB, GB).
- Symbolic links are never followed or counted.
- A file with several hard links counts its bytes once (Linux and macOS).
- Mount points are not entered (Linux and macOS).
- Folders that cannot be read, and names that are not valid UTF-8, are counted as errors and skipped.
- Sockets, pipes and device nodes are skipped.


## Platforms

| Platform | Notes |
|----------|-------|
| Linux | The main platform. Reveal uses the file manager's FileManager1 interface, or `xdg-open` on the folder. |
| Windows | Reveal uses `explorer /select,`. There is no mount-point or hard-link check. |
| macOS | Reveal uses `open -R`. Best effort. |


## How the scan works

The scan is a parallel walk of the directories, one work queue for every CPU core. It does not read the NTFS master file table.


## TODO

- An optional administrator fast path for Windows that reads the NTFS master file table.


## License

MIT, see [LICENSE](LICENSE).
