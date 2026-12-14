package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/imeelinew/pace/internal/store"
)

func mkGitDir(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestTUIRenderNarrowAndWide(t *testing.T) {
	s := store.NewEmptyState()
	_, _ = s.AddTodos("kit", "settings-redesign", []string{
		"[x] Design store",
		"[~] Build CLI",
		"Build TUI",
		"Deploy prod",
	}, true, false)
	_, _ = s.BlockTodos("kit", "settings-redesign", []int{4}, "等待发布确认")
	_, _ = s.AddTodos(store.TempProject, store.TempTrack, []string{"[~] Quick check"}, true, false)

	m := model{
		state:  s,
		mode:   followTemp,
		width:  44,
		height: 20,
	}
	m.initFollowTarget()

	narrow := m.View()
	if !strings.Contains(narrow, "TEMP") || strings.Contains(narrow, "LIVE") || !strings.Contains(narrow, "Quick check") {
		t.Fatalf("unexpected narrow render:\n%s", narrow)
	}

	m.mode = followPinned
	m.selectByName("kit", "settings-redesign")
	m.width = 100
	m.height = 24
	wide := m.View()
	if !strings.Contains(wide, "PACE") || !strings.Contains(wide, "BLOCKED") || !strings.Contains(wide, "等待发布确认") {
		t.Fatalf("unexpected wide render:\n%s", wide)
	}
}

func TestTUITempModeIsolatesOtherReposAndSessionsAndAutoUpgradesOnBind(t *testing.T) {
	s := store.NewEmptyState()
	repoKit := mkGitDir(t, "repo-kit")
	repoScratch := mkGitDir(t, "repo-scratch")
	_, _ = s.AddTodos("kit", "v1", []string{"[~] Repo task"}, true, false)
	if _, err := s.BindDir(repoKit, "kit", "v1"); err != nil {
		t.Fatal(err)
	}

	// Open TUI with a dedicated sessionID when no temp track exists for this session yet.
	m := model{
		cwd:       repoScratch,
		sessionID: "block:aaa111-0000",
		state:     s,
		lastSeq:   s.LastEvent.Seq,
		width:     100,
		height:    20,
	}
	m.initFollowTarget()

	if m.mode != followTemp {
		t.Fatalf("expected followTemp mode, got %v", m.mode)
	}
	if proj, tr := m.currentSelection(); proj != nil || tr != nil {
		t.Fatalf("expected empty temp selection, got %v/%v", proj, tr)
	}
	if view := m.View(); !strings.Contains(view, "TEMP") || !strings.Contains(view, "No temp tasks yet.") {
		t.Fatalf("expected empty temp view, got:\n%s", view)
	}

	// Unrelated repo updates -> TEMP mode must NOT jump or flash.
	_, _ = s.AddTodos("kit", "v1", []string{"Another repo task"}, false, false)
	nextM, _ := m.Update(stateReloadMsg{state: s})
	m = nextM.(model)
	if proj, _ := m.currentSelection(); proj != nil {
		t.Fatalf("TEMP mode leaked into %s on unrelated repo update", proj.Name)
	}
	if m.flashActive {
		t.Fatalf("TEMP mode should not flash on unrelated repo update")
	}

	// Another session's TEMP update -> must NOT jump or flash!
	_, _ = s.AddTodos(store.TempProject, "s-bbb222", []string{"[~] Other session"}, true, false)
	s.BindSession("block:bbb222-9999", "s-bbb222")
	nextM, _ = m.Update(stateReloadMsg{state: s})
	m = nextM.(model)
	if proj, _ := m.currentSelection(); proj != nil {
		t.Fatalf("TEMP session A leaked into other session's track")
	}
	if m.flashActive {
		t.Fatalf("TEMP session A should not flash on session B update")
	}

	// Own session's TEMP update -> follows and flashes!
	_, _ = s.AddTodos(store.TempProject, "s-aaa111", []string{"[~] Scratch item"}, true, false)
	s.BindSession("block:aaa111-0000", "s-aaa111")
	nextM, _ = m.Update(stateReloadMsg{state: s})
	m = nextM.(model)
	proj, tr := m.currentSelection()
	if proj == nil || tr == nil || proj.Name != store.TempProject || tr.Name != "s-aaa111" {
		t.Fatalf("expected temp/s-aaa111, got %v/%v", proj, tr)
	}
	if !m.flashActive {
		t.Fatalf("expected flash on own temp session update")
	}

	// Binding cwd's git repo auto-upgrades from TEMP to GIT.
	_, _ = s.AddTodos("scratch", "main", []string{"[~] Real work"}, true, false)
	if _, err := s.BindDir(repoScratch, "scratch", "main"); err != nil {
		t.Fatal(err)
	}
	nextM, _ = m.Update(stateReloadMsg{state: s})
	m = nextM.(model)
	if m.mode != followGit {
		t.Fatalf("expected auto-upgrade to followGit, got %v", m.mode)
	}
	if view := m.View(); !strings.Contains(view, "● GIT") {
		t.Fatalf("expected ● GIT badge after auto-upgrade, got:\n%s", view)
	}
	proj, tr = m.currentSelection()
	if proj == nil || tr == nil || proj.Name != "scratch" || tr.Name != "main" {
		t.Fatalf("expected scratch/main after bind, got %v/%v", proj, tr)
	}
}

func TestTUIKeybindingsUpDownCrossProjectsAndTab(t *testing.T) {
	s := store.NewEmptyState()
	repoKit := mkGitDir(t, "repo-kit")
	_, _ = s.AddTodos("kit", "a", []string{"Task A"}, false, false)
	_, _ = s.AddTodos("kit", "b", []string{"Task B"}, false, false)
	_, _ = s.AddTodos("work", "c", []string{"Task C"}, false, false)
	if _, err := s.BindDir(repoKit, "kit", "a"); err != nil {
		t.Fatal(err)
	}

	m := model{
		cwd:     repoKit,
		state:   s,
		lastSeq: s.LastEvent.Seq,
		width:   100,
		height:  20,
	}
	m.initFollowTarget()

	sendKey := func(k tea.KeyMsg) {
		t.Helper()
		nextM, _ := m.Update(k)
		m = nextM.(model)
	}

	// Down moves kit/a -> kit/b -> work/c (crosses project boundary)
	sendKey(tea.KeyMsg{Type: tea.KeyDown})
	proj, tr := m.currentSelection()
	if proj.Name != "kit" || tr.Name != "b" || m.mode != followPinned {
		t.Fatalf("after down 1 expected kit/b (pinned), got %s/%s (%v)", proj.Name, tr.Name, m.mode)
	}

	sendKey(tea.KeyMsg{Type: tea.KeyDown})
	proj, tr = m.currentSelection()
	if proj.Name != "work" || tr.Name != "c" {
		t.Fatalf("after down 2 expected work/c across project boundary, got %s/%s", proj.Name, tr.Name)
	}

	// Up moves back across project boundary work/c -> kit/b
	sendKey(tea.KeyMsg{Type: tea.KeyUp})
	proj, tr = m.currentSelection()
	if proj.Name != "kit" || tr.Name != "b" {
		t.Fatalf("after up expected kit/b, got %s/%s", proj.Name, tr.Name)
	}

	// Tab switches project kit -> work -> kit
	sendKey(tea.KeyMsg{Type: tea.KeyTab})
	proj, tr = m.currentSelection()
	if proj.Name != "work" || tr.Name != "c" {
		t.Fatalf("after tab expected work/c, got %s/%s", proj.Name, tr.Name)
	}

	// Removed keys (h, l, j, k, 1) must be no-ops
	for _, r := range []rune{'h', 'l', 'j', 'k', '1'} {
		sendKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	proj, tr = m.currentSelection()
	if proj.Name != "work" || tr.Name != "c" {
		t.Fatalf("removed keys should not move selection, got %s/%s", proj.Name, tr.Name)
	}

	// 'f' returns from browsing another track back to GIT
	if view := m.View(); !strings.Contains(view, "↩ CURRENT") || strings.Contains(view, "PINNED") {
		t.Fatalf("expected ↩ CURRENT button while browsing another track, got:\n%s", view)
	}
	sendKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}})
	proj, tr = m.currentSelection()
	if m.mode != followGit || proj.Name != "kit" || tr.Name != "a" {
		t.Fatalf("expected f to return to followGit kit/a, got %s/%s (%v)", proj.Name, tr.Name, m.mode)
	}
	// Pressing 'f' when already on current track stays in followGit (never enters PINNED)
	sendKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}})
	proj, tr = m.currentSelection()
	if m.mode != followGit || proj.Name != "kit" || tr.Name != "a" {
		t.Fatalf("expected f on current track to stay in followGit kit/a, got %s/%s (%v)", proj.Name, tr.Name, m.mode)
	}

	// Manually moving away shows ↩ CURRENT, and manually moving back to kit/a hides it and restores ● GIT
	sendKey(tea.KeyMsg{Type: tea.KeyDown})
	if m.mode != followPinned || !strings.Contains(m.View(), "↩ CURRENT") {
		t.Fatalf("expected ↩ CURRENT after moving away to kit/b, got mode=%v", m.mode)
	}
	sendKey(tea.KeyMsg{Type: tea.KeyUp})
	if m.mode != followGit || strings.Contains(m.View(), "↩ CURRENT") || !strings.Contains(m.View(), "● GIT") {
		t.Fatalf("expected manual return to kit/a to hide ↩ CURRENT and restore ● GIT, got mode=%v", m.mode)
	}
}

func TestTUIGitProjectFollowsNewTracksAndIgnoresOtherRepos(t *testing.T) {
	s := store.NewEmptyState()
	repoKit := mkGitDir(t, "repo-kit")
	repoMini := mkGitDir(t, "repo-miniapp")
	_, _ = s.AddTodos("kit", "settings-redesign", []string{"[~] 重构设置页"}, true, false)
	if _, err := s.BindDir(repoKit, "kit", "settings-redesign"); err != nil {
		t.Fatal(err)
	}
	// Another repo becomes globally active
	_, _ = s.AddTodos("work", "miniapp", []string{"[~] 联调小程序"}, true, false)
	if _, err := s.BindDir(repoMini, "work", "miniapp"); err != nil {
		t.Fatal(err)
	}

	// Open TUI inside repoKit/Sources
	m := model{
		cwd:     filepath.Join(repoKit, "Sources"),
		state:   s,
		lastSeq: s.LastEvent.Seq,
		width:   60,
		height:  20,
	}
	m.initFollowTarget()

	if m.mode != followGit {
		t.Fatalf("expected followGit mode, got %v", m.mode)
	}
	proj, tr := m.currentSelection()
	if proj == nil || tr == nil || proj.Name != "kit" || tr.Name != "settings-redesign" {
		t.Fatalf("expected kit/settings-redesign, got %v/%v", proj, tr)
	}

	// Unrelated repo updates -> pane must NOT jump or flash
	_, _ = s.AddTodos("work", "miniapp", []string{"另一个仓库的新任务"}, false, false)
	nextModel, _ := m.Update(stateReloadMsg{state: s})
	updated := nextModel.(model)
	proj, tr = updated.currentSelection()
	if proj.Name != "kit" || tr.Name != "settings-redesign" {
		t.Fatalf("pane jumped away to %s/%s on unrelated repo event", proj.Name, tr.Name)
	}
	if updated.flashActive {
		t.Fatalf("pane should not flash for unrelated repo event")
	}

	// New track created inside the SAME project `kit` -> pane auto-follows kit/v0.8 and flashes!
	_, _ = s.AddTodos("kit", "v0.8", []string{"[~] 准备 0.8 发版"}, true, false)
	nextModel, _ = updated.Update(stateReloadMsg{state: s})
	updated = nextModel.(model)
	proj, tr = updated.currentSelection()
	if proj.Name != "kit" || tr.Name != "v0.8" {
		t.Fatalf("expected auto-follow to kit/v0.8, got %s/%s", proj.Name, tr.Name)
	}
	if !updated.flashActive {
		t.Fatalf("expected flash when new track in bound project updates")
	}
}

func TestWrapWordsCJK(t *testing.T) {
	lines := wrapWords("实现全局并发存储与文件锁机制并在窄屏下自动换行", 16)
	if len(lines) < 3 {
		t.Fatalf("expected CJK text to wrap cleanly across >=3 lines, got %v", lines)
	}
	joined := strings.Join(lines, "")
	if joined != "实现全局并发存储与文件锁机制并在窄屏下自动换行" {
		t.Fatalf("wrap dropped characters: got %q", joined)
	}
}

func TestMouseWheelScrollAndClamping(t *testing.T) {
	s := store.NewEmptyState()
	var titles []string
	titles = append(titles, "[~] Active task at top")
	for i := 1; i <= 20; i++ {
		titles = append(titles, fmt.Sprintf("[x] Completed item %d", i))
	}
	_, _ = s.AddTodos("kit", "paste-redesign", titles, false, false)

	m := model{
		state:     s,
		envTarget: "kit/paste-redesign",
		width:     100,
		height:    16,
	}
	m.initFollowTarget()

	viewTop := m.View()
	if !strings.Contains(viewTop, "Active task at top") || !strings.Contains(viewTop, "┃") {
		t.Fatalf("expected top active task and scrollbar:\n%s", viewTop)
	}

	nextM, _ := m.Update(tea.MouseMsg{Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	m = nextM.(model)
	if m.scroll != mouseScrollLines {
		t.Fatalf("expected scroll=%d after wheel down, got %d", mouseScrollLines, m.scroll)
	}

	maxS := m.maxScroll()
	for i := 0; i < 40; i++ {
		nextM, _ = m.Update(tea.MouseMsg{Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
		m = nextM.(model)
	}
	if m.scroll != maxS {
		t.Fatalf("expected scroll clamped at maxScroll=%d, got %d", maxS, m.scroll)
	}

	nextM, _ = m.Update(tea.MouseMsg{Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress})
	m = nextM.(model)
	if m.scroll != maxS-mouseScrollLines {
		t.Fatalf("expected immediate scroll up to %d, got %d", maxS-mouseScrollLines, m.scroll)
	}

	// Scrollbar click & drag scrubbing
	box := m.layoutMetrics()
	scrollX := box.listX + box.listW - 1
	nextM, _ = m.Update(tea.MouseMsg{X: scrollX, Y: box.listTopY, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = nextM.(model)
	if !m.draggingScrollbar || m.scroll != 0 {
		t.Fatalf("expected scrollbar press at top to scrub to 0 (dragging=%v, scroll=%d)", m.draggingScrollbar, m.scroll)
	}
	nextM, _ = m.Update(tea.MouseMsg{X: scrollX, Y: box.listTopY + box.listH - 1, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	m = nextM.(model)
	if m.scroll != maxS {
		t.Fatalf("expected scrollbar drag to bottom to scrub to %d, got %d", maxS, m.scroll)
	}
	nextM, _ = m.Update(tea.MouseMsg{X: scrollX, Y: box.listTopY + box.listH - 1, Button: tea.MouseButtonNone, Action: tea.MouseActionRelease})
	m = nextM.(model)
	if m.draggingScrollbar {
		t.Fatalf("expected draggingScrollbar cleared on release")
	}
}

func TestMouseClicksWideAndNarrowAndSidebarScroll(t *testing.T) {
	s := store.NewEmptyState()
	repoWeb := mkGitDir(t, "repo-web")
	_, _ = s.AddTodos("web", "auth", []string{
		"[~] Active",
		"[x] D1", "[x] D2", "[x] D3", "[x] D4", "[x] D5", "[x] D6",
	}, false, false)
	_, _ = s.AddTodos("web", "billing", []string{"[~] Stripe"}, false, false)
	_, _ = s.AddTodos("api", "v2", []string{"[~] GraphQL"}, false, false)
	if _, err := s.BindDir(repoWeb, "web", "auth"); err != nil {
		t.Fatal(err)
	}

	// Wide mode tests: all done items render without collapsing, sidebar click, badge click
	m := model{
		cwd:     repoWeb,
		state:   s,
		lastSeq: s.LastEvent.Seq,
		width:   100,
		height:  24,
	}
	m.initFollowTarget()

	view := m.View()
	if !strings.Contains(view, "D1") || !strings.Contains(view, "D6") || strings.Contains(view, "earlier done") {
		t.Fatalf("expected all completed items rendered without collapsing:\n%s", view)
	}

	// Click api/v2 in left sidebar
	box := m.layoutMetrics()
	rows, _ := m.buildSidebarRows(box.sidebarW)
	apiTrackRow := -1
	for i, r := range rows {
		if r.projectIdx == 1 && r.trackIdx == 0 {
			apiTrackRow = i
			break
		}
	}
	if apiTrackRow < 0 {
		t.Fatalf("could not locate api/v2 row in sidebar")
	}
	nextM, _ := m.Update(tea.MouseMsg{X: box.sidebarX + 3, Y: box.sidebarTopY + apiTrackRow, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = nextM.(model)
	proj, tr := m.currentSelection()
	if m.mode != followPinned || proj.Name != "api" || tr.Name != "v2" {
		t.Fatalf("expected sidebar click to select api/v2 (pinned), got %s/%s (%v)", proj.Name, tr.Name, m.mode)
	}

	// Click follow badge on top bar to return to GIT (web/auth)
	nextM, _ = m.Update(tea.MouseMsg{X: 1 + box.innerW - 2, Y: 0, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = nextM.(model)
	proj, tr = m.currentSelection()
	if m.mode != followGit || proj.Name != "web" || tr.Name != "auth" {
		t.Fatalf("expected badge click to return to GIT web/auth, got %s/%s (%v)", proj.Name, tr.Name, m.mode)
	}

	// Narrow mode tests: project tab click & "other:" track click
	m.width = 50
	m.height = 18
	box = m.layoutMetrics()
	if box.wide || !box.hasOtherLine {
		t.Fatalf("expected narrow layout with other tracks line, got %+v", box)
	}

	// Click "billing" in "other:" line
	_, otherHits := m.buildOtherTracksLine(&s.Projects[0], &s.Projects[0].Tracks[0], box.innerW)
	if len(otherHits) == 0 {
		t.Fatalf("expected other track hit targets")
	}
	nextM, _ = m.Update(tea.MouseMsg{X: 1 + otherHits[0].startX + 1, Y: box.otherLineY, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = nextM.(model)
	proj, tr = m.currentSelection()
	if proj.Name != "web" || tr.Name != "billing" {
		t.Fatalf("expected clicking other track to select web/billing, got %s/%s", proj.Name, tr.Name)
	}

	// Click "api" project tab on row 0
	_, tabHits := m.buildProjectTabs(box.innerW)
	if len(tabHits) < 2 {
		t.Fatalf("expected >=2 project tab hits, got %+v", tabHits)
	}
	nextM, _ = m.Update(tea.MouseMsg{X: 1 + tabHits[1].startX + 1, Y: 0, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = nextM.(model)
	proj, tr = m.currentSelection()
	if proj.Name != "api" || tr.Name != "v2" {
		t.Fatalf("expected clicking api tab to select api/v2, got %s/%s", proj.Name, tr.Name)
	}

	// Sidebar overflow scroll test in wide mode
	for i := 1; i <= 12; i++ {
		_, _ = s.AddTodos("api", fmt.Sprintf("track-%02d", i), []string{"Task"}, false, false)
	}
	m.width = 100
	m.height = 12
	box = m.layoutMetrics()
	if m.sidebarMaxScroll() <= 0 {
		t.Fatalf("expected overflowing sidebar")
	}
	nextM, _ = m.Update(tea.MouseMsg{X: box.sidebarX + 2, Y: box.sidebarTopY + 1, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	m = nextM.(model)
	if m.sidebarScroll != mouseScrollLines {
		t.Fatalf("expected sidebarScroll=%d after wheel down over sidebar, got %d", mouseScrollLines, m.sidebarScroll)
	}
}

func TestSidebarAutoCollapseAndToggle(t *testing.T) {
	s := store.NewEmptyState()
	repoPace := mkGitDir(t, "repo-pace")
	_, _ = s.AddTodos("pace", "init", []string{"[x] Done"}, false, false)
	if _, err := s.BindDir(repoPace, "pace", "init"); err != nil {
		t.Fatal(err)
	}
	_, _ = s.AddTodos("work", "miniapp", []string{"[!] Blocked task"}, false, false)
	for i := 1; i <= 6; i++ {
		_, _ = s.AddTodos("kit", fmt.Sprintf("old-%d", i), []string{"[x] Shipped"}, false, false)
	}
	// Make kit tracks have distinct timestamps so old-6 and old-5 are most recent
	kitProj := s.FindProject("kit")
	for i := range kitProj.Tracks {
		kitProj.Tracks[i].UpdatedAt = int64(1000 + i*10)
	}

	m := model{
		cwd:     repoPace,
		state:   s,
		lastSeq: s.LastEvent.Seq,
		width:   110,
		height:  24,
	}
	m.initFollowTarget()

	// pace (current/local) and work (has blocked track) are expanded; kit (all done, not selected) is auto-collapsed.
	if !m.isProjectExpanded(0) || !m.isProjectExpanded(1) || m.isProjectExpanded(2) {
		t.Fatalf("expected pace=expanded, work=expanded, kit=collapsed; got %v, %v, %v",
			m.isProjectExpanded(0), m.isProjectExpanded(1), m.isProjectExpanded(2))
	}
	view := m.View()
	if !strings.Contains(view, "▸ KIT") || !strings.Contains(view, "6 ✓") || strings.Contains(view, "old-1") {
		t.Fatalf("expected collapsed KIT summary row without old-1:\n%s", view)
	}

	// Down arrow skips collapsed kit tracks (pace/init -> work/miniapp -> wraps back to pace/init).
	nextM, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = nextM.(model)
	proj, tr := m.currentSelection()
	if proj.Name != "work" || tr.Name != "miniapp" {
		t.Fatalf("expected work/miniapp, got %s/%s", proj.Name, tr.Name)
	}
	nextM, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = nextM.(model)
	proj, tr = m.currentSelection()
	if proj.Name != "pace" || tr.Name != "init" {
		t.Fatalf("expected down to skip collapsed kit and wrap to pace/init, got %s/%s", proj.Name, tr.Name)
	}

	// Click "▸ KIT" header to expand it -> should show 2 recent completed tracks + "▸ 4 completed".
	box := m.layoutMetrics()
	rows, _ := m.buildSidebarRows(box.sidebarW)
	kitHeaderRow := -1
	for i, r := range rows {
		if r.kind == sidebarRowProject && r.projectIdx == 2 {
			kitHeaderRow = i
			break
		}
	}
	if kitHeaderRow < 0 {
		t.Fatalf("could not find KIT header row")
	}
	nextM, _ = m.Update(tea.MouseMsg{X: box.sidebarX + 2, Y: box.sidebarTopY + kitHeaderRow, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = nextM.(model)
	if !m.isProjectExpanded(2) {
		t.Fatalf("expected clicking KIT header to expand KIT")
	}
	view = m.View()
	if !strings.Contains(view, "old-6") || !strings.Contains(view, "old-5") || !strings.Contains(view, "4 completed") || strings.Contains(view, "old-1") {
		t.Fatalf("expected 2 recent completed tracks + 4 completed toggle:\n%s", view)
	}

	// Click "▸ 4 completed" to reveal all 6 completed tracks.
	rows, _ = m.buildSidebarRows(box.sidebarW)
	toggleRow := -1
	for i, r := range rows {
		if r.kind == sidebarRowCompletedToggle && r.projectIdx == 2 {
			toggleRow = i
			break
		}
	}
	if toggleRow < 0 {
		t.Fatalf("could not find completed toggle row")
	}
	nextM, _ = m.Update(tea.MouseMsg{X: box.sidebarX + 4, Y: box.sidebarTopY + toggleRow, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = nextM.(model)
	view = m.View()
	if !strings.Contains(view, "old-1") || !strings.Contains(view, "hide completed") {
		t.Fatalf("expected all completed tracks + hide completed toggle:\n%s", view)
	}

	// Click KIT header again to collapse it, then simulate new active agent event on KIT -> auto-expands!
	nextM, _ = m.Update(tea.MouseMsg{X: box.sidebarX + 2, Y: box.sidebarTopY + kitHeaderRow, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = nextM.(model)
	if m.isProjectExpanded(2) {
		t.Fatalf("expected clicking KIT header to collapse KIT")
	}
	_, _ = s.AddTodos("kit", "new-feature", []string{"[~] Start work"}, true, false)
	nextM, _ = m.Update(stateReloadMsg{state: s})
	m = nextM.(model)
	if !m.isProjectExpanded(2) {
		t.Fatalf("expected active agent update on KIT to auto-expand KIT")
	}
}

func TestProjectColorPaletteDistinctAndNoAccentClash(t *testing.T) {
	seen := map[string]int{}
	for i := range projectPalette {
		c := projectColorAt(i)
		if c.Light == "" || c.Dark == "" {
			t.Fatalf("expected non-empty adaptive color at index %d, got %+v", i, c)
		}
		if c == colorAccent || c.Light == colorAccent.Light || c.Dark == colorAccent.Dark {
			t.Fatalf("project palette index %d clashes with colorAccent (%+v)", i, colorAccent)
		}
		if prev, dup := seen[c.Light]; dup {
			t.Fatalf("duplicate light color %s at indices %d and %d", c.Light, prev, i)
		}
		seen[c.Light] = i
		if again := projectColorAt(i); again != c {
			t.Fatalf("expected deterministic color at index %d, got %v vs %v", i, c, again)
		}
	}
}
