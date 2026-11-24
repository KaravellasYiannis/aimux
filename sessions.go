package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

func updateSessionStatus(pane, id, status string) error {
	if !isPaneID(pane) || os.Getenv("TMUX") == "" {
		return nil
	}
	const snapshot = "#{pane_id} #{pane_dead} " + visiblePane + " #{@aimux_sessions}"
	registering := id != "" && status != "clear"
	deadline := time.Now().Add(commandTimeout)
	for time.Now().Before(deadline) {
		out, err := tmuxExec("display-message", "-p", "-t", pane, snapshot)
		if err != nil {
			return err
		}
		fields := strings.Split(strings.TrimSuffix(string(out), "\n"), " ")
		if len(fields) != 4 || fields[0] != pane {
			return fmt.Errorf("cannot read session status for pane %s", pane)
		}
		if fields[1] == "1" && registering {
			return nil
		}
		current := fields[3]
		sessions := map[string]string{}
		if current != "" {
			raw, err := base64.RawURLEncoding.DecodeString(current)
			if err != nil {
				return err
			}
			if err := json.Unmarshal(raw, &sessions); err != nil || sessions == nil {
				return fmt.Errorf("invalid session status for pane %s", pane)
			}
		}

		// Compare the snapshot inside tmux so simultaneous session writers never lose updates.
		condition := fmt.Sprintf("#{==:%s,%s}", "#{@aimux_sessions}", current)
		var command string
		switch {
		case id == "" && current == "":
			command = fmt.Sprintf("if-shell -F -t %s '#{==:#{@aimux_status},done}' { %s }", pane, changeStatus(pane, "idle"))
		case id == "":
			for key, state := range sessions {
				if state == "done" {
					sessions[key] = "idle"
				}
			}
		case status == "clear":
			if _, ok := sessions[id]; !ok {
				return nil
			}
			delete(sessions, id)
		default:
			_, registered := sessions[id]
			next := status
			// Pane focus only tells us which Copilot session is visible when there is just one.
			if status == "done" && (len(sessions) == 0 || (len(sessions) == 1 && registered)) {
				condition = fmt.Sprintf("#{&&:%s,#{==:%s,%s}}", condition, visiblePane, fields[2])
				if fields[2] == "1" {
					next = "idle"
				}
			}
			sessions[id] = next
		}
		if registering {
			condition = fmt.Sprintf("#{&&:%s,#{!:#{pane_dead}}}", condition)
		}
		if command == "" {
			command = sessionStatusCommand(pane, sessions)
		}
		out, err = tmuxExec("if-shell", "-F", "-t", pane, condition,
			fmt.Sprintf("%s ; display-message -p -t %s applied", command, pane))
		if err != nil || strings.TrimSpace(string(out)) == "applied" {
			return err
		}
	}
	return fmt.Errorf("session status for pane %s kept changing", pane)
}

func sessionStatusCommand(pane string, sessions map[string]string) string {
	if len(sessions) == 0 {
		return fmt.Sprintf("set-option -pu -t %[1]s @aimux_sessions ; set-option -pu -t %[1]s @aimux_status ; set-option -pu -t %[1]s @aimux_started", pane)
	}
	priority := []string{"idle", "done", "working", "blocked"}
	top := 0
	for _, status := range sessions {
		top = max(top, slices.Index(priority, status))
	}
	raw, _ := json.Marshal(sessions)
	return fmt.Sprintf("set-option -p -t %s @aimux_sessions %s ; %s", pane,
		base64.RawURLEncoding.EncodeToString(raw), changeStatus(pane, priority[top]))
}
