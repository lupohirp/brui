package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/lupohirp/brui/pkg/bru"
	"github.com/lupohirp/brui/pkg/config"
	"github.com/lupohirp/brui/pkg/ui"
	"github.com/lupohirp/brui/pkg/weblogin"
	"github.com/muesli/termenv"
)

const usage = `Usage: brui [flags] [collection-dir]

Open a Bruno collection. When invoked without a directory outside a Bruno
collection (or with --pick), brui opens an interactive collection picker.

Flags:
  -p, --pick       open the interactive collection picker on startup
  -k, --insecure   skip TLS certificate verification (or "insecure": true in config)
  -h, --help       show this help
  -v, --version    print the version

Environment:
  HTTPS_PROXY, HTTP_PROXY, NO_PROXY   proxy settings for outgoing requests
  SSL_CERT_FILE                       extra CA bundle to trust
  BRUI_COLOR=256|16                   force a reduced color palette
  BRUI_CONFIG                         config file path (default ~/.config/brui/config.json)
  BRUI_CHROME                         browser for the automatic OAuth2 login
  BRUI_BRUNO_SECRETS                  Bruno's secrets.json (default: the Bruno app data)
`

// version is set at build time: -ldflags "-X main.version=1.2.3".
var version = "dev"

type options struct {
	path     string
	pathSet  bool
	pick     bool
	insecure bool
}

// parseArgs accepts flags before or after the collection path.
func parseArgs(args []string) (options, error) {
	opts := options{path: "."}
	for _, a := range args {
		switch {
		case a == "-p" || a == "--pick":
			opts.pick = true
		case a == "-k" || a == "--insecure":
			opts.insecure = true
		case a == "-h" || a == "--help":
			return opts, errHelp
		case a == "-v" || a == "--version":
			return opts, errVersion
		case strings.HasPrefix(a, "-") && a != "-":
			return opts, fmt.Errorf("unknown flag: %s", a)
		case opts.pathSet:
			return opts, fmt.Errorf("unexpected argument: %s", a)
		default:
			opts.path, opts.pathSet = a, true
		}
	}
	return opts, nil
}

var (
	errHelp    = errors.New("help requested")
	errVersion = errors.New("version requested")
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == weblogin.HelperArg {
		os.Exit(weblogin.RunHelper(os.Args[2:])) // the native OAuth2 login window
	}
	opts, err := parseArgs(os.Args[1:])
	if errors.Is(err, errHelp) {
		fmt.Print(usage)
		return
	}
	if errors.Is(err, errVersion) {
		fmt.Println("brui", version)
		return
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n\n%s", err, usage)
		os.Exit(2)
	}

	// Restore the last selected theme and persist future changes.
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: could not read config: %v\n", err)
	}

	openPicker := opts.pick
	var coll *bru.BrunoCollection
	var openedPath string

	if !openPicker {
		absPath, err := filepath.Abs(opts.path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error resolving path: %v\n", err)
			os.Exit(1)
		}
		if info, err := os.Stat(absPath); err != nil || !info.IsDir() {
			fmt.Fprintf(os.Stderr, "Error: %s is not a directory\n", absPath)
			os.Exit(1)
		}
		if !opts.pathSet && !bru.IsCollectionDir(absPath) {
			openPicker = true
		} else {
			coll, err = bru.LoadCollection(absPath)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error loading collection: %v\n", err)
				os.Exit(1)
			}
			openedPath = absPath
		}
	}

	if openPicker {
		coll = bru.EmptyCollection()
	}

	if openedPath != "" {
		cfg.AddRecentCollection(openedPath)
		_ = config.Save(cfg)
	}

	m := ui.NewModel(coll)
	m.Version = version
	m.RecentCollections = append([]string(nil), cfg.RecentCollections...)
	m.OnCollectionOpen = func(p string) error {
		cfg.AddRecentCollection(p)
		return config.Save(cfg)
	}

	if cfg.Theme != "" && !m.SetTheme(cfg.Theme) {
		fmt.Fprintf(os.Stderr, "Warning: unknown theme %q in config, using default\n", cfg.Theme)
	}
	m.OnThemeChange = func(name string) error {
		cfg.Theme = name
		return config.Save(cfg)
	}

	// OAuth2 tokens survive restarts (0600 file in the user cache dir), so an
	// authorization_code login is not needed on every launch.
	coll.Secrets = bru.DefaultSecretStore()
	// Cookies from Set-Cookie are kept between sessions (encrypted, 0600).
	bru.UseCookieJar(bru.NewCookieJar(bru.DefaultCookieJarPath()))
	m.OAuth = bru.NewOAuth2Manager(bru.DefaultTokenCachePath())
	// Response history (0600 files in the user cache dir); BRUI_NO_HISTORY=1
	// keeps responses in memory only.
	if os.Getenv("BRUI_NO_HISTORY") != "" {
		m.History = bru.NewHistoryStore("")
	} else {
		m.History = bru.NewHistoryStore(bru.DefaultHistoryDir())
	}
	m.OAuth.LoginWindow = weblogin.Window()

	if opts.insecure || cfg.Insecure {
		bru.SetInsecureSkipVerify(true)
		m.StatusMsg = "Ready - WARNING: TLS certificate verification is disabled"
	}

	if openPicker {
		m.OpenCollectionPicker(true)
	}

	// Force 24-bit truecolor so Catppuccin hex palettes are rendered exactly.
	// Without this, lipgloss downsamples to ANSI16/256 when COLORTERM is unset
	// (e.g. Macchiato turns navy blue, Frappe turns flat gray).
	// Override with BRUI_COLOR=256 or BRUI_COLOR=16 on terminals lacking truecolor.
	switch os.Getenv("BRUI_COLOR") {
	case "256":
		lipgloss.SetColorProfile(termenv.ANSI256)
	case "16":
		lipgloss.SetColorProfile(termenv.ANSI)
	default:
		if os.Getenv("NO_COLOR") == "" {
			lipgloss.SetColorProfile(termenv.TrueColor)
		}
	}

	p := tea.NewProgram(m, tea.WithAltScreen(),
		// All-motion mouse tracking reports hover (not just drags), used to
		// show the value of the {{variable}} under the pointer.
		tea.WithMouseAllMotion())

	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error running brui: %v\n", err)
		os.Exit(1)
	}
}
