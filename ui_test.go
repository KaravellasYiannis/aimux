package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func TestInputKey(t *testing.T) {
	for _, tt := range []struct {
		key     tea.Key
		want    string
		literal bool
	}{
		{tea.Key{Code: 'x'}, "x", true},
		{tea.Key{Code: 'x', Mod: tea.ModShift, Text: "X"}, "X", true},
		{tea.Key{Code: 'x', Mod: tea.ModCtrl}, "", false},
		{tea.Key{Code: 'x', Mod: tea.ModAlt}, "", false},
		{tea.Key{Code: 'c', Mod: tea.ModCtrl}, "C-c", false},
	} {
		if got, literal := inputKey(tea.KeyPressMsg(tt.key)); got != tt.want || literal != tt.literal {
			t.Errorf("inputKey(%v) = %q, %t; want %q, %t", tt.key, got, literal, tt.want, tt.literal)
		}
	}
}

func TestTmux(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	socket := filepath.Join(t.TempDir(), "tmux.sock")
	tmux := func(t *testing.T, args ...string) string {
		t.Helper()
		out, err := tmuxExec(append([]string{"-S", socket}, args...)...)
		if err != nil {
			t.Fatalf("tmux %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	pane := tmux(t, "-f", "/dev/null", "new-session", "-dP", "-F", "#{pane_id}", "cat")
	t.Cleanup(func() { tmuxExec("-S", socket, "kill-server") })
	t.Setenv("TMUX", socket+",0,0")
	t.Setenv("TMUX_PANE", pane)

	t.Run("paste isolates concurrent copies", func(t *testing.T) {
		tmux(t, "set-hook", "-g", "after-load-buffer", `set-buffer "other client copy"`)
		if msg := pasteCmd(pane, "dashboard text")().(inputMsg); msg.err != nil {
			t.Fatal(msg.err)
		}
		if got := tmux(t, "show-buffer"); got != "other client copy" {
			t.Fatalf("other client's buffer: %q", got)
		}
		deadline := time.Now().Add(time.Second)
		for {
			if got := tmux(t, "capture-pane", "-p", "-t", pane); got == "dashboard text" {
				break
			} else if time.Now().After(deadline) {
				t.Fatalf("pane contains %q, want dashboard text", got)
			}
			time.Sleep(10 * time.Millisecond)
		}
		tmux(t, "set-hook", "-gu", "after-load-buffer")
		before := tmux(t, "list-buffers")
		if msg := pasteCmd("%999999", "undeliverable")().(inputMsg); msg.err == nil {
			t.Fatal("paste to missing pane succeeded")
		}
		if got := tmux(t, "list-buffers"); got != before {
			t.Fatalf("failed paste changed buffers: %q, want %q", got, before)
		}
	})

	t.Run("status reports tmux failures", func(t *testing.T) {
		if err := setAgent("done"); err != nil {
			t.Fatal(err)
		}
		if err := acknowledge(pane); err != nil {
			t.Fatal(err)
		}
		if got := tmux(t, "show-options", "-pqv", "-t", pane, "@aimux_status"); got != "idle" {
			t.Fatalf("status after acknowledgement: %q", got)
		}
		t.Setenv("TMUX_PANE", "%999999")
		if err := setAgent("blocked"); err == nil {
			t.Fatal("status write to missing pane succeeded")
		}
		t.Setenv("TMUX", socket+".missing,0,0")
		t.Setenv("TMUX_PANE", pane)
		for name, run := range map[string]func() error{
			"set":         func() error { return setAgent("blocked") },
			"clear":       func() error { return clearAgent(pane) },
			"acknowledge": func() error { return acknowledge(pane) },
			"list":        func() error { return runList(nil) },
			"count":       func() error { return runCount(nil) },
		} {
			if err := run(); err == nil {
				t.Errorf("%s succeeded against missing server", name)
			}
		}
		t.Setenv("TMUX", "")
		if err := setAgent("blocked"); err != nil {
			t.Fatalf("write outside tmux should be a no-op: %v", err)
		}
	})
}
