package main

import (
	"crypto/rand"
	"fmt"
	"hash/fnv"
	"image/color"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	reset = "\x1b[0m"
	green = "\x1b[32m"
	red   = "\x1b[31m"
	dim   = "\x1b[2m"
	bold  = "\x1b[1m"
)

const pickerKeys = `Picker keys

↑ / ↓, k / j, click   Select agent
/                      Search agents
Tab / Shift+Tab, ← / →  Switch filter
gg / G                 Select first / last agent
Enter                  Jump to pane
Ctrl+U / Ctrl+D        Scroll preview
Ctrl+S                 Mark done as seen
Ctrl+X                 Kill selected pane
i                      Enter input mode
Esc                    Exit input mode
q / Esc / Ctrl+C       Quit picker`

var (
	selectedBackground = ansi.RGBColor{R: 42, G: 42, B: 42}
	glowColors         = map[string]ansi.RGBColor{
		"blocked": {R: 239, G: 108, B: 108},
		"done":    {R: 158, G: 231, B: 122},
		"working": {R: 235, G: 208, B: 107},
	}
	selectedTab        = ansi.Style{}.Bold().ForegroundColor(ansi.Black).BackgroundColor(ansi.RGBColor{R: 93, G: 149, B: 230}).String()
	searchPrompt       = ansi.Style{}.Bold().ForegroundColor(ansi.Cyan).String()
	titleColors        = [...]ansi.RGBColor{
		{R: 223, G: 216, B: 165},
		{R: 217, G: 185, B: 206},
		{R: 193, G: 188, B: 220},
		{R: 173, G: 209, B: 213},
		{R: 227, G: 187, B: 168},
		{R: 180, G: 196, B: 223},
	}
	workingFrames = [...]string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
)

type picker struct {
	inventory     []Agent
	agents        []Agent
	cursor        int
	width, height int
	activeOnly    bool
	pendingG      bool
	home          string
	helpOpen        bool
	helpTop         int
	searching       bool
	search          string
	browseSelection string

	gitLookups map[string]*GitInfo

	preview                        string
	previewTop                     int
	follow, previewBusy, inputMode bool
	inputBusy                      bool
	inputQueue                     []tea.Cmd

	background   color.Color
	foreground   color.Color
	sweepAt      time.Time
	sweepPending bool

	err error
}

type inventoryMsg struct {
	agents []Agent
	err    error
}

type selectAgentMsg string
type sweepTick time.Time
type popupColorsMsg struct{ background, foreground color.Color }

type (
	inventoryTick struct{}
	previewMsg    struct {
		pane, content string
		err           error
	}
)

type (
	previewTick struct{}
	gitMsg      struct {
		path string
		info GitInfo
	}
)

type (
	switchMsg struct{ err error }
	inputMsg  struct {
		pane string
		err  error
	}
)

func pick() error {
	final, err := tea.NewProgram(newPicker()).Run()
	if err != nil {
		return err
	}
	return final.(picker).err
}

func newPicker() picker {
	home, _ := os.UserHomeDir()
	return picker{
		width: 100, height: 24, home: home, gitLookups: map[string]*GitInfo{}, follow: true,
		foreground: ansi.RGBColor{R: 228, G: 228, B: 228},
	}
}

func (p picker) Init() tea.Cmd {
	if os.Getenv("AIMUX_CLIENT") != "" {
		return tea.Batch(loadInventoryCmd, loadPopupColors)
	}
	return tea.Batch(loadInventoryCmd, tea.RequestBackgroundColor, tea.RequestForegroundColor)
}

func loadPopupColors() tea.Msg {
	client := os.Getenv("AIMUX_CLIENT")
	// shortcut: tmux 3.8 popups do not answer color queries; use pane colors for default popup colors.
	out, err := tmuxExec("display-message", "-c", client, "-p", "#{E:popup-style}|#{pane_bg}|#{pane_fg}")
	if err != nil {
		return nil
	}
	parts := strings.SplitN(strings.TrimSpace(string(out)), "|", 3)
	if len(parts) != 3 {
		return nil
	}
	background, foreground := parts[1], parts[2]
	for style := range strings.SplitSeq(parts[0], ",") {
		key, value, _ := strings.Cut(strings.TrimSpace(style), "=")
		if value == "default" {
			continue
		}
		switch key {
		case "bg":
			background = value
		case "fg":
			foreground = value
		}
	}
	return popupColorsMsg{ansi.XParseColor(background), ansi.XParseColor(foreground)}
}

func loadInventoryCmd() tea.Msg {
	agents, err := loadAgents()
	return inventoryMsg{agents, err}
}

func inventoryTickCmd() tea.Cmd {
	return tea.Tick(500*time.Millisecond, func(time.Time) tea.Msg { return inventoryTick{} })
}

func captureCmd(pane string) tea.Cmd {
	return func() tea.Msg {
		out, err := tmuxExec("capture-pane", "-p", "-e", "-S", "-200", "-t", pane)
		return previewMsg{pane, string(out), err}
	}
}

func previewTickCmd(inputMode bool) tea.Cmd {
	delay := 300 * time.Millisecond
	if inputMode {
		delay = 100 * time.Millisecond
	}
	return tea.Tick(delay, func(time.Time) tea.Msg { return previewTick{} })
}

func gitCmd(path string) tea.Cmd {
	return func() tea.Msg { return gitMsg{path, gitInfo(path)} }
}

func switchPaneCmd(pane string) tea.Cmd {
	return func() tea.Msg {
		args := []string{"switch-client", "-t", pane}
		if client := os.Getenv("AIMUX_CLIENT"); client != "" {
			args = append(args, "-c", client)
		}
		_, err := tmuxExec(args...)
		if err == nil {
			err = acknowledge(pane)
		}
		return switchMsg{err}
	}
}

func killPane(pane string) tea.Cmd {
	return func() tea.Msg {
		_, err := tmuxExec("kill-pane", "-t", pane)
		if err != nil {
			return switchMsg{err}
		}
		return nil
	}
}

func sendKeyCmd(pane, key string, literal bool) tea.Cmd {
	return func() tea.Msg {
		args := []string{"send-keys", "-t", pane}
		if literal {
			args = append(args, "-l")
			if before, ok := strings.CutSuffix(key, ";"); ok {
				key = before + `\;`
			}
		}
		_, err := tmuxExec(append(args, key)...)
		return inputMsg{pane: pane, err: err}
	}
}

func pasteCmd(pane, content string) tea.Cmd {
	return func() tea.Msg {
		buffer := "aimux-" + rand.Text()
		_, err := cmdExec("tmux", strings.NewReader(content),
			"load-buffer", "-b", buffer, "-", ";", "paste-buffer", "-b", buffer, "-t", pane, "-p", "-d")
		if err != nil {
			tmuxExec("delete-buffer", "-b", buffer)
		}
		return inputMsg{pane: pane, err: err}
	}
}

func (p picker) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	hadError := p.err != nil
	p, cmd := p.update(message)
	layoutChanged := hadError != (p.err != nil)
	switch msg := message.(type) {
	case tea.WindowSizeMsg, tea.KeyPressMsg, selectAgentMsg, inventoryMsg, gitMsg, tea.BackgroundColorMsg, popupColorsMsg:
		layoutChanged = true
	case sweepTick:
		p.sweepPending = false
		if !p.sweepAt.IsZero() {
			p.sweepAt = time.Time(msg)
		}
	}
	if layoutChanged {
		width, height, _, _ := p.panelSizes()
		if p.helpOpen || width == 0 || !slices.ContainsFunc(p.agentList(width, height), func(row agentListRow) bool {
			return row.status == "working" && (row.selected || p.background != nil)
		}) {
			p.sweepAt = time.Time{}
		} else if p.sweepAt.IsZero() {
			p.sweepAt = time.Now()
		}
	}
	if !p.sweepAt.IsZero() && !p.sweepPending {
		p.sweepPending = true
		cmd = tea.Batch(cmd, tea.Tick(50*time.Millisecond, func(at time.Time) tea.Msg { return sweepTick(at) }))
	}
	return p, cmd
}

func (p picker) update(message tea.Msg) (picker, tea.Cmd) {
	switch msg := message.(type) {
	case tea.WindowSizeMsg:
		p.width, p.height = msg.Width, msg.Height
	case tea.BackgroundColorMsg:
		p.background = msg.Color
	case tea.ForegroundColorMsg:
		p.foreground = msg.Color
	case popupColorsMsg:
		if msg.background != nil {
			p.background = msg.background
		}
		if msg.foreground != nil {
			p.foreground = msg.foreground
		}
	case tea.KeyPressMsg:
		return p.updateKey(msg)
	case selectAgentMsg:
		p.pendingG = false
		if !p.helpOpen && !p.inputMode && !p.inputBusy {
			for i, agent := range p.agents {
				if agent.Pane == string(msg) && i != p.cursor {
					p.cursor = i
					p.resetPreview()
					cmd := p.requestPreview()
					return p, cmd
				}
			}
		}
	case tea.PasteMsg:
		if pane := p.selectedPane(); p.inputMode && pane != "" && msg.Content != "" {
			cmd := p.enqueueInput(pasteCmd(pane, msg.Content))
			return p, cmd
		}
		if p.searching && msg.Content != "" {
			if text := pickerText(msg.Content); text != "" {
				before := p.selectedPane()
				p.search += text
				p.applySearch()
				if p.selectedPane() != before {
					p.resetPreview()
					return p, p.requestPreview()
				}
			}
		}
	case inventoryTick:
		return p, loadInventoryCmd
	case inventoryMsg:
		cmd := p.finishInventory(msg)
		return p, cmd
	case previewTick:
		cmd := p.requestPreview()
		return p, cmd
	case previewMsg:
		cmd := p.finishPreview(msg)
		return p, cmd
	case inputMsg:
		if msg.pane == p.selectedPane() {
			p.err = msg.err
			if msg.err != nil {
				p.inputQueue = nil
			}
		}
		p.inputBusy = false
		cmd := p.nextInput()
		return p, cmd
	case gitMsg:
		p.gitLookups[msg.path] = &msg.info
		p.setAgents()
	case error:
		p.err = msg
	case switchMsg:
		p.err = msg.err
		return p, tea.Quit
	}
	return p, nil
}

func (p *picker) finishInventory(msg inventoryMsg) tea.Cmd {
	p.err = msg.err
	if msg.err != nil {
		return inventoryTickCmd()
	}
	cmds := []tea.Cmd{inventoryTickCmd()}
	selected := p.selectedPane()
	p.inventory = msg.agents
	p.setAgents()
	for _, agent := range msg.agents {
		if _, started := p.gitLookups[agent.Path]; agent.Path != "" && !started {
			p.gitLookups[agent.Path] = nil
			cmds = append(cmds, gitCmd(agent.Path))
		}
	}
	if p.selectedPane() != selected {
		p.resetPreview()
		cmds = append(cmds, p.requestPreview())
	}
	return tea.Batch(cmds...)
}

func (p *picker) finishPreview(msg previewMsg) tea.Cmd {
	p.previewBusy = false
	if msg.pane != p.selectedPane() {
		return p.requestPreview()
	}
	if msg.err != nil {
		p.err = msg.err
	} else if msg.content != p.preview {
		p.preview = msg.content
		p.err = nil
	}
	return previewTickCmd(p.inputMode)
}

func (p picker) updateKey(msg tea.KeyPressMsg) (picker, tea.Cmd) {
	key := msg.String()
	previousG := p.pendingG
	p.pendingG = false
	if p.inputMode {
		if key == "esc" {
			p.inputMode = false
			return p, nil
		}
		if pane := p.selectedPane(); pane != "" {
			if key, literal := inputKey(msg); key != "" {
				cmd := p.enqueueInput(sendKeyCmd(pane, key, literal))
				return p, cmd
			}
		}
		return p, nil
	}
	if key == "ctrl+c" {
		return p, tea.Quit
	}
	if p.helpOpen {
		switch key {
		case "?", "esc", "q":
			p.helpOpen = false
		case "up", "k":
			p.helpTop = max(0, min(p.helpTop, p.helpMaxTop(p.helpLines()))-1)
		case "down", "j":
			p.helpTop = min(p.helpTop+1, p.helpMaxTop(p.helpLines()))
		}
		return p, nil
	}

	before := p.selectedPane()
	if p.searching {
		switch key {
		case "esc":
			restore := p.browseSelection
			p.searching, p.search, p.browseSelection = false, "", ""
			p.setAgents()
			if restore != "" {
				for i, agent := range p.agents {
					if agent.Pane == restore {
						p.cursor = i
						break
					}
				}
			}
		case "up":
			if p.cursor > 0 {
				p.cursor--
			}
		case "down":
			if p.cursor < len(p.agents)-1 {
				p.cursor++
			}
		case "ctrl+u":
			p.scrollPreview(-max(1, p.bodyHeight()/2))
		case "ctrl+d":
			p.scrollPreview(max(1, p.bodyHeight()/2))
		case "enter":
			if before != "" {
				return p, switchPaneCmd(before)
			}
		case "backspace":
			if len(p.search) > 0 {
				_, size := utf8.DecodeLastRuneInString(p.search)
				p.search = p.search[:len(p.search)-size]
				p.applySearch()
			}
		default:
			if text := plainTextKey(msg); text != "" {
				p.search += text
				p.applySearch()
			}
		}
		if p.selectedPane() != before {
			p.resetPreview()
			return p, p.requestPreview()
		}
		return p, nil
	}
	switch key {
	case "?":
		p.helpOpen, p.helpTop = true, 0
	case "/":
		p.browseSelection = before
		p.searching, p.search = true, ""
	case "q", "esc":
		return p, tea.Quit
	case "tab", "shift+tab", "left", "right":
		p.activeOnly = !p.activeOnly
		p.setAgents()
	case "i":
		if before != "" {
			p.inputMode = true
		}
	case "j", "down":
		if p.cursor < len(p.agents)-1 {
			p.cursor++
		}
	case "k", "up":
		if p.cursor > 0 {
			p.cursor--
		}
	case "ctrl+x":
		if before != "" {
			return p, killPane(before)
		}
	case "g":
		if previousG {
			p.cursor = 0
		} else {
			p.pendingG = true
		}
	case "G":
		if n := len(p.agents); n > 0 {
			p.cursor = n - 1
		}
	case "ctrl+u":
		p.scrollPreview(-max(1, p.bodyHeight()/2))
	case "ctrl+d":
		p.scrollPreview(max(1, p.bodyHeight()/2))
	case "ctrl+s":
		if before != "" && p.agents[p.cursor].Status == "done" {
			return p, func() tea.Msg {
				return updateSessionStatus(before, "", "seen")
			}
		}
	case "enter":
		if before != "" {
			return p, switchPaneCmd(before)
		}
	}
	if p.selectedPane() != before {
		p.resetPreview()
		cmd := p.requestPreview()
		return p, cmd
	}
	return p, nil
}

func inputKey(msg tea.KeyPressMsg) (string, bool) {
	switch msg.String() {
	case "enter":
		return "Enter", false
	case "backspace":
		return "BSpace", false
	case "tab":
		return "Tab", false
	case "up":
		return "Up", false
	case "down":
		return "Down", false
	case "left":
		return "Left", false
	case "right":
		return "Right", false
	case "ctrl+c":
		return "C-c", false
	}
	key := msg.Key()
	if key.Text != "" {
		return key.Text, true
	}
	const textMods = tea.ModShift | tea.ModCapsLock | tea.ModNumLock | tea.ModScrollLock
	if key.Mod&^textMods == 0 && unicode.IsPrint(key.Code) {
		return string(key.Code), true
	}
	return "", false
}

func (p *picker) enqueueInput(cmd tea.Cmd) tea.Cmd {
	// Bubble Tea runs commands concurrently; Enter must not overtake a dialog choice.
	p.inputQueue = append(p.inputQueue, cmd)
	return p.nextInput()
}

func (p *picker) nextInput() tea.Cmd {
	if p.inputBusy || len(p.inputQueue) == 0 {
		return nil
	}
	cmd := p.inputQueue[0]
	p.inputQueue[0] = nil
	p.inputQueue = p.inputQueue[1:]
	p.inputBusy = true
	return cmd
}

func (p *picker) requestPreview() tea.Cmd {
	pane := p.selectedPane()
	if pane == "" || p.previewBusy {
		return nil
	}
	p.previewBusy = true
	return captureCmd(pane)
}

func (p *picker) resetPreview() {
	p.preview, p.previewTop, p.follow = "", 0, true
	p.inputMode, p.inputQueue = false, nil
}

func (p picker) selectedPane() string {
	if p.cursor < 0 || p.cursor >= len(p.agents) {
		return ""
	}
	return p.agents[p.cursor].Pane
}

func showsInActive(agent Agent) bool {
	return agent.Status == "blocked" || agent.Status == "done" || agent.Status == "working"
}

func (p picker) project(agent Agent) string {
	if info := p.gitLookups[agent.Path]; info != nil && info.root != "" {
		return info.root
	}
	if agent.Path != "" {
		return agent.Path
	}
	return agent.Session
}

func plainTextKey(msg tea.KeyPressMsg) string {
	key := msg.Key()
	if key.Text != "" && key.Mod&(tea.ModCtrl|tea.ModAlt) == 0 {
		return key.Text
	}
	const textMods = tea.ModShift | tea.ModCapsLock | tea.ModNumLock | tea.ModScrollLock
	if key.Mod&^textMods == 0 && unicode.IsPrint(key.Code) {
		return string(key.Code)
	}
	return ""
}

func (p *picker) applySearch() {
	p.setAgents()
	p.cursor = 0
}

func (p picker) matchesSearch(agent Agent, query string) bool {
	if query == "" {
		return true
	}
	if strings.Contains(strings.ToLower(agent.Title), query) ||
		strings.Contains(strings.ToLower(agent.Target), query) ||
		strings.Contains(strings.ToLower(agent.Session), query) ||
		strings.Contains(strings.ToLower(agent.Path), query) ||
		strings.Contains(strings.ToLower(p.project(agent)), query) ||
		strings.Contains(strings.ToLower(agent.Pane), query) ||
		strings.Contains(strings.ToLower(agent.Status), query) {
		return true
	}
	if info := p.gitLookups[agent.Path]; info != nil && info.branch != "" {
		return strings.Contains(strings.ToLower(info.branch), query)
	}
	return false
}

func (p *picker) setAgents() {
	selected := p.selectedPane()
	keepInputPane := p.inputMode || p.inputBusy
	query := strings.ToLower(p.search)
	p.agents = p.agents[:0]
	for _, agent := range p.inventory {
		if (!p.activeOnly || showsInActive(agent) || (keepInputPane && agent.Pane == selected)) &&
			(!p.searching || p.matchesSearch(agent, query)) {
			p.agents = append(p.agents, agent)
		}
	}
	slices.SortStableFunc(p.agents, func(a, b Agent) int {
		byStatus := p.statusRank(a.Status) - p.statusRank(b.Status)
		if p.activeOnly && byStatus != 0 {
			return byStatus
		}
		if order := strings.Compare(p.project(a), p.project(b)); order != 0 {
			return order
		}
		return byStatus
	})
	p.cursor = min(p.cursor, max(0, len(p.agents)-1))
	for i, agent := range p.agents {
		if agent.Pane == selected {
			p.cursor = i
			return
		}
	}
}

func (p *picker) scrollPreview(delta int) {
	lines := previewLines(p.preview)
	maxTop := max(0, len(lines)-p.bodyHeight())
	if p.follow {
		p.previewTop = maxTop
		p.follow = false
	}
	p.previewTop = max(0, min(maxTop, p.previewTop+delta))
	if p.previewTop == maxTop && delta > 0 {
		p.follow = true
	}
}

func (p picker) panelSizes() (listWidth, listHeight, previewWidth, previewHeight int) {
	available := max(0, p.height)
	if p.err != nil {
		available = max(0, available-1)
	}
	if p.width >= 76 {
		listWidth = min(36, p.width/3)
		return listWidth, available, p.width - listWidth - 1, available
	}
	listHeight = min(max(0, available-1), max(5, available*2/5))
	return p.width, listHeight, p.width, available - listHeight
}

func (p picker) bodyHeight() int {
	_, _, _, preview := p.panelSizes()
	return preview
}

func (p picker) View() tea.View {
	if p.helpOpen {
		return p.helpView()
	}
	listWidth, listHeight, previewWidth, previewHeight := p.panelSizes()
	list := p.agentList(listWidth, listHeight)
	preview := p.previewPanel(previewWidth, previewHeight)
	sideBySide := listWidth < p.width
	rowWidth := listWidth
	if sideBySide {
		rowWidth++
	}
	selBg := p.selectionBg()
	selStyle := ansi.Style{}.BackgroundColor(selBg).String()
	lines := make([]string, len(list))
	for i, row := range list {
		line := fit(ansi.Truncate(row.text, listWidth, "…"), rowWidth)
		base := p.background
		if row.selected {
			base = selBg
		}
		accent, hasGlow := glowColors[row.status]
		switch {
		case row.status == "working" && !p.sweepAt.IsZero() && base != nil:
			line = sweepRow(line, rowWidth, p.sweepAt, base, accent, row.selected)
		case hasGlow && row.status != "working" && base != nil:
			line = glowRow(line, rowWidth, base, accent, row.selected)
		case row.selected:
			line = selStyle + strings.ReplaceAll(line, reset, reset+selStyle) + reset
		}
		lines[i] = line
		if sideBySide {
			lines[i] += preview[i]
		}
	}
	if !sideBySide {
		lines = append(lines, preview...)
	}
	if p.err != nil {
		lines = append(lines, fit(p.err.Error(), p.width))
	}
	view := tea.NewView(strings.Join(lines[:min(len(lines), max(0, p.height))], "\n"))
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion
	if p.searching && len(list) > 2 && listWidth > 0 {
		const prefix = "Search › "
		prefixWidth := ansi.StringWidth(prefix)
		available := max(0, listWidth-prefixWidth-1)
		x := min(listWidth-1, prefixWidth+ansi.StringWidth(visibleSuffix(p.search, available)))
		view.Cursor = tea.NewCursor(x, 2)
	}
	view.OnMouse = func(msg tea.MouseMsg) tea.Cmd {
		click, ok := msg.(tea.MouseClickMsg)
		if !ok || click.Button != tea.MouseLeft ||
			click.X < 0 || click.X >= rowWidth || click.Y < 0 || click.Y >= len(list) {
			return nil
		}
		pane := list[click.Y].pane
		if pane == "" {
			return nil
		}
		return func() tea.Msg { return selectAgentMsg(pane) }
	}
	return view
}

func (p picker) helpLines() []string {
	return strings.Split(ansi.Wrap(pickerKeys, max(1, p.width), ""), "\n")
}

func (p picker) helpMaxTop(lines []string) int {
	return max(0, len(lines)-max(0, p.height-1))
}

func (p picker) helpView() tea.View {
	lines := p.helpLines()
	top := min(p.helpTop, p.helpMaxTop(lines))
	end := min(len(lines), top+max(0, p.height-1))
	lines = append(lines[top:end:end], fit("? / Esc close · ↑/↓ scroll", p.width))
	view := tea.NewView(strings.Join(lines[:min(len(lines), max(0, p.height))], "\n"))
	view.AltScreen = true
	return view
}

type agentListRow struct {
	text, pane, status string
	selected           bool
}

func (p picker) agentList(width, height int) []agentListRow {
	activeCount := 0
	for _, agent := range p.inventory {
		if showsInActive(agent) {
			activeCount++
		}
	}
	all := fmt.Sprintf(" All %d ", len(p.inventory))
	active := fmt.Sprintf(" Active %d ", activeCount)
	if p.activeOnly {
		active = selectedTab + active + reset
	} else {
		all = selectedTab + all + reset
	}
	headers := []agentListRow{
		{text: all + " " + active},
		{text: dim + strings.Repeat("─", max(0, width)) + reset},
	}
	if p.searching {
		const prefix = "Search › "
		available := max(0, width-ansi.StringWidth(prefix)-1)
		headers = append(headers, agentListRow{
			text:     searchPrompt + prefix + reset + visibleSuffix(p.search, available),
			selected: true,
		})
	}
	var rows []agentListRow
	selectedRow := 0
	for first := 0; first < len(p.agents); {
		project := p.project(p.agents[first])
		end := first + 1
		for end < len(p.agents) && p.project(p.agents[end]) == project {
			end++
		}
		if first > 0 {
			rows = append(rows, agentListRow{})
		}
		label := project
		if label == p.home && p.home != "" {
			label = "~"
		} else if rel, ok := strings.CutPrefix(label, p.home+string(os.PathSeparator)); p.home != "" && ok {
			label = "~/" + rel
		}
		rows = append(rows, agentListRow{text: dim + fmt.Sprintf("%s  %d", pickerText(label), end-first) + reset})
		for i := first; i < end; i++ {
			agent := p.agents[i]
			title := pickerText(agent.Title)
			if title == "" {
				title = pickerText(agent.Target)
			}
			prefix := "  "
			titleStyle := titleColor(agent.Pane)
			if i == p.cursor {
				selectedRow = len(rows)
				prefix = bold + "› " + reset
				titleStyle = bold + titleStyle
			}
			titleRow := statusMarker(agent.Status) + " " + titleStyle + title + reset
			details := "    " + dim + agent.Status + reset
			if info := p.gitLookups[agent.Path]; info != nil && info.branch != "" {
				details += fmt.Sprintf("%s · %s%s %s+%d%s/%s-%d%s", dim, pickerText(info.branch), reset, green, info.added, reset, red, info.removed, reset)
			}
			row := agentListRow{text: prefix + titleRow, pane: agent.Pane, status: agent.Status, selected: i == p.cursor}
			rows = append(rows, row)
			row.text = details
			rows = append(rows, row)
		}
		first = end
	}
	if len(rows) == 0 {
		message := "No registered agents"
		if p.searching {
			message = "No matching agents"
		} else if p.activeOnly {
			message = "No active agents"
		}
		rows = append(rows, agentListRow{text: dim + message + reset})
	}
	body := max(0, height-len(headers))
	start := max(0, selectedRow-max(0, body-2))
	lines := make([]agentListRow, height)
	for i := range lines {
		if i < len(headers) {
			lines[i] = headers[i]
		} else if row := start + i - len(headers); row < len(rows) {
			lines[i] = rows[row]
		}
	}
	return lines
}

func (p picker) selectionBg() ansi.RGBColor {
	if p.background == nil {
		return selectedBackground
	}
	return blendRGB(p.background, p.foreground, 0.07)
}

func sweepRow(line string, width int, at time.Time, base color.Color, accent ansi.RGBColor, isSelected bool) string {
	radius := max(1, float64(width)/2)
	progress := float64(at.UnixMilli()%2800) / 2800
	center := progress*(float64(width)+2*radius) - radius
	return tintRow(line, base, accent, isSelected, func(pos float64) float64 {
		distance := pos - center
		return smootherstep(max(0, 1-max(distance, -distance)/radius))
	})
}

func glowRow(line string, width int, base color.Color, accent ansi.RGBColor, isSelected bool) string {
	const maxTail = 12
	tail := float64(min(maxTail, max(1, width-3)))
	return tintRow(line, base, accent, isSelected, func(pos float64) float64 {
		if t := 1 - max(0.0, pos-2)/tail; t > 0 {
			return smootherstep(min(1.0, t))
		}
		return 0
	})
}

func tintRow(line string, base color.Color, accent ansi.RGBColor, isSelected bool, intensityAt func(pos float64) float64) string {
	const glowOpacity = 0.16
	strength := 0.45
	if isSelected {
		strength *= 0.7
	}
	peak := strength * glowOpacity
	baseRGB := blendRGB(base, base, 0)
	var styled strings.Builder
	var state byte
	column := 0
	var previous color.Color
	hasPrevious := false
	for len(line) > 0 {
		seq, cells, n, next := ansi.DecodeSequence(line, state, nil)
		line, state = line[n:], next
		if seq == reset {
			hasPrevious = false
		}
		if cells > 0 {
			var bgColor color.Color
			if amount := peak * intensityAt(float64(column)+float64(cells-1)/2); amount > 0 {
				blended := blendRGB(base, accent, amount)
				if isSelected || blended != baseRGB {
					bgColor = blended
				}
			} else if isSelected {
				bgColor = baseRGB
			}
			if !hasPrevious || bgColor != previous {
				styled.WriteString(ansi.Style{}.BackgroundColor(bgColor).String())
				previous, hasPrevious = bgColor, true
			}
			column += cells
		}
		styled.WriteString(seq)
	}
	styled.WriteString(reset)
	return styled.String()
}

func blendRGB(base, overlay color.Color, amount float64) ansi.RGBColor {
	br, bg, bb, _ := base.RGBA()
	or, og, ob, _ := overlay.RGBA()
	return ansi.RGBColor{
		R: tintChannel(br, or, amount),
		G: tintChannel(bg, og, amount),
		B: tintChannel(bb, ob, amount),
	}
}

func tintChannel(base, overlay uint32, amount float64) uint8 {
	return uint8((float64(base)+(float64(overlay)-float64(base))*amount)/257 + 0.5)
}

func smootherstep(value float64) float64 {
	return value * value * value * (value*(value*6-15) + 10)
}

func titleColor(pane string) string {
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(pane))
	color := titleColors[hash.Sum32()%uint32(len(titleColors))]
	return ansi.Style{}.ForegroundColor(color).String()
}

func (p picker) previewPanel(width, height int) []string {
	border := dim
	if p.inputMode {
		border = green
	}
	innerWidth := max(0, width-2)
	lines := previewLines(p.preview)
	lastPage := max(0, len(lines)-height)
	startLine := min(p.previewTop, lastPage)
	if p.follow {
		startLine = lastPage
	}
	preview := make([]string, height)
	for row := range height {
		line := ""
		if i := startLine + row; i < len(lines) {
			line = lines[i]
		}
		preview[row] = fit(border+"│"+reset+fit(line, innerWidth)+border+"│"+reset, width)
	}
	return preview
}

func pickerText(text string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, ansi.Strip(text)))
}

func previewLines(preview string) []string {
	preview = strings.TrimRight(preview, " \t\r\n")
	if preview == "" {
		return nil
	}
	return strings.Split(preview, "\n")
}

func visibleSuffix(input string, available int) string {
	if available <= 0 {
		return ""
	}
	start := len(input)
	width := 0
	for start > 0 {
		r, size := utf8.DecodeLastRuneInString(input[:start])
		w := ansi.StringWidth(string(r))
		if width+w > available {
			break
		}
		width += w
		start -= size
	}
	return input[start:]
}

func fit(value string, width int) string {
	if width <= 0 {
		return ""
	}
	value = ansi.Truncate(value, width, "") + reset
	return value + strings.Repeat(" ", max(0, width-ansi.StringWidth(value)))
}

func statusMarker(status string) string {
	switch status {
	case "working":
		return "\x1b[93m" + workingFrames[time.Now().UnixMilli()/80%int64(len(workingFrames))] + reset
	case "blocked":
		return "\x1b[91m•" + reset
	case "done":
		return "\x1b[92m•" + reset
	default:
		return dim + "·" + reset
	}
}

func (p picker) statusRank(status string) int {
	switch status {
	case "done":
		return 0
	case "blocked":
		if p.activeOnly {
			return -1
		}
		return 1
	case "working":
		return 2
	default:
		return 3
	}
}
