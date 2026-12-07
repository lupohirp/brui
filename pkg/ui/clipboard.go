package ui

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// Clipboard read/write helpers, replaceable in unit tests.
var (
	writeClipboard = defaultWriteClipboard
	readClipboard  = defaultReadClipboard
)

func defaultWriteClipboard(text string) error {
	// Always emit OSC 52 via termenv (works over SSH and modern terminals).
	copyToClipboard(text)

	// Also populate the native OS clipboard when a helper binary is available
	// (important for X11/Wayland Alacritty and macOS).
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		if _, err := exec.LookPath("pbcopy"); err == nil {
			cmd = exec.Command("pbcopy")
		}
	default:
		if os.Getenv("WAYLAND_DISPLAY") != "" {
			if _, err := exec.LookPath("wl-copy"); err == nil {
				cmd = exec.Command("wl-copy")
			}
		}
		if cmd == nil {
			if _, err := exec.LookPath("xclip"); err == nil {
				cmd = exec.Command("xclip", "-selection", "clipboard")
			} else if _, err := exec.LookPath("xsel"); err == nil {
				cmd = exec.Command("xsel", "--clipboard", "--input")
			}
		}
	}
	if cmd == nil {
		return nil
	}
	cmd.Stdin = strings.NewReader(text)
	_ = cmd.Run()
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
		candidates = append(candidates,
			[]string{"xclip", "-o", "-selection", "clipboard"},
			[]string{"xsel", "--clipboard", "--output"},
			[]string{"wl-paste", "--no-newline"},
		)
	}
	for _, args := range candidates {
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
