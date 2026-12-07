package ui

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
)

// Clipboard read/write helpers, replaceable in unit tests.
var (
	writeClipboard = defaultWriteClipboard
	readClipboard  = defaultReadClipboard
)

func runClipboardWrite(name string, args []string, text string) error {
	path, err := exec.LookPath(name)
	if err != nil {
		return err
	}
	devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer devNull.Close()

	cmd := exec.Command(path, args...)
	cmd.Stdin = strings.NewReader(text)
	cmd.Stdout = devNull
	cmd.Stderr = devNull
	// Detach into a new session so X11/Wayland clipboard daemons (xclip/xsel/
	// wl-copy) survive SIGHUP when brui exits and keep the selection alive.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Run()
}

func defaultWriteClipboard(text string) error {
	var candidates [][]string
	switch runtime.GOOS {
	case "darwin":
		candidates = [][]string{{"pbcopy"}}
	default:
		if os.Getenv("WAYLAND_DISPLAY") != "" {
			candidates = append(candidates, []string{"wl-copy"})
		}
		if os.Getenv("DISPLAY") != "" {
			candidates = append(candidates,
				[]string{"xsel", "--clipboard", "--input"},
				[]string{"xclip", "-selection", "clipboard"},
			)
		}
		candidates = append(candidates,
			[]string{"wl-copy"},
			[]string{"xsel", "--clipboard", "--input"},
			[]string{"xclip", "-selection", "clipboard"},
		)
	}

	seen := map[string]bool{}
	for _, args := range candidates {
		if seen[args[0]] {
			continue
		}
		seen[args[0]] = true
		if err := runClipboardWrite(args[0], args[1:], text); err == nil {
			return nil
		}
	}

	// Fallback when no OS clipboard tool is available (e.g. remote SSH):
	// emit OSC 52 via termenv.
	copyToClipboard(text)
	return nil
}

func defaultReadClipboard() (string, error) {
	var candidates [][]string
	switch runtime.GOOS {
	case "darwin":
		candidates = [][]string{{"pbpaste"}}
	default:
		if os.Getenv("WAYLAND_DISPLAY") != "" {
			candidates = append(candidates, []string{"wl-paste", "--no-newline"})
		}
		if os.Getenv("DISPLAY") != "" {
			candidates = append(candidates,
				[]string{"xclip", "-o", "-selection", "clipboard"},
				[]string{"xsel", "--clipboard", "--output"},
			)
		}
		candidates = append(candidates,
			[]string{"xclip", "-o", "-selection", "clipboard"},
			[]string{"xsel", "--clipboard", "--output"},
			[]string{"wl-paste", "--no-newline"},
		)
	}
	seen := map[string]bool{}
	for _, args := range candidates {
		if seen[args[0]] {
			continue
		}
		seen[args[0]] = true
		if _, err := exec.LookPath(args[0]); err != nil {
			continue
		}
		var out bytes.Buffer
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Stdout = &out
		if err := cmd.Run(); err == nil {
			return out.String(), nil
		}
	}
	return "", errors.New("clipboard tool not available (paste directly with Ctrl+Shift+V / Cmd+V)")
}
