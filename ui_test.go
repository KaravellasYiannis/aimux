package main

import (
	"encoding/base64"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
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
	p.height = 5
	p.preview = "first row\n2\n3\n4\n5\nlast row"
	for _, follow := range []bool{true, false} {
		p.follow = follow
		view := p.View().Content
		if strings.Contains(view, "last row") != follow || strings.Contains(view, "first row") == follow {
			t.Errorf("wrong preview rows with follow=%t", follow)
		}
	}
}

func TestPickerKeyHelp(t *testing.T) {
	p := newPicker()
	p.inventory = []Agent{{Pane: "%0", Status: "idle", Session: "test"}}
	p.setAgents()
	p.preview = "Agent output"
	question := tea.KeyPressMsg(tea.Key{Code: '?', Text: "?"})
	p.height = 6
	p.preview = "First output\n2\n3\n4\n5\nAgent output"
	lines := strings.Split(ansi.Strip(p.View().Content), "\n")
	if len(lines) != p.height || !strings.Contains(lines[0], "│First output") ||
		!strings.Contains(lines[len(lines)-1], "│Agent output") || strings.Contains(lines[len(lines)-1], "? keys") {
		t.Fatal("the preview should use every row with no key hint")
	}
	model, _ := p.Update(question)
	p = model.(picker)
	view := ansi.Strip(p.View().Content)
	if !strings.Contains(view, "Select agent") || strings.Contains(view, "Agent output") {
		t.Fatal("? should show the key guide in place of the picker")
	}
	model, _ = p.Update(tea.WindowSizeMsg{Width: 55, Height: 5})
	p = model.(picker)
	for range 12 {
		model, _ = p.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyDown}))
		p = model.(picker)
	}
	if !strings.Contains(ansi.Strip(p.View().Content), "Quit picker") {
		t.Fatal("the help guide should scroll on short screens")
	}
	model, cmd := p.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEscape}))
	p = model.(picker)
	if cmd != nil || p.helpOpen || !strings.Contains(ansi.Strip(p.View().Content), "Agent output") {
		t.Fatal("Escape should close help and return to the same preview")
	}
	p.inputMode = true
	model, cmd = p.Update(question)
	if cmd == nil || model.(picker).helpOpen {
		t.Fatal("? in input mode should be forwarded to the agent")
	}
}

func TestPickerProjectLayoutAndAttentionFilter(t *testing.T) {
	p := newPicker()
	p.home = "/home/user"
	p.inventory = []Agent{
		{Pane: "%0", Status: "idle", Path: "/home/user/app", Title: "Idle agent"},
		{Pane: "%1", Status: "blocked", Path: "/home/user/app/sub", Title: "Blocked agent"},
		{Pane: "%2", Status: "done", Path: "/home/user/lib", Title: "Finished agent"},
	}
	p.gitLookups["/home/user/app/sub"] = &GitInfo{root: "/home/user/app", branch: "main"}
	p.setAgents()
	p.preview = "Agent output"
	styled := p.View().Content
	wide := ansi.Strip(styled)
	lines := strings.Split(wide, "\n")
	if !strings.HasPrefix(lines[0], " All 3   Active 2 ") || !strings.HasPrefix(lines[1], "───") ||
		!strings.HasPrefix(styled, selectedTab+" All 3 "+reset) {
		t.Fatalf("expected tabs followed by a divider:\n%s", wide)
	}
	if !strings.Contains(wide, "~/app  2") || !strings.Contains(wide, "    main +0/-0") ||
		strings.Contains(wide, "blocked ·") || strings.Contains(wide, "    idle") ||
		!strings.Contains(lines[0], "│Agent output") || strings.ContainsAny(wide, "┌┐└┘") ||
		strings.Contains(wide, "Preview") {
		t.Fatalf("expected project, branch, and preview output without status text, header, or horizontal borders:\n%s", wide)
	}
	if !strings.Contains(styled, "\x1b[91m") ||
		!strings.Contains(styled, bold+titleColor("%1")) ||
		!strings.Contains(wide, "› • Blocked agent") ||
		!strings.Contains(styled, dim+"·"+reset+" "+titleColor("%0")+"Idle agent"+reset) {
		t.Fatalf("missing title-row markers or foreground colors on the selected row:\n%s", wide)
	}
	listWidth, _, _, _ := p.panelSizes()
	selStyle := ansi.Style{}.BackgroundColor(p.selectionBg()).String()
	for _, line := range strings.Split(styled, "\n")[3:5] {
		list, _, _ := strings.Cut(line, dim+"│")
		if ansi.StringWidth(list) != listWidth+1 || !strings.HasSuffix(list, " "+reset) ||
			strings.LastIndex(list, selStyle) < strings.LastIndex(strings.TrimSuffix(list, reset), reset) {
			t.Fatalf("selection background must reach the preview border: %q", line)
		}
	}

	model, _ := p.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyTab}))
	p = model.(picker)
	p.width = 55
	narrow := ansi.Strip(p.View().Content)
	if !p.activeOnly || len(p.agents) != 2 || p.selectedPane() != "%1" || p.preview != "Agent output" {
		t.Fatal("filter did not keep the selected agent and its preview")
	}
	if strings.Contains(narrow, "Idle agent") || !strings.Contains(narrow, "Active 2") ||
		strings.Contains(strings.Split(narrow, "\n")[0], "Preview") || !strings.Contains(narrow, "Agent output") {
		t.Fatalf("unexpected stacked layout:\n%s", narrow)
	}
	p.inputMode = true
	p.inventory[1].Status = "working"
	p.setAgents()
	if p.selectedPane() != "%1" {
		t.Fatal("filter interrupted input when the selected agent started working")
	}
	p.inventory[1].Status = "idle"
	p.setAgents()
	p.inputBusy = true
	model, _ = p.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEscape}))
	p = model.(picker)
	p.setAgents()
	if p.selectedPane() != "%1" {
		t.Fatal("filter interrupted in-flight input after exiting input mode")
	}
	model, _ = p.Update(inputMsg{pane: "%1"})
	p = model.(picker)
	p.setAgents()
	if p.selectedPane() != "%2" {
		t.Fatal("filter kept the idle agent after input finished")
	}
}

func TestPickerSearch(t *testing.T) {
	p := newPicker()
	p.home = "/home/user"
	p.inventory = []Agent{
		{Pane: "%0", Status: "idle", Path: "/home/user/alpha", Title: "Fix parser"},
		{Pane: "%1", Status: "blocked", Path: "/home/user/beta", Title: "Build jacket"},
		{Pane: "%2", Status: "done", Path: "/home/user/gamma", Title: "Write docs"},
	}
	p.gitLookups["/home/user/gamma"] = &GitInfo{root: "/home/user/gamma", branch: "feat/search"}
	p.setAgents()
	p.cursor = 2

	model, _ := p.Update(tea.KeyPressMsg(tea.Key{Code: '/', Text: "/"}))
	p = model.(picker)
	if !p.searching || p.selectedPane() != "%2" {
		t.Fatalf("expected search mode preserving selection, got searching=%t pane=%q", p.searching, p.selectedPane())
	}
	view := p.View()
	lines := strings.Split(ansi.Strip(view.Content), "\n")
	if len(lines) < 3 || !strings.HasPrefix(lines[2], "Search › ") {
		t.Fatalf("expected search bar on row 2:\n%s", ansi.Strip(view.Content))
	}
	if view.Cursor == nil || view.Cursor.X != 9 || view.Cursor.Y != 2 {
		t.Fatalf("expected cursor at (9, 2), got %+v", view.Cursor)
	}

	for _, r := range "j" {
		model, _ = p.Update(tea.KeyPressMsg(tea.Key{Code: r, Text: string(r)}))
		p = model.(picker)
	}
	if p.search != "j" || len(p.agents) != 1 || p.selectedPane() != "%1" {
		t.Fatalf("printable j should filter instead of moving cursor: search=%q agents=%+v", p.search, p.agents)
	}

	model, _ = p.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyBackspace}))
	p = model.(picker)
	if p.search != "" || len(p.agents) != 3 {
		t.Fatalf("backspace should clear query and restore all agents: search=%q len=%d", p.search, len(p.agents))
	}

	model, _ = p.Update(tea.PasteMsg{Content: "feat/search\n"})
	p = model.(picker)
	if p.search != "feat/search" || len(p.agents) != 1 || p.selectedPane() != "%2" {
		t.Fatalf("paste should match git branch: search=%q agents=%+v", p.search, p.agents)
	}

	model, _ = p.Update(tea.KeyPressMsg(tea.Key{Code: 'z', Text: "z"}))
	p = model.(picker)
	if len(p.agents) != 0 || !strings.Contains(ansi.Strip(p.View().Content), "No matching agents") {
		t.Fatalf("expected empty search message:\n%s", ansi.Strip(p.View().Content))
	}

	p.previewBusy = false
	model, cmd := p.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEscape}))
	p = model.(picker)
	if p.searching || p.search != "" || p.selectedPane() != "%2" || cmd == nil {
		t.Fatalf("esc should exit search and restore pre-search selection: searching=%t pane=%q cmd=%v", p.searching, p.selectedPane(), cmd)
	}

	model, _ = p.Update(tea.KeyPressMsg(tea.Key{Code: '/', Text: "/"}))
	p = model.(picker)
	model, _ = p.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyUp}))
	p = model.(picker)
	if p.selectedPane() != "%1" {
		t.Fatalf("up arrow should move selection while searching, got %q", p.selectedPane())
	}
	model, _ = p.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyDown}))
	p = model.(picker)
	if p.selectedPane() != "%2" {
		t.Fatalf("down arrow should move selection while searching, got %q", p.selectedPane())
	}
	model, _ = p.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEscape}))
	p = model.(picker)

	p.width = 40
	model, _ = p.Update(tea.KeyPressMsg(tea.Key{Code: '/', Text: "/"}))
	p = model.(picker)
	longQuery := "abcdefghijklmnopqrstuvwxyz0123456789"
	model, _ = p.Update(tea.PasteMsg{Content: longQuery})
	p = model.(picker)
	view = p.View()
	searchRow := strings.Split(ansi.Strip(view.Content), "\n")[2]
	if !strings.Contains(searchRow, "56789") || strings.Contains(searchRow, "abcd") {
		t.Fatalf("expected search bar to show trailing visible suffix, got %q", searchRow)
	}
	if view.Cursor == nil || view.Cursor.Y != 2 || view.Cursor.X >= 40 {
		t.Fatalf("cursor out of bounds for long query: %+v", view.Cursor)
	}
}

func TestPickerActiveOrdersAgentsByStatus(t *testing.T) {
	p := newPicker()
	p.inventory = []Agent{
		{Pane: "%0", Status: "working", Session: "alpha"},
		{Pane: "%1", Status: "done", Session: "alpha"},
		{Pane: "%2", Status: "blocked", Session: "zulu"},
		{Pane: "%3", Status: "idle", Session: "alpha"},
		{Pane: "%4", Status: "blocked", Session: "alpha"},
	}
	p.setAgents()
	model, _ := p.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyTab}))
	p = model.(picker)
	want := []string{"%4", "%2", "%1", "%0"}
	if !slices.EqualFunc(p.agents, want, func(agent Agent, pane string) bool { return agent.Pane == pane }) {
		t.Fatalf("Active should show blocked, done, then working across projects: %+v", p.agents)
	}
	if !strings.HasPrefix(p.View().Content, " All 5  "+selectedTab+" Active 4 "+reset) {
		t.Fatal("the selected Active tab should include working agents")
	}
}

func TestPickerJumpToFirstAndLast(t *testing.T) {
	p := newPicker()
	p.inventory = []Agent{
		{Pane: "%0", Status: "idle", Session: "app"},
		{Pane: "%1", Status: "idle", Session: "app"},
	}
	p.setAgents()
	press := func(key rune) tea.Cmd {
		model, cmd := p.Update(tea.KeyPressMsg(tea.Key{Code: key, Text: string(key)}))
		p = model.(picker)
		return cmd
	}
	if press('G') == nil || p.selectedPane() != "%1" {
		t.Fatal("G should select the last agent and refresh its preview")
	}
	model, _ := p.Update(previewMsg{pane: "%1", content: "Last agent output"})
	p = model.(picker)
	press('g')
	press('x')
	if press('g') != nil || p.selectedPane() != "%1" || p.preview == "" {
		t.Fatal("a single g or an interrupted gg should leave the selection alone")
	}
	model, _ = p.Update(inventoryMsg{agents: p.inventory})
	p = model.(picker)
	if press('g') == nil || p.selectedPane() != "%0" || p.preview != "" {
		t.Fatal("gg should select the first agent and refresh its preview")
	}
}

func TestPickerClickSelectsVisibleAgent(t *testing.T) {
	p := newPicker()
	p.height = 8
	p.inventory = []Agent{
		{Pane: "%0", Status: "idle", Path: "/app", Title: "First"},
		{Pane: "%1", Status: "idle", Path: "/app", Title: "Second"},
		{Pane: "%2", Status: "idle", Path: "/app", Title: "Third"},
		{Pane: "%3", Status: "idle", Path: "/app", Title: "Fourth"},
	}
	p.gitLookups["/app"] = &GitInfo{root: "/app", branch: "main"}
	p.setAgents()
	click := func(x, y int) tea.MouseClickMsg {
		return tea.MouseClickMsg(tea.Mouse{X: x, Y: y, Button: tea.MouseLeft})
	}
	if p.View().OnMouse(click(4, 2)) != nil {
		t.Fatal("clicking a project heading selected an agent")
	}
	p.cursor = 3
	p.preview = "Fourth pane output"
	view := p.View()
	if view.OnMouse(click(40, 2)) != nil {
		t.Fatal("clicking the preview selected an agent")
	}
	listWidth, _, _, _ := p.panelSizes()
	cmd := view.OnMouse(click(listWidth, 2))
	if cmd == nil {
		t.Fatal("clicking the right edge of a visible details row did not select its agent")
	}
	model, capture := p.Update(cmd())
	p = model.(picker)
	if p.selectedPane() != "%1" || p.preview != "" || capture == nil {
		t.Fatalf("click should select the second pane and refresh its preview, got %q", p.selectedPane())
	}
}

func TestPickerWorkingSweep(t *testing.T) {
	p := newPicker()
	p.width = 90
	agents := []Agent{
		{Pane: "%0", Status: "working", Path: "/app", Title: "界👩‍💻 selected"},
		{Pane: "%1", Status: "working", Path: "/app", Title: "Other working agent"},
		{Pane: "%2", Status: "idle", Path: "/app", Title: "Idle agent"},
	}
	p.gitLookups["/app"] = &GitInfo{root: "/app", branch: "main"}
	model, _ := p.Update(tea.BackgroundColorMsg{Color: ansi.XParseColor("#282a36")})
	p = model.(picker)
	model, _ = p.Update(tea.ForegroundColorMsg{Color: ansi.XParseColor("#f8f8f2")})
	p = model.(picker)
	model, _ = p.Update(inventoryMsg{agents: agents})
	p = model.(picker)
	if !p.sweepPending {
		t.Fatal("visible working agents did not start the sweep")
	}
	model, cmd := p.Update(sweepTick(time.UnixMilli(1400)))
	p = model.(picker)
	if cmd == nil || !p.sweepPending {
		t.Fatal("the sweep did not schedule its next frame")
	}
	width, _, _, _ := p.panelSizes()
	lines := strings.Split(p.View().Content, "\n")
	selStyle := ansi.Style{}.BackgroundColor(p.selectionBg()).String()
	selectedPeak := ansi.Style{}.BackgroundColor(ansi.RGBColor{R: 64, G: 64, B: 69}).String()
	workingPeak := ansi.Style{}.BackgroundColor(ansi.RGBColor{R: 54, G: 54, B: 58}).String()
	for i, peak := range []string{selectedPeak, selectedPeak, workingPeak, workingPeak} {
		list, preview, _ := strings.Cut(lines[3+i], dim+"│")
		if !strings.HasSuffix(list, " "+reset) || ansi.StringWidth(list) != width+1 ||
			!strings.Contains(list, peak) || strings.Contains(preview, peak) {
			t.Fatalf("row %d: sweep must cover the list and stop before the preview: %q", i, lines[3+i])
		}
		if i == 0 && !strings.HasPrefix(list, bold+selStyle) {
			t.Fatalf("row %d: sweep lost the bold selection background: %q", i, list)
		}
		if i == 1 && !strings.HasPrefix(list, selStyle) {
			t.Fatalf("row %d: sweep lost the selection background: %q", i, list)
		}
	}
	if !strings.HasPrefix(ansi.Strip(lines[3]), "› ") || !strings.Contains(ansi.Strip(lines[3]), agents[0].Title) ||
		!strings.Contains(lines[3], titleColor("%0")) || strings.Contains(lines[7], "\x1b[48;") {
		t.Fatal("sweep changed the selection marker, title, foreground, or idle row")
	}

	p.sweepAt = time.UnixMilli(2100)
	for _, line := range strings.Split(p.View().Content, "\n")[5:7] {
		list, _, _ := strings.Cut(line, dim+"│")
		lastColor := strings.LastIndex(list, "\x1b[48;")
		if lastColor < 0 || !strings.HasPrefix(list[lastColor:], workingPeak) {
			t.Fatalf("the sweep should reach the cell beside the preview border: %q", list)
		}
	}

	p.sweepAt = time.UnixMilli(0)
	for _, line := range strings.Split(p.View().Content, "\n")[5:7] {
		list, _, _ := strings.Cut(line, dim+"│")
		if !strings.HasSuffix(list, " "+reset) || strings.Contains(list, "\x1b[48;") {
			t.Fatalf("the working block must use the popup background between passes: %q", list)
		}
	}

	model, _ = p.Update(tea.WindowSizeMsg{Width: 90, Height: 2})
	p = model.(picker)
	model, cmd = p.Update(sweepTick(time.UnixMilli(1450)))
	p = model.(picker)
	if cmd != nil || p.sweepPending || !p.sweepAt.IsZero() {
		t.Fatal("a pending tick kept animating offscreen rows")
	}
	model, cmd = p.Update(tea.WindowSizeMsg{Width: 90, Height: 24})
	p = model.(picker)
	if cmd == nil || !p.sweepPending {
		t.Fatal("showing working rows did not restart the sweep")
	}
	model, _ = p.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyTab}))
	p = model.(picker)
	if p.sweepAt.IsZero() {
		t.Fatal("the Active tab stopped animating visible working rows")
	}
	agents[0].Status, agents[1].Status = "idle", "done"
	model, _ = p.Update(inventoryMsg{agents: agents})
	if !model.(picker).sweepAt.IsZero() {
		t.Fatal("the sweep kept running after the last working agent stopped")
	}
}

func TestPickerStatusGlow(t *testing.T) {
	p := newPicker()
	p.width = 90
	agents := []Agent{
		{Pane: "%0", Status: "done", Session: "app", Title: "Finished agent"},
		{Pane: "%1", Status: "blocked", Session: "app", Title: "Blocked agent"},
		{Pane: "%2", Status: "idle", Session: "app", Title: "Idle agent"},
	}
	model, _ := p.Update(tea.BackgroundColorMsg{Color: ansi.XParseColor("#282a36")})
	p = model.(picker)
	model, _ = p.Update(tea.ForegroundColorMsg{Color: ansi.XParseColor("#f8f8f2")})
	p = model.(picker)
	model, _ = p.Update(inventoryMsg{agents: agents})
	p = model.(picker)

	lines := strings.Split(p.View().Content, "\n")
	selStyle := ansi.Style{}.BackgroundColor(p.selectionBg()).String()

	doneList, donePreview, _ := strings.Cut(lines[3], dim+"│")
	if !strings.HasPrefix(doneList, bold+"\x1b[48;") || strings.Contains(donePreview, "\x1b[48;") ||
		strings.LastIndex(doneList, selStyle) < strings.LastIndex(strings.TrimSuffix(doneList, reset), reset) {
		t.Fatalf("selected done row must glow on the left and fade to selection background: %q", lines[3])
	}
	blockedList, blockedPreview, _ := strings.Cut(lines[4], dim+"│")
	if !strings.HasPrefix(blockedList, "\x1b[48;") || !strings.Contains(blockedList, "\x1b[49m") ||
		strings.Contains(blockedPreview, "\x1b[48;") {
		t.Fatalf("unselected blocked row must glow on the left and fade to default background: %q", lines[4])
	}
	if strings.Contains(lines[5], "\x1b[48;") {
		t.Fatalf("idle row must not be tinted: %q", lines[5])
	}

	p.background = nil
	lines = strings.Split(p.View().Content, "\n")
	if !strings.HasPrefix(lines[3], bold+"\x1b[48;") || strings.Contains(lines[4], "\x1b[48;") {
		t.Fatalf("nil background should keep selected glow and skip unselected glow: done=%q blocked=%q", lines[3], lines[4])
	}

	base := ansi.XParseColor("#282a36")
	for _, width := range []int{0, 1, 2, 5, 10, 40} {
		line := fit("• Blocked agent", width)
		out := glowRow(line, width, base, glowColors["blocked"], false)
		if ansi.StringWidth(out) != width {
			t.Fatalf("width %d: glowRow changed visible width to %d", width, ansi.StringWidth(out))
		}
		if width >= 2 && !strings.Contains(out, "\x1b[49m") {
			t.Fatalf("width %d: unselected glowRow should fade back to default background: %q", width, out)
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
