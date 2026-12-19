# LAN Share

A small, standalone HTTP file-sharing app for Linux. Send files between computers and phones on the same local network without accounts, cloud storage, or a separate runtime.

## Quick start

Download the binary for your architecture from [GitHub Releases](https://github.com/mhosseinab/lan-share/releases). On Ubuntu, allow execution once (Properties → Permissions → Allow executing file as program, or the command below). Double-click it to open the browser, or launch it from a terminal.

```sh
chmod +x lan-share-linux-amd64
./lan-share-linux-amd64
```

Click **Share link** to open a modal containing your local IPv4 addresses. Copy one to another device on the same network. Drop files to upload or click Download. Files are stored in `~/LANShare` by default and remain there after shutdown. The host can open the shared folder or stop the server. Terminal users can press Ctrl+C.

## Configuration

```sh
./lan-share-linux-amd64 --port 8080 --token my-secret --dir "$HOME/Transfer"
```

| Flag | Default | Description |
| --- | --- | --- |
| `--port` | `0` | OS-assigned port; explicit ports must be 1024–65535 |
| `--token` | empty | Optional URL-safe token (1–128 letters, digits, underscores or hyphens) |
| `--dir` | `~/LANShare` | Shared directory (created if missing) |
| `--bind` | `0.0.0.0` | IPv4 address to bind to; use a specific LAN address to restrict interfaces |
| `--read-only` | false | Allow downloads but disable uploads |
| `--max-upload-gib` | `32` | Maximum total multipart request size, including overhead, in GiB (1–1024) |
| `--no-browser` | false | Do not automatically open the browser |
| `--version` | | Print version and exit |
| `--help` | | Show usage |

A token changes the link to `http://192.168.1.10:8080/s/my-secret/` (example address). The token is not generated automatically. Without a token, local network peers can access files directly. The token must be present for all file and asset routes. Use a long random token if enabling protection; tokens passed in arguments may be visible in the process list and shell history.

```sh
# Fixed port, download-only, no browser
./lan-share-linux-amd64 --port 8080 --read-only --no-browser
# Share a single interface (replace with your own IP)
./lan-share-linux-amd64 --bind 192.168.1.10
# Local computer only
./lan-share-linux-amd64 --bind 127.0.0.1
```

## Security and limitations

- HTTP is **unencrypted**. Do not expose the server to the public internet or forward its port. Use trusted networks only.
- Clients are limited to loopback or IPv4 subnets of eligible interfaces discovered at startup, including VPNs/virtual interfaces if present. Use `--bind` to narrow access. Restart after changing networks. Host validation and a required custom header on POST requests mitigate DNS rebinding and cross-site browser requests; they are not authentication.
- Optional URL token is a bearer secret, not an account system. Anyone with the link on an allowed network can use it. It is not protected from network sniffing.
- Only regular non-hidden files directly in the shared folder are listed or downloaded. Symlinks and path traversal are rejected. No recursive folder sharing, deletion or overwriting via HTTP. Choose a dedicated directory; do not share sensitive files or a directory writable by untrusted local users.
- Uploads stream to temporary files, then use an atomic hard link to publish without overwriting. The destination filesystem must support hard links (e.g. ext4). Completed files remain if a later file in a batch fails. Interrupted processes can leave hidden temporary files. No aggregate disk quota; monitor free space.
- Host-only controls depend on the TCP peer being a local machine address. Do not put a reverse proxy in front of this app.
- Linux desktop browser/folder opening uses `xdg-open`, if installed. The server itself requires no runtime or external packages. IPv4 only. A host firewall may need a narrowly scoped inbound rule; do not disable the firewall.

## Build and test

Go 1.23 or newer (use a currently supported Go release for production builds). No third-party Go modules, frontend dependencies or generated assets.

```sh
go test -race ./...
go vet ./...
go build -trimpath -o lan-share .
```

The executable embeds HTML, CSS and JavaScript. Source layout:

- `main.go`: application lifecycle, listener, desktop integration and graceful shutdown.
- `config.go`: CLI flags, defaults and validation.
- `network.go`: network discovery and HTTP request policy.
- `storage.go`: safe names, listing, streaming and atomic file publication.
- `server.go`: HTTP routing, upload/download handlers and HTML rendering.
- `web/`: embedded UI, with a native share dialog and no frontend build step.

## Releases

GitHub Actions runs formatting checks, tests and vet on pushes and pull requests. Push a version tag to build and publish static Linux amd64 and arm64 binaries with SHA-256 checksums:

```sh
git tag v0.1.0
git push origin v0.1.0
```

See [CONTRIBUTING.md](CONTRIBUTING.md) and [SECURITY.md](SECURITY.md). Released under the MIT license.
