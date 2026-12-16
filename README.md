<p align="center">
  <img src="assets/logo.svg" alt="brui pixel logo" width="144" />
</p>

<h1 align="center">brui</h1>

<p align="center">
  Native Go terminal user interface (TUI) for <a href="https://www.usebruno.com/">Bruno</a> API collections.
</p>

`brui` reads and writes `.bru` files losslessly, executes pre-request and post-response scripts in an embedded JS runtime, reads and encrypts Bruno-compatible secret variables, manages cookies automatically, and supports OAuth2 flows with automatic browser login (native WebKit window on macOS, Chromium-based browser on Linux).

## Features

- **Posting-inspired layout**: A borderless screen inspired by [Posting](https://github.com/darrenburns/posting), keeping brui's pixel logo: tinted sidebar with a collection tree (3-letter coloured methods), open-request tabs, a URL bar with method box, status badge and `Send` button, a resolved-URL preview (warns about undefined `{{variables}}`), tabs with counts, response size/time/status and a key-hint footer.
- **Command Palette & Jump Mode**: `Ctrl+P` fuzzy-searches every action available right now and every request of the collection; `Ctrl+O` puts a one-key label on each part of the screen (environment, URL, Send, tabs, requests) to jump there.
- **Response Explorer**: Find text in the body with highlighted matches (`f`), filter JSON with a JSONPath expression such as `$.items[?(@.active)].id` (`$`), and fold/unfold JSON objects and arrays (`z` / `Z`, or click a line).
- **Timing & History**: A **Trace** tab breaks each request into DNS, TCP connect, TLS handshake, waiting (TTFB) and download, as a waterfall. Every response is kept in the collection's **History** (`H` in the sidebar) and can be reopened later.
- **Header Autocomplete & External Tools**: Editing headers suggests common header names with a description, then typical values; `x` (or `F4` while editing) opens the active tab in `$VISUAL`/`$EDITOR`, `v` opens the response in `$PAGER`.
- **Direct lossless `.bru` file support**: Opens and edits Bruno collections, folders, requests, parameters, headers, bodies, and environments directly on disk.
- **Multi-Request Tabs**: Open multiple requests simultaneously in a top tab bar (on `Enter` or double-click), each preserving its own response, active inner tabs, scroll offsets, modified indicator (`●`), and background in-flight spinner.
- **cURL Import & Export**: Press `P` to paste a `curl` command (Chrome DevTools, Postman, Bruno, bash) and save it directly as a `.bru` request; press `Y` to export & copy the current request as cURL (with one-key toggle between resolved variables and raw `{{vars}}`).
- **Collection Picker & Desktop Launcher**: Launching `brui` outside a collection (or with `--pick`, e.g. from the Linux `.desktop` launcher) opens an interactive collection picker listing recent collections, Bruno desktop collections, a folder browser, and direct path input. Press `C` at any time to switch collections.
- **Explorer Search & Navigation**: Live fuzzy filtering by name, folder, method, and URL (`/`, `Ctrl+F`), plus arrow-key folder folding (`←` / `→`).
- **Environment & Secret Management**: Plaintext variables from `environments/*.bru`, `.env` (`{{process.env.NAME}}`), and encrypted secret variables compatible with Bruno's `secrets.json`, plus live hover tooltips over `{{variables}}` and inline `{{` autocomplete.
- **OAuth2 Support**: `password`, `client_credentials`, and `authorization_code` (with PKCE `S256`) with automatic login (native WebKit window on macOS, Chromium on Linux) and persistent token caching.
- **Scripting & Console**: Runs `script:pre-request`, `script:post-response`, and `tests` off the UI thread with cancellation (`Esc`), `bru.runRequest`, runtime variables, and a dedicated **Console** response tab.
- **Pretty JSON & Automatic Cookies**: Syntax-highlighted pretty JSON responses with line numbers and folding, plus an encrypted persistent cookie jar with a dedicated **Cookies** tab.
- **Keyboard & Mouse Navigation**: Full mouse click, hover, middle-click, and wheel scroll support alongside vim-friendly keyboard shortcuts and a built-in shortcuts help modal (`?` / `F1`).
- **Themes**: Catppuccin (Mocha, Macchiato, Frappé, Latte), Tokyo Night, and Dracula, persisted automatically across sessions.

## Installation

### macOS

#### Homebrew (recommended)

Builds from source via Go so macOS Gatekeeper does not quarantine the binary:

```bash
brew install lupohirp/tap/brui
```

To upgrade later:

```bash
brew update && brew upgrade brui
```

#### Pre-built tarball

Download the archive for your architecture from the [GitHub Releases](https://github.com/lupohirp/brui/releases/latest) page:

```bash
# Apple Silicon (M1/M2/M3/M4)
curl -fsSL https://github.com/lupohirp/brui/releases/download/v1.2.1/brui_1.2.1_darwin_arm64.tar.gz | tar -xz
sudo mv brui /usr/local/bin/

# Intel Mac
curl -fsSL https://github.com/lupohirp/brui/releases/download/v1.2.1/brui_1.2.1_darwin_amd64.tar.gz | tar -xz
sudo mv brui /usr/local/bin/
```

If macOS blocks the downloaded tarball binary on first launch, remove the quarantine attribute:

```bash
xattr -d com.apple.quarantine /usr/local/bin/brui
```

### Linux

Download the `.deb`, `.rpm`, or `.tar.gz` package from the [GitHub Releases](https://github.com/lupohirp/brui/releases/latest) page:

```bash
# Debian / Ubuntu (amd64)
curl -fLO https://github.com/lupohirp/brui/releases/download/v1.2.1/brui_1.2.1_linux_amd64.deb
sudo apt install ./brui_1.2.1_linux_amd64.deb

# Fedora / RHEL (amd64)
curl -fLO https://github.com/lupohirp/brui/releases/download/v1.2.1/brui_1.2.1_linux_amd64.rpm
sudo dnf install ./brui_1.2.1_linux_amd64.rpm
```

(`arm64` packages and `.tar.gz` archives are also available on the release page.)

### From Source (Go)

```bash
go install github.com/lupohirp/brui/cmd/brui@v1.2.1
```

## Usage

```bash
# Open a Bruno collection directory (or open the interactive picker if run outside a collection)
brui /path/to/collection

# Always open the interactive collection picker on startup
brui --pick

# Skip TLS certificate verification (e.g. local self-signed certs)
brui -k /path/to/collection

# Print version / help
brui --version
brui --help
```

### Environment Variables

| Variable | Description |
| :--- | :--- |
| `HTTPS_PROXY`, `HTTP_PROXY`, `NO_PROXY` | Proxy settings for outgoing HTTP requests |
| `SSL_CERT_FILE` | Extra CA bundle to trust |
| `BRUI_COLOR=256\|16` | Force a reduced terminal color palette (defaults to 24-bit TrueColor) |
| `BRUI_CONFIG` | Custom config path (default `~/.config/brui/config.json`) |
| `BRUI_CHROME` | Custom Chromium browser path for Linux OAuth2 login |
| `BRUI_BRUNO_SECRETS` | Custom path to Bruno's `secrets.json` |
| `BRUI_NO_HISTORY=1` | Keep the response history in memory only (by default it is saved, `0600`, in the user cache dir: last 100 responses per collection, bodies cut at 256 KB) |
| `VISUAL`, `EDITOR`, `PAGER` | External editor (`x`, `F4`) and pager (`v`); default `vi` and `less` |

## Keybindings

Press `?` or `F1` (or click `[?] Help` in the bottom bar) inside `brui` at any time to view all shortcuts.

| Key | Action |
| :--- | :--- |
| `Ctrl+P` | Command palette (all actions and requests, fuzzy search) |
| `Ctrl+O` | Jump mode: press the label shown on any part of the screen |
| `↑/↓`, `k/j` | Move selection in sidebar |
| `→/←`, `l/h` | Expand / collapse folder or jump to parent |
| `/`, `Ctrl+F` | Search requests (name, folder, method, URL) |
| `C` | Open / switch Bruno collection |
| `H` | Switch the sidebar between Requests and response History |
| `Space`, `Enter`, `Ctrl+R`, `F5` | Send selected request (or toggle folder / reopen closed tab) |
| `Esc` | Cancel in-flight request |
| `[` / `]`, `Ctrl+PgUp` / `Ctrl+PgDn` | Switch previous / next open request tab |
| `Ctrl+W` / `Shift+W` | Close active request tab / close other tabs |
| `1` – `5` | Switch request sub-tab (`Headers`, `Params`, `Body`, `Auth`, `Docs`) |
| `Tab` | Cycle response tab (`Body`, `Headers`, `Console`, `Cookies`, `Trace`) |
| `f` | Find in the response body (`Enter`/`↓` next, `↑` previous, `Esc` close) |
| `$` | Filter a JSON response with JSONPath (empty expression clears) |
| `z` / `Z`, click | Fold JSON to the top level / unfold everything; click a line to toggle it |
| `U` / `I` | Edit URL (with `{{` autocomplete) / Edit active request sub-tab (header names and values autocomplete) |
| `x`, `F4` while editing / `v` | Edit active sub-tab in `$EDITOR` / open the response in `$PAGER` |
| `M` | Cycle HTTP method (`GET`..`DELETE`) |
| `S` / `Ctrl+S` | Save current request to `.bru` file |
| `N` / `Ctrl+N` | Create new request |
| `P` | Import / paste a `curl` command as a new `.bru` request |
| `Y` / `Ctrl+Y` | Export / copy current request as `curl` (Resolved or Raw `{{vars}}`) |
| `E` | Open Environment & Variables / Secrets manager |
| `O` | Fetch or refresh OAuth2 access token |
| `Ctrl+L` | Clear Console / delete all Cookies |
| `PgUp` / `PgDn`, `Ctrl+U` / `Ctrl+D` | Scroll response pane |
| `T` | Cycle color theme |
| `?`, `F1` | Open keyboard shortcuts help modal |
| `q`, `Ctrl+C` | Quit |

## Project Structure

```text
cmd/brui/               # CLI entry point and flags
pkg/
├── bru/                # .bru parser/serializer, HTTP client (timing), JS scripts, OAuth2, secrets, cookies, history
├── config/             # Persistent user config (~/.config/brui/config.json)
├── theme/              # Catppuccin, Tokyo Night, and Dracula palettes
├── ui/                 # Bubble Tea TUI (layout, explorer, tabs, editor, palette, jump, response explorer, modals, help)
└── weblogin/           # Automatic OAuth2 login window (native macOS WebKit / Linux Chromium)
packaging/
├── homebrew/           # Homebrew formula template
└── linux/              # Desktop launcher (.desktop) and SVG app icon
```

## License

MIT
