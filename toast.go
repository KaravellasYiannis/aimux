package main

import (
	"fmt"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
)

func runToast(args []string) error {
	if len(args) == 3 && args[0] == "--render" {
		showToast(args[1], args[2])
		return nil
	}
	notify := len(args) > 0 && args[0] == "--notify"
	if notify {
		args = args[1:]
	}
	status, pane := "done", localPane()
	if len(args) > 0 {
		status = args[0]
	}
	if len(args) == 2 {
		pane = args[1]
	}
	if len(args) > 2 || (status != "done" && status != "blocked") {
		usage()
	}
	if !isPaneID(pane) {
		return fmt.Errorf("run inside tmux or pass a pane ID (such as %%3)")
	}
	session, err := tmuxExec("display-message", "-p", "-t", pane, "#{session_id}")
	if err != nil {
		return fmt.Errorf("cannot find pane %s", pane)
	}
	target := strings.TrimSpace(string(session)) + ":"
	if notify {
		clients, err := tmuxExec("list-clients", "-O", "activity", "-f", "#{!:#{client_control_mode}}", "-F", "#{pane_id}")
		if err != nil {
			return err
		}
		target, _, _ = strings.Cut(string(clients), "\n")
		if target == "" || target == pane {
			return nil
		}
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	const width = "44"
	_, err = tmuxExec("new-pane", "-dA", "-t", target, "-B", "none",
		"-x", width, "-y", "6", "-X", "#{e|/|:#{e|-|:#{window_width},"+width+"},2}", "-Y", "80%",
		self, "toast", "--render", status, pane)
	if err != nil {
		return fmt.Errorf("cannot open floating pane (requires tmux 3.8 or later): %w", err)
	}
	return nil
}

func showToast(status, pane string) {
	var edge, bg string
	switch status {
	case "done":
		edge, bg = green, "\x1b[48;2;25;42;33m"
	case "blocked":
		edge, bg = red, "\x1b[48;2;49;28;31m"
	default:
		return
	}
	if localPane() == "" || !isPaneID(pane) {
		return
	}
	width, height, err := term.GetSize(os.Stdout.Fd())
	if err != nil || width < 8 || height < 6 {
		return
	}
	out, err := tmuxExec("display-message", "-p", "-t", pane, "#{session_name}\x1f#{pane_title}")
	session, title, ok := strings.Cut(string(out), "\x1f")
	if err != nil || !ok {
		return
	}
	session = toastLabel(session, width-6)
	title = toastLabel(title, width-6)
	line := strings.Repeat("─", width-2)
	space := strings.Repeat(" ", width-2)

	const text = "\x1b[38;2;255;240;218m"
	fmt.Fprint(os.Stdout, bg, edge, "╭", line, "╮\n",
		"│", space, "│\n",
		"│  ", session, "  │\n",
		"│  ", text, bold, title, "\x1b[22m", edge, "  │\n",
		"│", space, "│\n", "╰", line, "╯", reset)
	time.Sleep(3 * time.Second)
}

func toastLabel(value string, width int) string {
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, ansi.Strip(value))
	value = ansi.Truncate(strings.TrimSpace(value), width, "…")
	return value + strings.Repeat(" ", max(0, width-ansi.StringWidth(value)))
}
