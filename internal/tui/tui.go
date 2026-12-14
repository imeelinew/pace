package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/fsnotify/fsnotify"

	"github.com/imeelinew/pace/internal/store"
)

const (
	narrowBreakpoint      = 80
	minSidebarWidth       = 28
	maxSidebarWidth       = 38
	wideDivider           = "  │  "
	wideDividerWidth      = 5
	maxVisibleDoneTracks  = 3
	shownRecentDoneTracks = 2
	mouseScrollLines      = 2 // matches lazygit gui.scrollHeight default for smooth scrolling
	flashDuration         = 2200 * time.Millisecond
)

type stateReloadMsg struct {
	state *store.State
	err   error
}

type flashClearMsg struct {
	seq int64
}

type watchEventMsg struct{}

type followMode int

const (
	followTemp   followMode = iota // independent per-session temp tracking (outside a git repo)
	followGit                      // locked to cwd's bound git repo project (ignores other repos & temp)
	followPinned                   // user manually browsed to another project/track
)

type model struct {
	store             *store.Store
	watcher           *fsnotify.Watcher
	watchCh           chan struct{}
	cwd               string
	envTarget         string
	sessionID         string
	state             *store.State
	loadErr           error
	width             int
	height            int
	projectIdx        int
	trackIdx          int
	scroll            int
	sidebarScroll     int
	draggingScrollbar bool
	projectExpanded   map[string]bool
	completedExpanded map[string]bool
	mode              followMode
	lastSeq           int64
	flashSeq          int64
	flashTodoID       int
	flashAction       string
	flashActive       bool
}

var (
	colorPrimary   = lipgloss.AdaptiveColor{Light: "#111827", Dark: "#F3F4F6"}
	colorSecondary = lipgloss.AdaptiveColor{Light: "#4B5563", Dark: "#9CA3AF"}
	colorMuted     = lipgloss.AdaptiveColor{Light: "#9CA3AF", Dark: "#6B7280"}
	colorBorder    = lipgloss.AdaptiveColor{Light: "#E5E7EB", Dark: "#30363D"}
	colorAccent    = lipgloss.AdaptiveColor{Light: "#0284C7", Dark: "#38BDF8"}
	colorAccentBg  = lipgloss.AdaptiveColor{Light: "#E0F2FE", Dark: "#0C2D48"}
	colorDone      = lipgloss.AdaptiveColor{Light: "#059669", Dark: "#34D399"}
	colorFlash     = lipgloss.AdaptiveColor{Light: "#D97706", Dark: "#FBBF24"}

	styleBrand = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorPrimary)

	styleTabActive = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorAccent).
			Background(colorAccentBg).
			Padding(0, 1)

	styleTabInactive = lipgloss.NewStyle().
				Foreground(colorMuted).
				Padding(0, 1)

	styleFollowOn = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorDone)

	styleFollowTemp = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorFlash)

	styleBackCurrent = lipgloss.NewStyle().
				Bold(true).
				Foreground(colorAccent).
				Background(colorAccentBg).
				Padding(0, 1)

	styleDivider = lipgloss.NewStyle().
			Foreground(colorBorder)

	styleSectionHeader = lipgloss.NewStyle().
				Bold(true).
				Foreground(colorMuted)

	styleTrackTitle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorPrimary)

	styleDoingBar = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorAccent)

	styleDoingTitle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorPrimary)

	styleBlockedBar = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorFlash)

	styleBlockedTitle = lipgloss.NewStyle().
				Foreground(colorPrimary)

	styleBlockedReason = lipgloss.NewStyle().
				Foreground(colorFlash)

	styleTodoBullet = lipgloss.NewStyle().
			Foreground(colorSecondary)

	styleTodoTitle = lipgloss.NewStyle().
			Foreground(colorPrimary)

	styleTodoID = lipgloss.NewStyle().
			Foreground(colorMuted)

	styleDoneBullet = lipgloss.NewStyle().
			Foreground(colorDone)

	styleDoneTitle = lipgloss.NewStyle().
			Foreground(colorMuted).
			Strikethrough(true)

	styleFlashTag = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorFlash)

	styleBarFilled = lipgloss.NewStyle().
			Foreground(colorAccent)

	styleBarDone = lipgloss.NewStyle().
			Foreground(colorDone)

	styleBarEmpty = lipgloss.NewStyle().
			Foreground(colorBorder)

	styleFooter = lipgloss.NewStyle().
			Foreground(colorMuted)

	styleScrollThumb = lipgloss.NewStyle().
				Foreground(colorSecondary)

	styleScrollTrack = lipgloss.NewStyle().
				Foreground(colorBorder)

	styleSidebarProject = lipgloss.NewStyle().
				Bold(true).
				Foreground(colorMuted)

	// Maximally distinct vibrant hues ordered for adjacent contrast.
	// Deliberately excludes cyan/sky/teal so project labels never clash with colorAccent.
	projectPalette = []lipgloss.AdaptiveColor{
		{Light: "#7C3AED", Dark: "#A78BFA"}, // violet
		{Light: "#E11D48", Dark: "#FB7185"}, // rose
		{Light: "#16A34A", Dark: "#4ADE80"}, // green
		{Light: "#F97316", Dark: "#FB923C"}, // orange
		{Light: "#D946EF", Dark: "#E879F9"}, // fuchsia
		{Light: "#2563EB", Dark: "#60A5FA"}, // royal blue
		{Light: "#EC4899", Dark: "#F472B6"}, // pink
		{Light: "#65A30D", Dark: "#A3E635"}, // lime
	}

	styleSidebarSelected = lipgloss.NewStyle().
				Bold(true).
				Foreground(colorAccent).
				Background(colorAccentBg)

	styleSidebarActive = lipgloss.NewStyle().
				Foreground(colorPrimary)

	styleSidebarItem = lipgloss.NewStyle().
				Foreground(colorSecondary)

	styleSidebarDone = lipgloss.NewStyle().
				Foreground(colorMuted)
)

func projectColorAt(projIdx int) lipgloss.AdaptiveColor {
	if projIdx < 0 {
		projIdx = 0
	}
	return projectPalette[projIdx%len(projectPalette)]
}

func sidebarProjectStyle(projIdx int) lipgloss.Style {
	return lipgloss.NewStyle().
		Bold(true).
		Foreground(projectColorAt(projIdx))
}

func envTarget() string {
	return strings.TrimSpace(os.Getenv("PACE_TRACK"))
}

func Run(st *store.Store, sessionID string) error {
	if err := st.EnsureDir(); err != nil {
		return err
	}
	initial, err := st.Load()
	if err != nil {
		initial = store.NewEmptyState()
	}

	watcher, wErr := fsnotify.NewWatcher()
	watchCh := make(chan struct{}, 1)
	if wErr == nil {
		_ = watcher.Add(st.Dir)
		go func() {
			for {
				select {
				case ev, ok := <-watcher.Events:
					if !ok {
						return
					}
					base := filepath.Base(ev.Name)
					if base == filepath.Base(st.StatePath) {
						select {
						case watchCh <- struct{}{}:
						default:
						}
					}
				case _, ok := <-watcher.Errors:
					if !ok {
						return
					}
				}
			}
		}()
	}

	cwd, _ := os.Getwd()
	m := model{
		store:     st,
		watcher:   watcher,
		watchCh:   watchCh,
		cwd:       cwd,
		envTarget: envTarget(),
		sessionID: strings.TrimSpace(sessionID),
		state:     initial,
		loadErr:   err,
		mode:      followTemp,
	}
	if initial.LastEvent != nil {
		m.lastSeq = initial.LastEvent.Seq
	}
	m.initFollowTarget()

	p := tea.NewProgram(
		m,
		tea.WithAltScreen(),
		tea.WithMouseCellMotion(),
		tea.WithFPS(120),
	)
	_, runErr := p.Run()
	if watcher != nil {
		_ = watcher.Close()
	}
	return runErr
}

func (m model) Init() tea.Cmd {
	return waitForWatch(m.watchCh)
}

func waitForWatch(ch <-chan struct{}) tea.Cmd {
	return func() tea.Msg {
		_, ok := <-ch
		if !ok {
			return nil
		}
		time.Sleep(15 * time.Millisecond)
		return watchEventMsg{}
	}
}

func reloadStateCmd(st *store.Store) tea.Cmd {
	return func() tea.Msg {
		s, err := st.Load()
		return stateReloadMsg{state: s, err: err}
	}
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.clampScroll()
		m.ensureSidebarSelectedVisible()
		return m, nil

	case watchEventMsg:
		return m, tea.Batch(reloadStateCmd(m.store), waitForWatch(m.watchCh))

	case stateReloadMsg:
		if msg.err != nil {
			m.loadErr = msg.err
			return m, nil
		}
		var prevProjName, prevTrackName string
		if prevProj, prevTrack := m.currentSelection(); prevProj != nil {
			prevProjName = prevProj.Name
			if prevTrack != nil {
				prevTrackName = prevTrack.Name
			}
		}

		m.loadErr = nil
		m.state = msg.state
		var cmds []tea.Cmd

		if m.mode == followPinned && prevProjName != "" {
			m.selectByName(prevProjName, prevTrackName)
		}

		// If opened in a git repo before --bind was run, auto-lock to the newly bound project.
		if m.mode == followTemp {
			if bp, btr, ok := m.resolveGitBinding(); ok {
				m.mode = followGit
				m.selectGit(bp, btr)
			}
		}

		if m.state.LastEvent != nil && m.state.LastEvent.Seq != m.lastSeq {
			ev := m.state.LastEvent
			m.lastSeq = ev.Seq
			if m.projectExpanded != nil && ev.Project != "" {
				delete(m.projectExpanded, ev.Project)
			}

			switch m.mode {
			case followGit:
				bp, btr, ok := m.resolveGitBinding()
				if ok {
					matched := ev.Project == bp && (btr == "" || ev.Track == btr)
					if matched {
						m.selectByName(ev.Project, ev.Track)
						if prevProjName != ev.Project || prevTrackName != ev.Track {
							m.scroll = 0
						}
						m.triggerFlash(ev)
						seq := ev.Seq
						cmds = append(cmds, tea.Tick(flashDuration, func(time.Time) tea.Msg {
							return flashClearMsg{seq: seq}
						}))
					} else {
						// Keep selection anchored on git repo binding.
						m.selectGit(bp, btr)
					}
				} else {
					// Binding was removed; fall back to temp scope.
					m.mode = followTemp
					m.selectTemp()
					if m.matchesTempEvent(ev) {
						m.selectByName(ev.Project, ev.Track)
						m.scroll = 0
						m.triggerFlash(ev)
						seq := ev.Seq
						cmds = append(cmds, tea.Tick(flashDuration, func(time.Time) tea.Msg {
							return flashClearMsg{seq: seq}
						}))
					}
				}
			case followTemp:
				if m.matchesTempEvent(ev) {
					m.selectByName(ev.Project, ev.Track)
					if prevProjName != ev.Project || prevTrackName != ev.Track {
						m.scroll = 0
					}
					m.triggerFlash(ev)
					seq := ev.Seq
					cmds = append(cmds, tea.Tick(flashDuration, func(time.Time) tea.Msg {
						return flashClearMsg{seq: seq}
					}))
				} else {
					m.selectTemp()
				}
			case followPinned:
				proj, tr := m.currentSelection()
				if proj != nil && tr != nil && ev.Project == proj.Name && ev.Track == tr.Name {
					m.triggerFlash(ev)
					seq := ev.Seq
					cmds = append(cmds, tea.Tick(flashDuration, func(time.Time) tea.Msg {
						return flashClearMsg{seq: seq}
					}))
				}
			}
		} else {
			switch m.mode {
			case followGit:
				if bp, btr, ok := m.resolveGitBinding(); ok {
					m.selectGit(bp, btr)
				} else {
					m.mode = followTemp
					m.selectTemp()
				}
			case followTemp:
				m.selectTemp()
			}
		}
		m.clampSelection()
		m.clampScroll()
		m.ensureSidebarSelectedVisible()
		return m, tea.Batch(cmds...)

	case flashClearMsg:
		if msg.seq == m.flashSeq {
			m.flashActive = false
		}
		return m, nil

	case tea.MouseMsg:
		m.handleMouse(msg)
		return m, nil

	case tea.KeyMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "f":
			m.jumpToCurrent()
			m.ensureSidebarSelectedVisible()
			return m, nil
		case "up":
			m.stepTrack(-1)
			m.ensureSidebarSelectedVisible()
			return m, nil
		case "down":
			m.stepTrack(1)
			m.ensureSidebarSelectedVisible()
			return m, nil
		case "tab":
			m.stepProject(1)
			m.ensureSidebarSelectedVisible()
			return m, nil
		case "shift+tab":
			m.stepProject(-1)
			m.ensureSidebarSelectedVisible()
			return m, nil
		}
	}
	return m, nil
}

func (m *model) stepProject(delta int) {
	if m.state == nil || len(m.state.Projects) == 0 {
		return
	}
	if m.projectIdx < 0 {
		m.mode = followPinned
		if delta >= 0 {
			m.projectIdx = 0
		} else {
			m.projectIdx = len(m.state.Projects) - 1
		}
		m.trackIdx = 0
		m.scroll = 0
		if m.projectExpanded != nil {
			delete(m.projectExpanded, m.state.Projects[m.projectIdx].Name)
		}
		m.syncFollowModeWithSelection()
		return
	}
	if len(m.state.Projects) <= 1 {
		return
	}
	m.mode = followPinned
	m.projectIdx = (m.projectIdx + delta + len(m.state.Projects)) % len(m.state.Projects)
	m.trackIdx = 0
	m.scroll = 0
	if m.projectExpanded != nil {
		delete(m.projectExpanded, m.state.Projects[m.projectIdx].Name)
	}
	if vis, _ := m.visibleProjectTracks(m.projectIdx); len(vis) > 0 {
		m.trackIdx = vis[0]
	}
	m.syncFollowModeWithSelection()
}

func (m *model) stepTrack(delta int) {
	if m.state == nil || len(m.state.Projects) == 0 {
		return
	}
	type pair struct{ p, t int }
	var all []pair
	cur := -1
	wide := m.layoutMetrics().wide
	for i, proj := range m.state.Projects {
		var trackIndices []int
		if wide {
			if !m.isProjectExpanded(i) {
				continue
			}
			trackIndices, _ = m.visibleProjectTracks(i)
		} else {
			for j := range proj.Tracks {
				trackIndices = append(trackIndices, j)
			}
		}
		for _, j := range trackIndices {
			if i == m.projectIdx && j == m.trackIdx {
				cur = len(all)
			}
			all = append(all, pair{i, j})
		}
	}
	if len(all) == 0 {
		for i, proj := range m.state.Projects {
			for j := range proj.Tracks {
				if i == m.projectIdx && j == m.trackIdx {
					cur = len(all)
				}
				all = append(all, pair{i, j})
			}
		}
	}
	if len(all) == 0 {
		return
	}
	if cur == -1 {
		m.mode = followPinned
		if delta >= 0 {
			m.projectIdx = all[0].p
			m.trackIdx = all[0].t
		} else {
			m.projectIdx = all[len(all)-1].p
			m.trackIdx = all[len(all)-1].t
		}
		m.scroll = 0
		m.syncFollowModeWithSelection()
		return
	}
	if len(all) <= 1 {
		return
	}
	m.mode = followPinned
	next := (cur + delta + len(all)) % len(all)
	m.projectIdx = all[next].p
	m.trackIdx = all[next].t
	m.scroll = 0
	m.syncFollowModeWithSelection()
}

func (m *model) resolveGitBinding() (project, track string, ok bool) {
	if m.state == nil {
		return "", "", false
	}
	if m.envTarget != "" {
		if p, tr, isPair := store.ParseTargetPair(m.envTarget); isPair {
			if _, found := m.state.FindTrack(p, tr); found != nil {
				return p, tr, true
			}
		} else if !strings.Contains(m.envTarget, "/") {
			if proj := m.state.FindProject(m.envTarget); proj != nil {
				return proj.Name, "", true
			}
		}
	}
	if m.cwd != "" {
		if p, found := m.state.LookupBinding(m.cwd); found {
			if proj := m.state.FindProject(p); proj != nil {
				return proj.Name, "", true
			}
		}
	}
	return "", "", false
}

func (m *model) selectGit(projectName, pinnedTrack string) {
	if pinnedTrack != "" {
		if m.selectByName(projectName, pinnedTrack) {
			return
		}
	}
	tr := m.state.DefaultTrackForProject(projectName)
	m.selectByName(projectName, tr)
}

func (m *model) matchesTempEvent(ev *store.Event) bool {
	if ev == nil || ev.Project != store.TempProject {
		return false
	}
	if m.sessionID == "" {
		return true
	}
	if boundTr, ok := m.state.LookupSessionTrack(m.sessionID); ok {
		return ev.Track == boundTr
	}
	return ev.Track == store.TempTrackForSession(m.sessionID)
}

func (m *model) selectTemp() {
	if m.state == nil || m.state.FindProject(store.TempProject) == nil {
		m.projectIdx = -1
		m.trackIdx = 0
		return
	}
	if m.sessionID != "" {
		trName := store.TempTrackForSession(m.sessionID)
		if boundTr, ok := m.state.LookupSessionTrack(m.sessionID); ok {
			trName = boundTr
		}
		if _, found := m.state.FindTrack(store.TempProject, trName); found != nil {
			m.selectByName(store.TempProject, trName)
			return
		}
		m.projectIdx = -1
		m.trackIdx = 0
		return
	}
	tr := m.state.DefaultTrackForProject(store.TempProject)
	m.selectByName(store.TempProject, tr)
}

func (m *model) initFollowTarget() {
	if bp, btr, ok := m.resolveGitBinding(); ok {
		m.mode = followGit
		m.selectGit(bp, btr)
		m.clampSelection()
		return
	}
	m.mode = followTemp
	m.selectTemp()
	m.clampSelection()
}

func (m *model) jumpToCurrent() {
	if m.state == nil {
		return
	}
	if bp, btr, hasGit := m.resolveGitBinding(); hasGit {
		m.mode = followGit
		m.selectGit(bp, btr)
	} else {
		m.mode = followTemp
		m.selectTemp()
	}
	m.scroll = 0
}

func (m *model) syncFollowModeWithSelection() {
	if m.state == nil {
		return
	}
	proj, tr := m.currentSelection()
	if proj == nil {
		return
	}
	if bp, btr, hasGit := m.resolveGitBinding(); hasGit {
		targetTr := btr
		if targetTr == "" {
			targetTr = m.state.DefaultTrackForProject(bp)
		}
		if proj.Name == bp && (targetTr == "" || (tr != nil && tr.Name == targetTr)) {
			m.mode = followGit
			return
		}
		m.mode = followPinned
		return
	}
	if proj.Name == store.TempProject {
		var targetTr string
		if m.sessionID != "" {
			if boundTr, ok := m.state.LookupSessionTrack(m.sessionID); ok {
				targetTr = boundTr
			} else {
				targetTr = store.TempTrackForSession(m.sessionID)
			}
		} else {
			targetTr = m.state.DefaultTrackForProject(store.TempProject)
		}
		if targetTr != "" && tr != nil && tr.Name == targetTr {
			m.mode = followTemp
			return
		}
	}
	m.mode = followPinned
}

func (m *model) triggerFlash(ev *store.Event) {
	m.flashSeq = ev.Seq
	m.flashTodoID = ev.TodoID
	m.flashAction = ev.Action
	m.flashActive = true
}

func (m *model) selectByName(projectName, trackName string) bool {
	if m.state == nil {
		return false
	}
	for i, proj := range m.state.Projects {
		if proj.Name == projectName {
			m.projectIdx = i
			for j, tr := range proj.Tracks {
				if tr.Name == trackName {
					m.trackIdx = j
					return true
				}
			}
			m.trackIdx = 0
			return true
		}
	}
	return false
}

func (m *model) clampSelection() {
	if m.state == nil || len(m.state.Projects) == 0 {
		m.projectIdx = -1
		m.trackIdx = 0
		return
	}
	if m.mode == followTemp && m.projectIdx < 0 {
		m.trackIdx = 0
		return
	}
	if m.projectIdx < 0 || m.projectIdx >= len(m.state.Projects) {
		m.projectIdx = 0
	}
	tracks := m.state.Projects[m.projectIdx].Tracks
	if len(tracks) == 0 {
		m.trackIdx = 0
	} else if m.trackIdx < 0 || m.trackIdx >= len(tracks) {
		m.trackIdx = 0
	}
}

func (m *model) currentSelection() (*store.Project, *store.Track) {
	if m.state == nil || len(m.state.Projects) == 0 {
		return nil, nil
	}
	m.clampSelection()
	if m.projectIdx < 0 || m.projectIdx >= len(m.state.Projects) {
		return nil, nil
	}
	proj := &m.state.Projects[m.projectIdx]
	if len(proj.Tracks) == 0 {
		return proj, nil
	}
	return proj, &proj.Tracks[m.trackIdx]
}

func (m model) View() string {
	w := m.width
	h := m.height
	if w <= 0 {
		w = 60
	}
	if h <= 0 {
		h = 24
	}

	if m.state == nil || len(m.state.Projects) == 0 {
		return m.renderEmpty(w, h)
	}

	if w >= narrowBreakpoint {
		return m.renderWide(w, h)
	}
	return m.renderNarrow(w, h)
}

func (m model) renderEmpty(w, h int) string {
	badge := m.followBadge()
	header := joinLeftRight(styleBrand.Render("PACE"), badge, w-2)
	line := styleDivider.Render(strings.Repeat("─", maxInt(1, w-2)))

	body := styleFooter.Render("Waiting for agent updates...")
	centered := lipgloss.Place(maxInt(1, w-2), maxInt(1, h-5), lipgloss.Center, lipgloss.Center, body)
	footer := styleFooter.Render("q quit")

	content := lipgloss.JoinVertical(lipgloss.Left, header, line, centered, footer)
	return lipgloss.NewStyle().Padding(0, 1).Render(content)
}

func (m model) followBadge() string {
	switch m.mode {
	case followGit:
		return styleFollowOn.Render("● GIT")
	case followTemp:
		return styleFollowTemp.Render("● TEMP")
	default:
		return styleBackCurrent.Render("↩ CURRENT")
	}
}

func (m model) renderNarrow(w, h int) string {
	innerW := maxInt(20, w-2)
	proj, tr := m.currentSelection()

	badge := m.followBadge()
	badgeW := lipgloss.Width(badge)
	tabsBudget := maxInt(8, innerW-badgeW-1)
	tabs := m.renderProjectTabs(tabsBudget)
	topBar := joinLeftRight(tabs, badge, innerW)
	sep := styleDivider.Render(strings.Repeat("─", innerW))

	var trackHeader string
	if tr != nil {
		trackHeader = m.renderTrackHeader(tr, innerW, false, "")
	} else if proj != nil {
		trackHeader = styleFooter.Render(fmt.Sprintf("%s / (no tracks)", proj.Name))
	} else {
		trackHeader = styleTrackTitle.Render(store.TempProject) + styleFooter.Render(" / (no tasks yet)")
	}

	otherLine := m.renderOtherTracksLine(proj, tr, innerW)
	keyHints := truncateVisual("↑↓ track · tab proj · f current · q quit", innerW)
	footer := styleFooter.Render(keyHints)

	reserved := 5
	if otherLine != "" {
		reserved++
	}
	bodyHeight := maxInt(3, h-reserved)

	var body string
	if tr != nil {
		body = m.renderTodoList(proj.Name, tr, innerW, bodyHeight, true)
	} else if proj != nil {
		body = lipgloss.NewStyle().Height(bodyHeight).Render(styleFooter.Render("(empty)"))
	} else {
		body = lipgloss.NewStyle().Height(bodyHeight).Render(m.renderTempEmptyBody(innerW))
	}

	parts := []string{topBar, sep, trackHeader, "", body}
	if otherLine != "" {
		parts = append(parts, otherLine)
	}
	parts = append(parts, footer)

	return lipgloss.NewStyle().Padding(0, 1).Render(lipgloss.JoinVertical(lipgloss.Left, parts...))
}

func (m model) renderTempEmptyBody(width int) string {
	return styleFooter.Render(truncateVisual("No temp tasks yet.", width))
}

func (m model) renderWide(w, h int) string {
	innerW := maxInt(60, w-2)
	proj, tr := m.currentSelection()

	title := styleBrand.Render("PACE")
	if proj != nil && tr != nil {
		title += styleFooter.Render(fmt.Sprintf("  %s / %s", proj.Name, tr.Name))
	} else if proj == nil {
		title += styleFooter.Render("  " + store.TempProject)
	}
	topBar := joinLeftRight(title, m.followBadge(), innerW)
	topSep := styleDivider.Render(strings.Repeat("─", innerW))

	footerText := "↑↓ track · tab project · f current · q quit"
	bottomSep := styleDivider.Render(strings.Repeat("─", innerW))
	footer := styleFooter.Render(truncateVisual(footerText, innerW))

	contentH := maxInt(5, h-4)
	leftW := sidebarWidthFor(innerW)
	rightW := maxInt(30, innerW-leftW-wideDividerWidth)

	sidebarLines := m.renderSidebar(leftW, contentH)
	sidebarBox := lipgloss.NewStyle().Width(leftW).Height(contentH).Render(sidebarLines)

	vBarLines := make([]string, contentH)
	for i := range vBarLines {
		vBarLines[i] = styleDivider.Render(wideDivider)
	}
	vBar := strings.Join(vBarLines, "\n")

	var mainContent string
	if tr != nil {
		header := m.renderTrackHeader(tr, rightW, true, proj.Name)
		listH := maxInt(2, contentH-2)
		list := m.renderTodoList(proj.Name, tr, rightW, listH, false)
		mainContent = lipgloss.JoinVertical(lipgloss.Left, header, "", list)
	} else if proj != nil {
		mainContent = styleFooter.Render(fmt.Sprintf("Project %q has no tracks yet.", proj.Name))
	} else {
		header := styleTrackTitle.Render(store.TempProject)
		mainContent = lipgloss.JoinVertical(lipgloss.Left, header, "", m.renderTempEmptyBody(rightW))
	}
	mainBox := lipgloss.NewStyle().Width(rightW).Height(contentH).Render(mainContent)

	middle := lipgloss.JoinHorizontal(lipgloss.Top, sidebarBox, vBar, mainBox)

	return lipgloss.NewStyle().Padding(0, 1).Render(
		lipgloss.JoinVertical(lipgloss.Left, topBar, topSep, middle, bottomSep, footer),
	)
}

type tabHit struct {
	projectIdx int
	startX     int
	endX       int
}

func (m model) buildProjectTabs(maxW int) (string, []tabHit) {
	var parts []string
	var hits []tabHit
	used := 0
	for i, proj := range m.state.Projects {
		var rendered string
		if i == m.projectIdx {
			rendered = styleTabActive.Render(proj.Name)
		} else {
			rendered = styleTabInactive.Render(proj.Name)
		}
		rw := lipgloss.Width(rendered)
		if used > 0 && used+rw+1 > maxW {
			break
		}
		startX := used
		if used > 0 {
			startX = used
		}
		hits = append(hits, tabHit{
			projectIdx: i,
			startX:     startX,
			endX:       startX + rw,
		})
		parts = append(parts, rendered)
		used += rw + 1
	}
	return strings.Join(parts, " "), hits
}

func (m model) renderProjectTabs(maxW int) string {
	s, _ := m.buildProjectTabs(maxW)
	return s
}

func (m model) renderTrackHeader(tr *store.Track, width int, showProjectPrefix bool, projectName string) string {
	_, _, _, done := tr.Counts()
	total := len(tr.Todos)

	name := tr.Name
	if showProjectPrefix && projectName != "" {
		name = projectName + " / " + tr.Name
	}

	barWidth := 10
	if width >= 54 {
		barWidth = 14
	} else if width < 34 {
		barWidth = 6
	}
	bar := renderProgressBar(done, total, barWidth)
	countText := styleFooter.Render(fmt.Sprintf("%d/%d", done, total))
	right := bar + " " + countText
	rightW := lipgloss.Width(right)

	leftBudget := maxInt(6, width-rightW-2)
	left := styleTrackTitle.Render(truncateVisual(name, leftBudget))
	return joinLeftRight(left, right, width)
}

type sidebarRowKind int

const (
	sidebarRowBlank sidebarRowKind = iota
	sidebarRowProject
	sidebarRowTrack
	sidebarRowCompletedToggle
	sidebarRowEmpty
)

type sidebarRow struct {
	rendered   string
	kind       sidebarRowKind
	projectIdx int
	trackIdx   int
}

func isTrackCompleted(tr store.Track) bool {
	if len(tr.Todos) == 0 {
		return false
	}
	_, _, _, done := tr.Counts()
	return done == len(tr.Todos)
}

func (m model) isProjectExpanded(projIdx int) bool {
	if m.state == nil || projIdx < 0 || projIdx >= len(m.state.Projects) {
		return false
	}
	proj := m.state.Projects[projIdx]
	if m.projectExpanded != nil {
		if expanded, ok := m.projectExpanded[proj.Name]; ok {
			return expanded
		}
	}
	if projIdx == m.projectIdx {
		return true
	}
	if bp, _, ok := m.resolveGitBinding(); ok {
		if bp == proj.Name {
			return true
		}
	} else if proj.Name == store.TempProject {
		return true
	}
	if len(proj.Tracks) == 0 {
		return false
	}
	for _, tr := range proj.Tracks {
		if !isTrackCompleted(tr) {
			return true
		}
	}
	return false
}

func (m model) visibleProjectTracks(projIdx int) (visible []int, hiddenCompleted int) {
	if m.state == nil || projIdx < 0 || projIdx >= len(m.state.Projects) {
		return nil, 0
	}
	proj := m.state.Projects[projIdx]
	var incomplete []int
	var completed []int
	for j, tr := range proj.Tracks {
		if isTrackCompleted(tr) {
			completed = append(completed, j)
		} else {
			incomplete = append(incomplete, j)
		}
	}

	expandedCompleted := m.completedExpanded != nil && m.completedExpanded[proj.Name]
	if expandedCompleted || len(completed) <= maxVisibleDoneTracks {
		visible = append(visible, incomplete...)
		visible = append(visible, completed...)
		return visible, 0
	}

	// Pick the most recently updated completed tracks (tie-break by newer index).
	ranked := append([]int(nil), completed...)
	sort.Slice(ranked, func(a, b int) bool {
		ta := proj.Tracks[ranked[a]].UpdatedAt
		tb := proj.Tracks[ranked[b]].UpdatedAt
		if ta != tb {
			return ta > tb
		}
		return ranked[a] > ranked[b]
	})

	keep := make(map[int]bool, shownRecentDoneTracks+1)
	for i := 0; i < minInt(shownRecentDoneTracks, len(ranked)); i++ {
		keep[ranked[i]] = true
	}
	if projIdx == m.projectIdx && m.trackIdx >= 0 && m.trackIdx < len(proj.Tracks) && isTrackCompleted(proj.Tracks[m.trackIdx]) {
		keep[m.trackIdx] = true
	}

	visible = append(visible, incomplete...)
	for _, j := range completed {
		if keep[j] {
			visible = append(visible, j)
		} else {
			hiddenCompleted++
		}
	}
	return visible, hiddenCompleted
}

func sidebarWidthFor(innerW int) int {
	w := (innerW * 34) / 100
	if w < minSidebarWidth {
		w = minSidebarWidth
	}
	if w > maxSidebarWidth {
		w = maxSidebarWidth
	}
	if innerW-w-wideDividerWidth < 30 {
		w = maxInt(20, innerW-wideDividerWidth-30)
	}
	return w
}

func (m model) buildSidebarRows(width int) ([]sidebarRow, int) {
	var rows []sidebarRow
	selectedLine := -1
	if m.state == nil {
		return rows, selectedLine
	}
	for i, proj := range m.state.Projects {
		if i > 0 {
			rows = append(rows, sidebarRow{rendered: "", kind: sidebarRowBlank, projectIdx: -1, trackIdx: -1})
		}

		expanded := m.isProjectExpanded(i)
		caret := "▾ "
		if !expanded {
			caret = "▸ "
		}

		headerRight := ""
		if !expanded && len(proj.Tracks) > 0 {
			allDone := true
			hasDoing := false
			hasBlocked := false
			for _, tr := range proj.Tracks {
				doing, blocked, _, done := tr.Counts()
				if doing > 0 {
					hasDoing = true
				}
				if blocked > 0 {
					hasBlocked = true
				}
				if len(tr.Todos) == 0 || done < len(tr.Todos) {
					allDone = false
				}
			}
			switch {
			case hasDoing:
				headerRight = styleFooter.Render(fmt.Sprintf("%d", len(proj.Tracks))) + " " + styleDoingBar.Render("●")
			case hasBlocked:
				headerRight = styleFooter.Render(fmt.Sprintf("%d", len(proj.Tracks))) + " " + styleBlockedBar.Render("▲")
			case allDone:
				headerRight = styleSidebarDone.Render(fmt.Sprintf("%d ✓", len(proj.Tracks)))
			default:
				headerRight = styleFooter.Render(fmt.Sprintf("%d", len(proj.Tracks)))
			}
		}

		headerRightW := lipgloss.Width(headerRight)
		headerGap := 2
		if headerRightW == 0 {
			headerGap = 0
		}
		headerName := truncateVisual(strings.ToUpper(proj.Name), maxInt(4, width-lipgloss.Width(caret)-headerRightW-headerGap))
		headerLeft := styleSidebarProject.Render(caret) + sidebarProjectStyle(i).Render(headerName)
		headerLine := headerLeft
		if headerRightW > 0 {
			headerLine = joinLeftRight(headerLeft, headerRight, width)
		}
		if !expanded && i == m.projectIdx {
			selectedLine = len(rows)
		}
		rows = append(rows, sidebarRow{
			rendered:   headerLine,
			kind:       sidebarRowProject,
			projectIdx: i,
			trackIdx:   -1,
		})

		if !expanded {
			continue
		}

		if len(proj.Tracks) == 0 {
			rows = append(rows, sidebarRow{
				rendered:   styleFooter.Render("  (empty)"),
				kind:       sidebarRowEmpty,
				projectIdx: i,
				trackIdx:   -1,
			})
			continue
		}

		visibleIndices, hiddenCompleted := m.visibleProjectTracks(i)
		totalCompleted := 0
		for _, tr := range proj.Tracks {
			if isTrackCompleted(tr) {
				totalCompleted++
			}
		}

		for _, j := range visibleIndices {
			tr := proj.Tracks[j]
			doing, blocked, _, done := tr.Counts()
			total := len(tr.Todos)
			allDone := total > 0 && done == total
			selected := i == m.projectIdx && j == m.trackIdx

			prefix := "  "
			if selected {
				prefix = "▎ "
				selectedLine = len(rows)
			}

			var right string
			if selected {
				selBg := lipgloss.NewStyle().Background(colorAccentBg)
				selCount := selBg.Foreground(colorSecondary)
				switch {
				case doing > 0:
					right = selCount.Render(fmt.Sprintf("%d/%d", done, total)) + selBg.Render(" ") + selBg.Bold(true).Foreground(colorAccent).Render("●")
				case blocked > 0:
					right = selCount.Render(fmt.Sprintf("%d/%d", done, total)) + selBg.Render(" ") + selBg.Bold(true).Foreground(colorFlash).Render("▲")
				case allDone:
					right = selBg.Foreground(colorDone).Render("✓")
				case total > 0:
					right = selCount.Render(fmt.Sprintf("%d/%d", done, total))
				}
			} else {
				switch {
				case doing > 0:
					right = styleFooter.Render(fmt.Sprintf("%d/%d", done, total)) + " " + styleDoingBar.Render("●")
				case blocked > 0:
					right = styleFooter.Render(fmt.Sprintf("%d/%d", done, total)) + " " + styleBlockedBar.Render("▲")
				case allDone:
					right = styleSidebarDone.Render("✓")
				case total > 0:
					right = styleFooter.Render(fmt.Sprintf("%d/%d", done, total))
				}
			}

			rightW := lipgloss.Width(right)
			minGap := 2
			if rightW == 0 {
				minGap = 0
			}
			nameBudget := maxInt(4, width-lipgloss.Width(prefix)-rightW-minGap)
			name := truncateVisual(tr.Name, nameBudget)

			var rendered string
			if selected {
				selBg := lipgloss.NewStyle().Background(colorAccentBg)
				left := styleSidebarSelected.Render(prefix + name)
				lw := lipgloss.Width(left)
				if rightW > 0 {
					gap := maxInt(1, width-lw-rightW)
					rendered = left + selBg.Render(strings.Repeat(" ", gap)) + right
				} else {
					pad := maxInt(0, width-lw)
					rendered = left + selBg.Render(strings.Repeat(" ", pad))
				}
			} else {
				var left string
				switch {
				case doing > 0 || blocked > 0:
					left = styleSidebarActive.Render(prefix + name)
				case allDone:
					left = styleSidebarDone.Render(prefix + name)
				default:
					left = styleSidebarItem.Render(prefix + name)
				}
				rendered = left
				if rightW > 0 {
					rendered = joinLeftRight(left, right, width)
				}
			}
			rows = append(rows, sidebarRow{
				rendered:   rendered,
				kind:       sidebarRowTrack,
				projectIdx: i,
				trackIdx:   j,
			})
		}

		if hiddenCompleted > 0 {
			label := fmt.Sprintf("  ▸ %d completed", hiddenCompleted)
			rows = append(rows, sidebarRow{
				rendered:   styleSidebarDone.Render(truncateVisual(label, width)),
				kind:       sidebarRowCompletedToggle,
				projectIdx: i,
				trackIdx:   -1,
			})
		} else if m.completedExpanded != nil && m.completedExpanded[proj.Name] && totalCompleted > maxVisibleDoneTracks {
			label := "  ▾ hide completed"
			rows = append(rows, sidebarRow{
				rendered:   styleSidebarDone.Render(truncateVisual(label, width)),
				kind:       sidebarRowCompletedToggle,
				projectIdx: i,
				trackIdx:   -1,
			})
		}
	}
	return rows, selectedLine
}

func (m model) renderSidebar(width, height int) string {
	rows, _ := m.buildSidebarRows(width)
	start := m.sidebarScroll
	maxS := maxInt(0, len(rows)-height)
	if start > maxS {
		start = maxS
	}
	if start < 0 {
		start = 0
	}
	end := minInt(len(rows), start+height)
	lines := make([]string, 0, end-start)
	for _, r := range rows[start:end] {
		lines = append(lines, r.rendered)
	}
	return strings.Join(lines, "\n")
}

type layoutBox struct {
	w, h         int
	wide         bool
	innerW       int
	contentH     int
	sidebarX     int
	sidebarW     int
	sidebarTopY  int
	listX        int
	listW        int
	listTopY     int
	listH        int
	otherLineY   int
	hasOtherLine bool
	compact      bool
}

func (m model) layoutMetrics() layoutBox {
	w := m.width
	h := m.height
	if w <= 0 {
		w = 60
	}
	if h <= 0 {
		h = 24
	}
	if w >= narrowBreakpoint {
		innerW := maxInt(60, w-2)
		contentH := maxInt(5, h-4)
		leftW := sidebarWidthFor(innerW)
		rightW := maxInt(30, innerW-leftW-wideDividerWidth)
		return layoutBox{
			w:           w,
			h:           h,
			wide:        true,
			innerW:      innerW,
			contentH:    contentH,
			sidebarX:    1,
			sidebarW:    leftW,
			sidebarTopY: 2,
			listX:       1 + leftW + wideDividerWidth,
			listW:       rightW,
			listTopY:    4,
			listH:       maxInt(2, contentH-2),
			otherLineY:  -1,
			compact:     false,
		}
	}
	innerW := maxInt(20, w-2)
	proj, tr := m.currentSelection()
	otherLine := m.renderOtherTracksLine(proj, tr, innerW)
	hasOther := otherLine != ""
	reserved := 5
	if hasOther {
		reserved++
	}
	listH := maxInt(3, h-reserved)
	otherY := -1
	if hasOther {
		otherY = 4 + listH
	}
	return layoutBox{
		w:            w,
		h:            h,
		wide:         false,
		innerW:       innerW,
		listX:        1,
		listW:        innerW,
		listTopY:     4,
		listH:        listH,
		otherLineY:   otherY,
		hasOtherLine: hasOther,
		compact:      true,
	}
}

func (m model) viewportMetrics() (listW, listH int, compact bool) {
	box := m.layoutMetrics()
	return box.listW, box.listH, box.compact
}

func (m model) sidebarMaxScroll() int {
	box := m.layoutMetrics()
	if !box.wide || m.state == nil || len(m.state.Projects) == 0 {
		return 0
	}
	rows, _ := m.buildSidebarRows(box.sidebarW)
	return maxInt(0, len(rows)-box.contentH)
}

func (m *model) clampSidebarScroll() {
	maxS := m.sidebarMaxScroll()
	if m.sidebarScroll > maxS {
		m.sidebarScroll = maxS
	}
	if m.sidebarScroll < 0 {
		m.sidebarScroll = 0
	}
}

func (m *model) scrollSidebarBy(delta int) {
	m.sidebarScroll += delta
	m.clampSidebarScroll()
}

func (m *model) ensureSidebarSelectedVisible() {
	box := m.layoutMetrics()
	if !box.wide || m.state == nil || len(m.state.Projects) == 0 {
		m.sidebarScroll = 0
		return
	}
	rows, selectedLine := m.buildSidebarRows(box.sidebarW)
	if selectedLine >= 0 {
		if selectedLine < m.sidebarScroll {
			m.sidebarScroll = selectedLine
		} else if selectedLine >= m.sidebarScroll+box.contentH {
			m.sidebarScroll = selectedLine - box.contentH + 1
		}
	}
	maxS := maxInt(0, len(rows)-box.contentH)
	if m.sidebarScroll > maxS {
		m.sidebarScroll = maxS
	}
	if m.sidebarScroll < 0 {
		m.sidebarScroll = 0
	}
}

func (m *model) scrubScrollbarTo(mouseY int, box layoutBox) {
	maxS := m.maxScroll()
	if maxS <= 0 || box.listH <= 1 {
		m.scroll = 0
		return
	}
	relY := mouseY - box.listTopY
	if relY < 0 {
		relY = 0
	}
	if relY >= box.listH {
		relY = box.listH - 1
	}
	m.scroll = (relY * maxS) / (box.listH - 1)
	m.clampScroll()
}

func (m *model) selectProjectDefaultTrack(projIdx int) {
	if m.state == nil || projIdx < 0 || projIdx >= len(m.state.Projects) {
		return
	}
	m.mode = followPinned
	m.projectIdx = projIdx
	m.trackIdx = 0
	proj := m.state.Projects[projIdx]
	if def := m.state.DefaultTrackForProject(proj.Name); def != "" {
		for j, tr := range proj.Tracks {
			if tr.Name == def {
				m.trackIdx = j
				break
			}
		}
	}
	m.scroll = 0
	m.syncFollowModeWithSelection()
}

func (m *model) handleMouse(msg tea.MouseMsg) {
	if m.state == nil || len(m.state.Projects) == 0 {
		if msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionPress && msg.Y == 0 {
			box := m.layoutMetrics()
			badgeW := lipgloss.Width(m.followBadge())
			if msg.X >= 1+box.innerW-badgeW && msg.X < 1+box.innerW {
				m.jumpToCurrent()
			}
		}
		return
	}

	box := m.layoutMetrics()

	// Wheel / trackpad scrolling (lazygit-style 2-line step, immediate clamping, zero overscroll debt).
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		if box.wide &&
			msg.X >= box.sidebarX && msg.X < box.sidebarX+box.sidebarW &&
			msg.Y >= box.sidebarTopY && msg.Y < box.sidebarTopY+box.contentH &&
			m.sidebarMaxScroll() > 0 {
			m.scrollSidebarBy(-mouseScrollLines)
			return
		}
		m.scrollBy(-mouseScrollLines)
		return
	case tea.MouseButtonWheelDown:
		if box.wide &&
			msg.X >= box.sidebarX && msg.X < box.sidebarX+box.sidebarW &&
			msg.Y >= box.sidebarTopY && msg.Y < box.sidebarTopY+box.contentH &&
			m.sidebarMaxScroll() > 0 {
			m.scrollSidebarBy(mouseScrollLines)
			return
		}
		m.scrollBy(mouseScrollLines)
		return
	}

	if msg.Action == tea.MouseActionRelease {
		m.draggingScrollbar = false
		return
	}

	if msg.Action == tea.MouseActionMotion && m.draggingScrollbar {
		m.scrubScrollbarTo(msg.Y, box)
		return
	}

	if msg.Button != tea.MouseButtonLeft || msg.Action != tea.MouseActionPress {
		return
	}
	m.draggingScrollbar = false

	// Top bar clicks: follow badge & narrow project tabs.
	if msg.Y == 0 {
		badgeW := lipgloss.Width(m.followBadge())
		badgeStartX := 1 + box.innerW - badgeW
		if msg.X >= badgeStartX && msg.X < 1+box.innerW {
			m.jumpToCurrent()
			m.ensureSidebarSelectedVisible()
			return
		}
		if !box.wide {
			tabsBudget := maxInt(8, box.innerW-badgeW-1)
			_, hits := m.buildProjectTabs(tabsBudget)
			for _, h := range hits {
				if msg.X >= 1+h.startX && msg.X < 1+h.endX {
					m.selectProjectDefaultTrack(h.projectIdx)
					return
				}
			}
		}
		return
	}

	// Wide layout sidebar clicks.
	if box.wide &&
		msg.X >= box.sidebarX && msg.X < box.sidebarX+box.sidebarW &&
		msg.Y >= box.sidebarTopY && msg.Y < box.sidebarTopY+box.contentH {
		rows, _ := m.buildSidebarRows(box.sidebarW)
		start := m.sidebarScroll
		maxS := maxInt(0, len(rows)-box.contentH)
		if start > maxS {
			start = maxS
		}
		if start < 0 {
			start = 0
		}
		idx := start + (msg.Y - box.sidebarTopY)
		if idx >= 0 && idx < len(rows) {
			row := rows[idx]
			switch row.kind {
			case sidebarRowProject:
				if row.projectIdx >= 0 && row.projectIdx < len(m.state.Projects) {
					name := m.state.Projects[row.projectIdx].Name
					if m.projectExpanded == nil {
						m.projectExpanded = map[string]bool{}
					}
					m.projectExpanded[name] = !m.isProjectExpanded(row.projectIdx)
					m.clampSidebarScroll()
				}
			case sidebarRowTrack:
				m.mode = followPinned
				m.projectIdx = row.projectIdx
				m.trackIdx = row.trackIdx
				m.scroll = 0
				m.syncFollowModeWithSelection()
			case sidebarRowCompletedToggle:
				if row.projectIdx >= 0 && row.projectIdx < len(m.state.Projects) {
					name := m.state.Projects[row.projectIdx].Name
					if m.completedExpanded == nil {
						m.completedExpanded = map[string]bool{}
					}
					m.completedExpanded[name] = !m.completedExpanded[name]
					m.clampSidebarScroll()
				}
			}
		}
		return
	}

	// Narrow layout "other:" tracks bar clicks.
	if !box.wide && box.hasOtherLine && msg.Y == box.otherLineY {
		proj, tr := m.currentSelection()
		_, hits := m.buildOtherTracksLine(proj, tr, box.innerW)
		for _, h := range hits {
			if msg.X >= 1+h.startX && msg.X < 1+h.endX {
				m.mode = followPinned
				m.trackIdx = h.trackIdx
				m.scroll = 0
				m.syncFollowModeWithSelection()
				return
			}
		}
		return
	}

	// Main task list clicks: scrollbar scrubbing.
	if msg.X >= box.listX && msg.X < box.listX+box.listW &&
		msg.Y >= box.listTopY && msg.Y < box.listTopY+box.listH {
		proj, tr := m.currentSelection()
		if proj == nil || tr == nil || len(tr.Todos) == 0 {
			return
		}
		lines := m.buildTodoLines(proj.Name, tr, box.listW, box.compact)
		showScrollbar := len(lines) > box.listH && box.listW > 12
		if showScrollbar && msg.X >= box.listX+box.listW-2 {
			m.draggingScrollbar = true
			m.scrubScrollbarTo(msg.Y, box)
		}
	}
}

func (m model) maxScroll() int {
	proj, tr := m.currentSelection()
	if proj == nil || tr == nil || len(tr.Todos) == 0 {
		return 0
	}
	listW, listH, compact := m.viewportMetrics()
	lines := m.buildTodoLines(proj.Name, tr, listW, compact)
	if len(lines) > listH && listW > 12 {
		lines = m.buildTodoLines(proj.Name, tr, listW-2, compact)
	}
	return maxInt(0, len(lines)-listH)
}

func (m *model) clampScroll() {
	maxS := m.maxScroll()
	if m.scroll > maxS {
		m.scroll = maxS
	}
	if m.scroll < 0 {
		m.scroll = 0
	}
}

func (m *model) scrollBy(delta int) {
	m.scroll += delta
	m.clampScroll()
}

func (m model) buildTodoLines(projectName string, tr *store.Track, width int, compact bool) []string {
	var doingItems, blockedItems, todoItems, doneItems []store.Todo
	for _, td := range tr.Todos {
		switch td.Status {
		case store.StatusDoing:
			doingItems = append(doingItems, td)
		case store.StatusBlocked:
			blockedItems = append(blockedItems, td)
		case store.StatusDone:
			doneItems = append(doneItems, td)
		default:
			todoItems = append(todoItems, td)
		}
	}

	isFlashed := func(id int) bool {
		if !m.flashActive || m.state.LastEvent == nil {
			return false
		}
		return m.state.LastEvent.Project == projectName &&
			m.state.LastEvent.Track == tr.Name &&
			m.flashTodoID == id
	}

	var lines []string

	if len(doingItems) > 0 {
		if !compact {
			lines = append(lines, styleSectionHeader.Render("NOW"))
		}
		for _, td := range doingItems {
			lines = append(lines, renderDoingItem(td, width, isFlashed(td.ID))...)
		}
		if len(blockedItems) > 0 || len(todoItems) > 0 || len(doneItems) > 0 {
			lines = append(lines, "")
		}
	}

	if len(blockedItems) > 0 {
		if !compact {
			lines = append(lines, styleSectionHeader.Render("BLOCKED"))
		}
		for _, td := range blockedItems {
			lines = append(lines, renderBlockedItem(td, width, isFlashed(td.ID))...)
		}
		if len(todoItems) > 0 || len(doneItems) > 0 {
			lines = append(lines, "")
		}
	}

	if len(todoItems) > 0 {
		if !compact {
			lines = append(lines, styleSectionHeader.Render("NEXT"))
		}
		for _, td := range todoItems {
			lines = append(lines, renderTodoItem(td, width, isFlashed(td.ID))...)
		}
		if len(doneItems) > 0 {
			lines = append(lines, "")
		}
	}

	if len(doneItems) > 0 {
		if compact {
			if len(doingItems) > 0 || len(blockedItems) > 0 || len(todoItems) > 0 {
				lines = append(lines, styleDivider.Render(strings.Repeat("─", maxInt(1, width))))
			}
		} else {
			lines = append(lines, styleSectionHeader.Render(fmt.Sprintf("DONE (%d)", len(doneItems))))
		}

		sort.Slice(doneItems, func(i, j int) bool { return doneItems[i].ID > doneItems[j].ID })

		for _, td := range doneItems {
			lines = append(lines, renderDoneItem(td, width, isFlashed(td.ID))...)
		}
	}
	return lines
}

func (m model) renderTodoList(projectName string, tr *store.Track, width, height int, compact bool) string {
	if len(tr.Todos) == 0 {
		return styleFooter.Render("No todos in this track yet.")
	}

	lines := m.buildTodoLines(projectName, tr, width, compact)
	showScrollbar := len(lines) > height && width > 12
	contentW := width
	if showScrollbar {
		contentW = width - 2
		lines = m.buildTodoLines(projectName, tr, contentW, compact)
	}

	total := len(lines)
	maxS := maxInt(0, total-height)
	scroll := m.scroll
	if scroll > maxS {
		scroll = maxS
	}
	if scroll < 0 {
		scroll = 0
	}
	end := minInt(total, scroll+height)
	visibleLines := make([]string, 0, height)
	visibleLines = append(visibleLines, lines[scroll:end]...)

	for len(visibleLines) < height {
		visibleLines = append(visibleLines, "")
	}

	if !showScrollbar {
		return strings.Join(visibleLines, "\n")
	}

	thumbSize := maxInt(1, (height*height)/total)
	if thumbSize > height {
		thumbSize = height
	}
	thumbStart := 0
	if maxS > 0 && height > thumbSize {
		thumbStart = (scroll * (height - thumbSize)) / maxS
	}
	thumbEnd := thumbStart + thumbSize

	out := make([]string, height)
	for i := 0; i < height; i++ {
		line := visibleLines[i]
		lw := lipgloss.Width(line)
		pad := contentW - lw
		if pad < 0 {
			pad = 0
		}
		bar := styleScrollTrack.Render("│")
		if i >= thumbStart && i < thumbEnd {
			bar = styleScrollThumb.Render("┃")
		}
		out[i] = line + strings.Repeat(" ", pad+1) + bar
	}
	return strings.Join(out, "\n")
}

func renderDoingItem(td store.Todo, width int, flashed bool) []string {
	idStr := fmt.Sprintf("#%d", td.ID)
	tag := "NOW"
	if flashed {
		tag = "★ NOW"
	}
	tagRendered := styleFlashTag.Render(tag)
	if !flashed {
		tagRendered = styleDoingBar.Render(tag)
	}
	prefix := styleDoingBar.Render("▎● ") + styleTodoID.Render(idStr+" ")
	prefixW := lipgloss.Width(prefix)
	tagW := lipgloss.Width(tagRendered)

	firstBudget := maxInt(10, width-prefixW-tagW-2)
	wrapped := wrapWords(td.Title, firstBudget)
	out := make([]string, 0, len(wrapped))
	for i, part := range wrapped {
		if i == 0 {
			left := prefix + styleDoingTitle.Render(part)
			out = append(out, joinLeftRight(left, tagRendered, width))
		} else {
			indent := styleDoingBar.Render("▎") + strings.Repeat(" ", maxInt(1, prefixW-1))
			out = append(out, indent+styleDoingTitle.Render(part))
		}
	}
	return out
}

func renderBlockedItem(td store.Todo, width int, flashed bool) []string {
	idStr := fmt.Sprintf("#%d", td.ID)
	tag := "WAIT"
	if flashed {
		tag = "★ WAIT"
	}
	tagRendered := styleBlockedBar.Render(tag)
	prefix := styleBlockedBar.Render("▎▲ ") + styleTodoID.Render(idStr+" ")
	prefixW := lipgloss.Width(prefix)
	tagW := lipgloss.Width(tagRendered)

	firstBudget := maxInt(10, width-prefixW-tagW-2)
	wrapped := wrapWords(td.Title, firstBudget)
	out := make([]string, 0, len(wrapped)+1)
	for i, part := range wrapped {
		if i == 0 {
			left := prefix + styleBlockedTitle.Render(part)
			out = append(out, joinLeftRight(left, tagRendered, width))
		} else {
			indent := styleBlockedBar.Render("▎") + strings.Repeat(" ", maxInt(1, prefixW-1))
			out = append(out, indent+styleBlockedTitle.Render(part))
		}
	}
	if td.Reason != "" {
		reasonPrefix := styleBlockedBar.Render("▎  ↳ ")
		rBudget := maxInt(10, width-lipgloss.Width(reasonPrefix)-1)
		for i, part := range wrapWords(td.Reason, rBudget) {
			if i == 0 {
				out = append(out, reasonPrefix+styleBlockedReason.Render(part))
			} else {
				out = append(out, styleBlockedBar.Render("▎    ")+styleBlockedReason.Render(part))
			}
		}
	}
	return out
}

func renderTodoItem(td store.Todo, width int, flashed bool) []string {
	idStr := fmt.Sprintf("#%d", td.ID)
	prefix := " " + styleTodoBullet.Render("○ ") + styleTodoID.Render(idStr+" ")
	prefixW := lipgloss.Width(prefix)

	tagRendered := ""
	tagW := 0
	if flashed {
		tagRendered = styleFlashTag.Render("NEW")
		tagW = lipgloss.Width(tagRendered) + 1
	}

	budget := maxInt(10, width-prefixW-tagW)
	wrapped := wrapWords(td.Title, budget)
	out := make([]string, 0, len(wrapped))
	for i, part := range wrapped {
		if i == 0 {
			left := prefix + styleTodoTitle.Render(part)
			if flashed {
				out = append(out, joinLeftRight(left, tagRendered, width))
			} else {
				out = append(out, left)
			}
		} else {
			out = append(out, strings.Repeat(" ", prefixW)+styleTodoTitle.Render(part))
		}
	}
	return out
}

func renderDoneItem(td store.Todo, width int, flashed bool) []string {
	idStr := fmt.Sprintf("#%d", td.ID)
	prefix := " " + styleDoneBullet.Render("✓ ") + styleTodoID.Render(idStr+" ")
	prefixW := lipgloss.Width(prefix)

	tagRendered := ""
	tagW := 0
	if flashed {
		tagRendered = styleDoneBullet.Render("DONE")
		tagW = lipgloss.Width(tagRendered) + 1
	}

	budget := maxInt(8, width-prefixW-tagW)
	title := truncateVisual(td.Title, budget)
	left := prefix + styleDoneTitle.Render(title)
	if flashed {
		return []string{joinLeftRight(left, tagRendered, width)}
	}
	return []string{left}
}

type otherTrackHit struct {
	trackIdx int
	startX   int
	endX     int
}

func (m model) buildOtherTracksLine(proj *store.Project, active *store.Track, width int) (string, []otherTrackHit) {
	if proj == nil || len(proj.Tracks) <= 1 {
		return "", nil
	}
	const prefix = "other: "
	const sep = " · "
	prefixW := lipgloss.Width(prefix)
	sepW := lipgloss.Width(sep)

	var items []string
	var hits []otherTrackHit
	x := prefixW
	for j, tr := range proj.Tracks {
		if active != nil && tr.Name == active.Name {
			continue
		}
		_, _, _, done := tr.Counts()
		label := fmt.Sprintf("%s %d/%d", tr.Name, done, len(tr.Todos))
		lw := lipgloss.Width(label)
		if len(items) > 0 {
			x += sepW
		}
		if x < width {
			endX := minInt(width, x+lw)
			hits = append(hits, otherTrackHit{
				trackIdx: j,
				startX:   x,
				endX:     endX,
			})
		}
		x += lw
		items = append(items, label)
	}
	if len(items) == 0 {
		return "", nil
	}
	line := prefix + strings.Join(items, sep)
	return styleFooter.Render(truncateVisual(line, width)), hits
}

func (m model) renderOtherTracksLine(proj *store.Project, active *store.Track, width int) string {
	s, _ := m.buildOtherTracksLine(proj, active, width)
	return s
}

func renderProgressBar(done, total, width int) string {
	if width <= 0 {
		return ""
	}
	filled := 0
	if total > 0 {
		filled = (done * width) / total
		if done > 0 && filled == 0 {
			filled = 1
		}
		if filled > width {
			filled = width
		}
	}
	empty := width - filled
	fillStyle := styleBarFilled
	if total > 0 && done == total {
		fillStyle = styleBarDone
	}
	return fillStyle.Render(strings.Repeat("━", filled)) + styleBarEmpty.Render(strings.Repeat("─", empty))
}

func joinLeftRight(left, right string, width int) string {
	lw := lipgloss.Width(left)
	rw := lipgloss.Width(right)
	gap := width - lw - rw
	if gap < 1 {
		gap = 1
	}
	return left + strings.Repeat(" ", gap) + right
}

func truncateVisual(s string, maxW int) string {
	if maxW <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= maxW {
		return s
	}
	if maxW == 1 {
		return "…"
	}
	runes := []rune(s)
	var b strings.Builder
	cur := 0
	for _, r := range runes {
		rw := lipgloss.Width(string(r))
		if cur+rw > maxW-1 {
			break
		}
		b.WriteRune(r)
		cur += rw
	}
	b.WriteRune('…')
	return b.String()
}

func wrapWords(s string, maxW int) []string {
	if maxW <= 4 {
		return []string{truncateVisual(s, maxW)}
	}
	words := strings.Fields(s)
	if len(words) == 0 {
		return []string{""}
	}
	var lines []string
	cur := ""
	curW := 0

	flushLongToken := func(token string) {
		var b strings.Builder
		w := 0
		for _, r := range token {
			rw := lipgloss.Width(string(r))
			if w > 0 && w+rw > maxW {
				lines = append(lines, b.String())
				b.Reset()
				w = 0
			}
			b.WriteRune(r)
			w += rw
		}
		if b.Len() > 0 {
			cur = b.String()
			curW = w
		}
	}

	for _, word := range words {
		ww := lipgloss.Width(word)
		if cur == "" {
			if ww <= maxW {
				cur = word
				curW = ww
			} else {
				flushLongToken(word)
			}
			continue
		}
		if curW+1+ww <= maxW {
			cur += " " + word
			curW += 1 + ww
		} else {
			lines = append(lines, cur)
			cur = ""
			curW = 0
			if ww <= maxW {
				cur = word
				curW = ww
			} else {
				flushLongToken(word)
			}
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
