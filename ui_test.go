package main

import (
	"encoding/base64"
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

func TestPreviewFollowsOrScrolls(t *testing.T) {
	p := newPicker()
	p.height = 10
	p.preview = "first row\n2\n3\n4\n5\nlast row"
	for _, follow := range []bool{true, false} {
		p.follow = follow
		view := p.View().Content
		if strings.Contains(view, "last row") != follow || strings.Contains(view, "first row") == follow {
			t.Errorf("wrong preview rows with follow=%t", follow)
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

	t.Run("toast does nothing without an attached terminal", func(t *testing.T) {
		for _, args := range [][]string{{"blocked", pane}, {"--force", "blocked", pane}} {
			if err := runToast(args); err != nil {
				t.Fatal(err)
			}
		}
		if got := tmux(t, "list-panes", "-a", "-F", "#{pane_id}"); got != pane {
			t.Fatalf("toast created a pane without a terminal: %q", got)
		}
	})

	t.Run("paste isolates concurrent copies and semicolons stay literal", func(t *testing.T) {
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
		for _, text := range []string{";", "a;"} {
			if msg := sendKeyCmd(pane, text, true)().(inputMsg); msg.err != nil {
				t.Fatal(msg.err)
			}
		}
		const want = "dashboard text;a;"
		deadline = time.Now().Add(time.Second)
		for {
			if got := tmux(t, "capture-pane", "-p", "-t", pane); got == want {
				break
			} else if time.Now().After(deadline) {
				t.Fatalf("pane contains %q, want %q", got, want)
			}
			time.Sleep(10 * time.Millisecond)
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

	t.Run("sessions in one pane share status without overwriting each other", func(t *testing.T) {
		set := func(id, status string) {
			t.Helper()
			if err := updateSessionStatus(pane, id, status); err != nil {
				t.Fatal(err)
			}
		}
		wantStatus := func(want string) {
			t.Helper()
			if got := tmux(t, "show-options", "-pqv", "-t", pane, "@aimux_status"); got != want {
				t.Fatalf("status = %q, want %q", got, want)
			}
		}
		errors := make(chan error, 2)
		go func() { errors <- updateSessionStatus(pane, "A", "working") }()
		go func() { errors <- updateSessionStatus(pane, "B", "blocked") }()
		for range 2 {
			if err := <-errors; err != nil {
				t.Fatal(err)
			}
		}
		wantStatus("blocked")
		set("B", "clear")
		wantStatus("working")
		set("B", "done")
		wantStatus("working")
		set("A", "clear")
		wantStatus("done")
		if err := acknowledge(pane); err != nil {
			t.Fatal(err)
		}
		wantStatus("idle")
		set("A", "blocked")
		set("A", "clear")
		wantStatus("idle")
		set("B", "clear")
		wantStatus("")

		set("A", "working")
		if err := clearAgent(pane); err != nil {
			t.Fatal(err)
		}
		wantStatus("")
		if got := tmux(t, "show-options", "-pqv", "-t", pane, "@aimux_sessions"); got != "" {
			t.Fatalf("pane clear left session state: %q", got)
		}
		legacy := base64.RawURLEncoding.EncodeToString([]byte(`{"A":"done","B":"done"}`))
		tmux(t, "set-option", "-p", "-t", pane, "@aimux_sessions", legacy)
		set("A", "foreground")
		set("B", "foreground")
		before := tmux(t, "show-options", "-pqv", "-t", pane, "@aimux_sessions")
		if err := acknowledge(pane); err != nil {
			t.Fatal(err)
		}
		if got := tmux(t, "show-options", "-pqv", "-t", pane, "@aimux_sessions"); got != before {
			t.Fatal("focus acknowledged a session while selection was ambiguous")
		}
		set("B", "background")
		if err := acknowledge(pane); err != nil {
			t.Fatal(err)
		}
		wantStatus("done")
		set("A", "background")
		set("B", "foreground")
		wantStatus("done") // Selecting B in a detached window does not acknowledge it.
		if err := acknowledge(pane); err != nil {
			t.Fatal(err)
		}
		wantStatus("idle")

		set("A", "done")
		if err := updateSessionStatus(pane, "", "seen"); err != nil {
			t.Fatal(err)
		}
		wantStatus("idle")
	})
}
