package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const commandTimeout = 2 * time.Second
const visiblePane = "#{&&:#{pane_active},#{window_active_clients}}"

type Agent struct {
	Pane    string
	Status  string
	Session string
	Title   string
	Started int64
	Target  string
	Path    string
}

type prefixBuffer struct{ bytes.Buffer }

const outputPrefixLimit = 4 << 20

func (b *prefixBuffer) Write(p []byte) (int, error) {
	if remaining := outputPrefixLimit - b.Len(); remaining > 0 {
		_, _ = b.Buffer.Write(p[:min(len(p), remaining)])
	}
	return len(p), nil
}

func cmdExec(name string, stdin io.Reader, args ...string) ([]byte, error) {
	var out, stderr prefixBuffer
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = stdin
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		if detail := strings.TrimSpace(stderr.String()); detail != "" {
			err = fmt.Errorf("%w: %s", err, detail)
		}
	}
	return out.Bytes(), err
}

func tmuxExec(args ...string) ([]byte, error) {
	return cmdExec("tmux", nil, args...)
}

func isPaneID(id string) bool {
	if len(id) < 2 || id[0] != '%' {
		return false
	}
	for _, c := range id[1:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func localPane() string {
	pane := os.Getenv("TMUX_PANE")
	if os.Getenv("TMUX") == "" || !isPaneID(pane) {
		return ""
	}
	return pane
}

func setAgent(status string) error {
	pane := localPane()
	if pane == "" {
		return nil
	}

	command := changeStatus(pane, status)
	if status == "done" {
		command = fmt.Sprintf("if-shell -F -t %s '%s' { %s%s } { %s }", pane, visiblePane, changeStatus(pane, "idle"), toastHook(pane), command)
	}
	return paneCondition(pane, "#{!:#{pane_dead}}", command)
}

func changeStatus(pane, status string) string {
	notify := ""
	if status == "blocked" || status == "done" {
		notify = toastHook(pane)
	}
	return fmt.Sprintf("if-shell -F -t %[1]s '#{!=:#{@aimux_status},%[2]s}' { set-option -p -t %[1]s @aimux_started %[3]d ; set-option -p -t %[1]s @aimux_status %[2]s%[4]s }",
		pane, status, time.Now().UnixMilli(), notify)
}

func toastHook(pane string) string {
	return fmt.Sprintf(" ; if-shell -F -t %[1]s '#{@aimux-toast}' { set-hook -E -t %[1]s @aimux-toast }", pane)
}

func clearAgent(pane string) error {
	if !isPaneID(pane) || os.Getenv("TMUX") == "" {
		return nil
	}
	_, err := tmuxExec("set-option", "-pu", "-t", pane, "@aimux_sessions", ";",
		"set-option", "-pu", "-t", pane, "@aimux_status", ";", "set-option", "-pu", "-t", pane, "@aimux_started")
	return err
}

func acknowledge(pane string) error {
	return updateSessionStatus(pane, "", "idle")
}

func paneCondition(pane, condition, command string) error {
	// if-shell -t alone silently accepts a missing pane.
	_, err := tmuxExec("show-options", "-p", "-t", pane, ";", "if-shell", "-F", "-t", pane, condition, command)
	return err
}

const liveAgent = "live-agent"

func loadAgents() ([]Agent, error) {
	const format = "#{pane_id}\t#{?#{&&:#{@aimux_status},#{!:#{pane_dead}}}," + liveAgent + ",-}\t#{@aimux_status}\t#{session_name}\t#{pane_title}\t#{@aimux_started}\t#{session_name}:#{window_index}.#{pane_index}\t#{pane_current_path}"
	out, err := tmuxExec("list-panes", "-a", "-F", format)
	if err != nil {
		return nil, err
	}
	return parseAgents(string(out)), nil
}

func parseAgents(out string) []Agent {
	out = strings.TrimSuffix(out, "\n")
	if out == "" {
		return nil
	}
	var result []Agent
	seen := make(map[string]bool)
	for line := range strings.SplitSeq(out, "\n") {
		fields := strings.SplitN(line, "\t", 8)
		if len(fields) != 8 || fields[1] != liveAgent || seen[fields[0]] {
			continue
		}
		seen[fields[0]] = true
		if fields[2] == "" {
			fields[2] = "idle"
		}
		started, _ := strconv.ParseInt(fields[5], 10, 64)
		result = append(result, Agent{
			Pane: fields[0], Status: fields[2], Session: fields[3], Title: fields[4], Started: started, Target: fields[6], Path: fields[7],
		})
	}
	return result
}

func countSummary(agents []Agent) string {
	var working, blocked, idle, done int
	for _, agent := range agents {
		switch agent.Status {
		case "working":
			working++
		case "blocked":
			blocked++
		case "idle":
			idle++
		case "done":
			done++
		}
	}
	return fmt.Sprintf("[#[fg=yellow]%d#[default] #[fg=red]%d#[default] #[dim]%d#[default] #[fg=green]%d#[default]]", working, blocked, idle, done)
}

type GitInfo struct {
	root, branch   string
	added, removed int
}

func gitInfo(path string) GitInfo {
	root, err := cmdExec("git", nil, "-C", path, "rev-parse", "--show-toplevel")
	if err != nil {
		return GitInfo{}
	}
	info := GitInfo{root: strings.TrimSuffix(string(root), "\n")}
	branch, _ := cmdExec("git", nil, "-C", path, "branch", "--show-current")
	if len(strings.TrimSpace(string(branch))) == 0 {
		branch, _ = cmdExec("git", nil, "-C", path, "rev-parse", "--short", "HEAD")
	}
	info.branch = strings.TrimSpace(string(branch))
	if info.branch != "" {
		diff, _ := cmdExec("git", nil, "-C", path, "diff", "--no-ext-diff", "--numstat", "HEAD")
		info.added, info.removed = parseNumstat(string(diff))
	}
	return info
}

func parseNumstat(out string) (added, removed int) {
	for line := range strings.SplitSeq(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		a, errA := strconv.Atoi(fields[0])
		r, errR := strconv.Atoi(fields[1])
		if errA == nil && errR == nil {
			added += a
			removed += r
		}
	}
	return added, removed
}
