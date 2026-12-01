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

type sessionState struct {
	Status string
	View   string `json:",omitempty"`
}

func (s *sessionState) UnmarshalJSON(raw []byte) error {
	if raw[0] == '"' {
		return json.Unmarshal(raw, &s.Status)
	}
	type state sessionState
	return json.Unmarshal(raw, (*state)(s))
}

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
		sessions := map[string]sessionState{}
		if current != "" {
			raw, err := base64.RawURLEncoding.DecodeString(current)
			if err != nil {
				return err
			}
			if err := json.Unmarshal(raw, &sessions); err != nil || sessions == nil {
				return fmt.Errorf("invalid session status for pane %s", pane)
			}
		}

		snapshotMatches := fmt.Sprintf("#{==:%s,%s}", "#{@aimux_sessions}", current)
		var command string
		var notify bool
		entry, registered := sessions[id]
		visible := fields[2] == "1"
		switch {
		case id == "" && current == "":
			command = fmt.Sprintf("if-shell -F -t %s '#{==:#{@aimux_status},done}' { %s }", pane, changeStatus(pane, "idle"))
		case id == "" && status == "seen":
			for key, entry := range sessions {
				if entry.Status == "done" {
					entry.Status = "idle"
					sessions[key] = entry
				}
			}
		case id == "":
			var selected string
			for key, entry := range sessions {
				if entry.View == "foreground" || (len(sessions) == 1 && entry.View == "") {
					if selected != "" {
						return nil
					}
					selected = key
				}
			}
			entry := sessions[selected]
			if entry.Status != "done" {
				return nil
			}
			entry.Status = "idle"
			sessions[selected] = entry
		case status == "clear":
			if !registered {
				return nil
			}
			delete(sessions, id)
		case status == "foreground" || status == "background":
			entry.View = status
			if entry.Status == "" {
				entry.Status = "idle"
			}
		default:
			entry.Status = status
		}
		if registering {
			if entry.Status == "done" && (entry.View == "foreground" ||
				(entry.View == "" && (len(sessions) == 0 || (len(sessions) == 1 && registered)))) {
				snapshotMatches = fmt.Sprintf("#{&&:%s,#{==:%s,%s}}", snapshotMatches, visiblePane, fields[2])
				if visible {
					entry.Status = "idle"
					notify = status == "done"
				}
			}
			sessions[id] = entry
			snapshotMatches = fmt.Sprintf("#{&&:%s,#{!:#{pane_dead}}}", snapshotMatches)
		}
		if command == "" {
			command = sessionStatusCommand(pane, sessions, notify)
		}
		out, err = tmuxExec("if-shell", "-F", "-t", pane, snapshotMatches,
			fmt.Sprintf("%s ; display-message -p -t %s applied", command, pane))
		if err != nil || strings.TrimSpace(string(out)) == "applied" {
			return err
		}
	}
	return fmt.Errorf("session status for pane %s kept changing", pane)
}

func sessionStatusCommand(pane string, sessions map[string]sessionState, notify bool) string {
	if len(sessions) == 0 {
		return fmt.Sprintf("set-option -pu -t %[1]s @aimux_sessions ; set-option -pu -t %[1]s @aimux_status ; set-option -pu -t %[1]s @aimux_started", pane)
	}
	priority := []string{"idle", "done", "working", "blocked"}
	top := 0
	for _, entry := range sessions {
		top = max(top, slices.Index(priority, entry.Status))
	}
	raw, _ := json.Marshal(sessions)
	status := priority[top]
	change := changeStatus(pane, status)
	if notify && (status == "idle" || status == "working") {
		change += toastHook(pane)
	}
	return fmt.Sprintf("set-option -p -t %s @aimux_sessions %s ; %s", pane,
		base64.RawURLEncoding.EncodeToString(raw), change)
}
