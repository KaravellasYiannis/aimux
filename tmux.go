package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const commandTimeout = 2 * time.Second

// Agent is the pane-local state reported by an agent hook.
// Pane is the stable identity; the remaining fields are display metadata.
type Agent struct {
	Pane    string
	Status  string
	Session string
	Title   string
	Started int64
	Target  string
	Path    string
}

// cappedBuffer accepts all writes while retaining only a bounded prefix. This
// lets child processes finish normally without allowing their output to grow
// memory without bound.
type cappedBuffer struct{ bytes.Buffer }

const outLimit = 4 << 20

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if remaining := outLimit - b.Len(); remaining > 0 {
		_, _ = b.Buffer.Write(p[:min(len(p), remaining)])
	}
	return len(p), nil
}

func cmdExec(name string, args ...string) ([]byte, error) {
	var out cappedBuffer
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout = &out // implicit call of cappedBuffer.Write()
	err := cmd.Run()
	return out.Bytes(), err
}

func tmuxExec(args ...string) ([]byte, error) {
	return cmdExec("tmux", args...)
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

func setAgent(status string) {
	pane := localPane()
	if pane == "" {
		return
	}

	command := changeStatus(pane, status)
	if status == "done" {
		// A result observed while its pane is already focused is not unseen.
		const visible = "#{&&:#{pane_active},#{window_active_clients}}"
		command = fmt.Sprintf("if-shell -F -t %s '%s' { %s } { %s }", pane, visible, changeStatus(pane, "idle"), command)
	}
	// Run the check and both writes on the same server queue. Duplicate
	// reports must not reset the elapsed time or re-register dead panes.
	tmuxExec("if-shell", "-F", "-t", pane, "#{!:#{pane_dead}}", command)
}

func changeStatus(pane, status string) string {
	notify := ""
	if status == "blocked" || status == "done" {
		notify = fmt.Sprintf(" ; if-shell -F -t %[1]s '#{@aimux-toast}' { set-hook -E -t %[1]s @aimux-toast }", pane)
	}
	return fmt.Sprintf("if-shell -F -t %[1]s '#{!=:#{@aimux_status},%[2]s}' { set-option -p -t %[1]s @aimux_started %[3]d ; set-option -p -t %[1]s @aimux_status %[2]s%[4]s }",
		pane, status, time.Now().UnixMilli(), notify)
}

func clearAgent(pane string) {
	if !isPaneID(pane) || os.Getenv("TMUX") == "" {
		return
	}
	tmuxExec("set-option", "-pqu", "-t", pane, "@aimux_status", ";", "set-option", "-pqu", "-t", pane, "@aimux_started")
}

func acknowledge(pane string) {
	if !isPaneID(pane) || os.Getenv("TMUX") == "" {
		return
	}
	tmuxExec("if-shell", "-F", "-t", pane, "#{==:#{@aimux_status},done}", changeStatus(pane, "idle"))
}

func agents() []Agent {
	agents, _ := loadAgents()
	return agents
}

func loadAgents() ([]Agent, error) {
	// One list-panes call keeps count and dashboard refreshes cheap across all
	// sessions. A missing status option marks a pane as unregistered.
	// ponytail: pane_title is supplied by the harness; add hook metadata only if
	// a harness stops setting useful terminal titles.
	const format = "#{pane_id}\t#{?#{&&:#{@aimux_status},#{!:#{pane_dead}}},1,-}\t#{@aimux_status}\t#{session_name}\t#{pane_title}\t#{@aimux_started}\t#{session_name}:#{window_index}.#{pane_index}\t#{pane_current_path}"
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
		// SplitN preserves tabs in the final path field.
		fields := strings.SplitN(line, "\t", 8)
		if len(fields) != 8 || fields[1] == "-" || seen[fields[0]] {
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

func countAgents() string {
	return countSummary(agents())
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
	branch         string
	added, removed int
}

func gitInfo(path string) GitInfo {
	// The picker caches this result by path, so these commands run once per
	// newly observed working directory rather than on every poll.
	branch, _ := cmdExec("git", "-C", path, "branch", "--show-current")
	if len(strings.TrimSpace(string(branch))) == 0 {
		branch, _ = cmdExec("git", "-C", path, "rev-parse", "--short", "HEAD")
	}
	name := strings.TrimSpace(string(branch))
	if name == "" {
		return GitInfo{}
	}
	// show only git tracked changes
	diff, _ := cmdExec("git", "-C", path, "diff", "--no-ext-diff", "--numstat", "HEAD")
	added, removed := parseNumstat(string(diff))
	return GitInfo{name, added, removed}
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
