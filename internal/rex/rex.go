package rex

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const BlockLabel = "pace"

type OpenOptions struct {
	Direction string // "", "left", "above", "below" ("right" is disallowed)
	Ratio     int    // 15..80, 0 = auto (30, or 40 when splitting above a shorter pane)
	Focus     bool   // default false so the agent pane stays focused
	Binary    string // path to pace binary; defaults to os.Executable()
}

type OpenResult struct {
	Opened      bool   `json:"opened"`
	AlreadyOpen bool   `json:"already_open"`
	BlockID     string `json:"block_id,omitempty"`
	WindowID    string `json:"window_id,omitempty"`
	NotInRex    bool   `json:"not_in_rex,omitempty"`
	Message     string `json:"message"`
}

type whoamiResp struct {
	SessionID string `json:"session_id"`
	WindowID  string `json:"window_id"`
	BlockID   string `json:"block_id"`
}

type blockInfo struct {
	BlockID  string `json:"block_id"`
	Label    string `json:"label"`
	WindowID string `json:"window_id"`
}

type blockListResp struct {
	Blocks []blockInfo `json:"blocks"`
}

type splitResp struct {
	BlockID  string `json:"block_id"`
	WindowID string `json:"window_id"`
}

type layoutNode struct {
	Rect    [4]float64  `json:"rect"` // [x, y, w, h]
	BlockID string      `json:"block_id,omitempty"`
	Split   *layoutSplit `json:"split,omitempty"`
}

type layoutSplit struct {
	Direction string      `json:"direction"`
	Ratio     float64     `json:"ratio"`
	Before    *layoutNode `json:"before,omitempty"`
	After     *layoutNode `json:"after,omitempty"`
}

type windowLayer struct {
	LayerID string      `json:"layer_id"`
	Kind    string      `json:"kind"`
	Layout  *layoutNode `json:"layout,omitempty"`
	Blocks  []blockInfo `json:"blocks"`
}

type windowInspectResp struct {
	SessionID      string        `json:"session_id"`
	WindowID       string        `json:"window_id"`
	FocusedBlockID string        `json:"focused_block_id"`
	Layers         []windowLayer `json:"layers"`
}

type procDetail struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type blockProcessResp struct {
	Child      *procDetail `json:"child"`
	Foreground *procDetail `json:"foreground"`
}

type placedBlock struct {
	BlockID string
	Label   string
	X, Y    float64
	W, H    float64
}

type splitDecision struct {
	AnchorBlockID string
	Direction     string
	Ratio         int
}

func runRex(args ...string) ([]byte, error) {
	bin, err := exec.LookPath("rex")
	if err != nil {
		return nil, errors.New("rex CLI not found in PATH")
	}
	cmd := exec.Command(bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("rex %s: %s", strings.Join(args, " "), msg)
	}
	return stdout.Bytes(), nil
}

func collectLayoutRects(node *layoutNode, out map[string][4]float64) {
	if node == nil {
		return
	}
	if node.BlockID != "" {
		out[node.BlockID] = node.Rect
	}
	if node.Split != nil {
		collectLayoutRects(node.Split.Before, out)
		collectLayoutRects(node.Split.After, out)
	}
}

func extractPlacedBlocks(win *windowInspectResp) []placedBlock {
	if win == nil {
		return nil
	}
	rects := map[string][4]float64{}
	labels := map[string]string{}
	var order []string
	seen := map[string]bool{}

	for _, layer := range win.Layers {
		collectLayoutRects(layer.Layout, rects)
		for _, blk := range layer.Blocks {
			labels[blk.BlockID] = blk.Label
			if !seen[blk.BlockID] {
				seen[blk.BlockID] = true
				order = append(order, blk.BlockID)
			}
		}
	}
	for id := range rects {
		if !seen[id] {
			seen[id] = true
			order = append(order, id)
		}
	}

	out := make([]placedBlock, 0, len(order))
	for _, id := range order {
		r, ok := rects[id]
		if !ok {
			r = [4]float64{0, 0, 1, 1}
		}
		out = append(out, placedBlock{
			BlockID: id,
			Label:   labels[id],
			X:       r[0],
			Y:       r[1],
			W:       r[2],
			H:       r[3],
		})
	}
	return out
}

func isPaceProcess(p *blockProcessResp) bool {
	if p == nil {
		return false
	}
	check := func(d *procDetail) bool {
		if d == nil {
			return false
		}
		if strings.EqualFold(strings.TrimSpace(d.Name), "pace") {
			return true
		}
		if d.Path != "" && strings.EqualFold(filepath.Base(d.Path), "pace") {
			return true
		}
		return false
	}
	return check(p.Foreground) || check(p.Child)
}

func blockRunsPace(sessionID, blockID string) bool {
	args := []string{"block", "call", "-b", blockID, "process"}
	if sessionID != "" {
		args = append([]string{"-s", sessionID}, args...)
	}
	raw, err := runRex(args...)
	if err != nil {
		return false
	}
	var resp blockProcessResp
	if err := json.Unmarshal(raw, &resp); err != nil {
		return false
	}
	return isPaceProcess(&resp)
}

// chooseSplitPlacement selects the anchor block, direction, and ratio following:
// - Never open to the right of the agent panel.
// - Left panels have higher priority than right panels.
// - Priority order: top > bottom, left > right.
func chooseSplitPlacement(agentBlockID string, blocks []placedBlock, requestedDir string, requestedRatio int) (splitDecision, error) {
	dir := strings.ToLower(strings.TrimSpace(requestedDir))
	if dir == "right" {
		return splitDecision{}, errors.New("opening pace to the right of the agent panel is disallowed; omit --split or use left, above, or below")
	}
	if dir != "" && dir != "left" && dir != "above" && dir != "below" {
		return splitDecision{}, fmt.Errorf("invalid --split %q: expected left, above, or below", requestedDir)
	}

	clampRatio := func(r int) int {
		if r < 15 {
			return 15
		}
		if r > 80 {
			return 80
		}
		return r
	}

	var agent placedBlock
	hasAgent := false
	for _, b := range blocks {
		if b.BlockID == agentBlockID {
			agent = b
			hasAgent = true
			break
		}
	}
	if !hasAgent {
		agent = placedBlock{BlockID: agentBlockID, X: 0, Y: 0, W: 1, H: 1}
	}

	// Explicit direction applies directly to the agent panel (left / above / below).
	if dir != "" {
		ratio := requestedRatio
		if ratio <= 0 {
			ratio = 30
		}
		return splitDecision{
			AnchorBlockID: agentBlockID,
			Direction:     dir,
			Ratio:         clampRatio(ratio),
		}, nil
	}

	const eps = 0.01
	var leftPanels []placedBlock
	for _, b := range blocks {
		if b.BlockID == agentBlockID {
			continue
		}
		if b.X+eps < agent.X {
			leftPanels = append(leftPanels, b)
		}
	}

	// Left panels take priority over right panels; among left panels, left > right and top > bottom.
	if len(leftPanels) > 0 {
		sort.Slice(leftPanels, func(i, j int) bool {
			if leftPanels[i].X+eps < leftPanels[j].X {
				return true
			}
			if leftPanels[j].X+eps < leftPanels[i].X {
				return false
			}
			return leftPanels[i].Y < leftPanels[j].Y
		})
		target := leftPanels[0]
		ratio := requestedRatio
		if ratio <= 0 {
			if target.H < 0.8 {
				ratio = 40
			} else {
				ratio = 30
			}
		}
		return splitDecision{
			AnchorBlockID: target.BlockID,
			Direction:     "above",
			Ratio:         clampRatio(ratio),
		}, nil
	}

	// No panels exist to the left of the agent panel.
	// Stay on the left side (never open to the right of the agent panel).
	autoDir := "above"
	if agent.W >= 0.7 {
		// Full-width / wide agent panel: open on the left so pace sits in a left panel.
		autoDir = "left"
	}
	ratio := requestedRatio
	if ratio <= 0 {
		ratio = 30
	}
	return splitDecision{
		AnchorBlockID: agentBlockID,
		Direction:     autoDir,
		Ratio:         clampRatio(ratio),
	}, nil
}

// OpenPane idempotently opens `pace` in a Rex split pane inside the current tab.
func OpenPane(opts OpenOptions) (*OpenResult, error) {
	if strings.EqualFold(strings.TrimSpace(opts.Direction), "right") {
		return nil, errors.New("opening pace to the right of the agent panel is disallowed; omit --split or use left, above, or below")
	}

	if _, err := exec.LookPath("rex"); err != nil {
		return &OpenResult{
			NotInRex: true,
			Message:  "rex CLI not found; run `pace` manually in a terminal pane",
		}, nil
	}

	rexBlock := strings.TrimSpace(os.Getenv("REX_BLOCK"))
	whoRaw, err := runRex("whoami", "--json")
	if err != nil {
		if rexBlock == "" {
			return &OpenResult{
				NotInRex: true,
				Message:  "not running inside a Rex session; run `pace` manually in a terminal pane",
			}, nil
		}
		return nil, err
	}

	var who whoamiResp
	if err := json.Unmarshal(whoRaw, &who); err != nil {
		return nil, fmt.Errorf("parse rex whoami: %w", err)
	}

	anchorBlock := rexBlock
	if anchorBlock == "" {
		anchorBlock = who.BlockID
	}
	if anchorBlock == "" {
		return &OpenResult{
			NotInRex: true,
			Message:  "no active Rex block detected; run `pace` manually in a terminal pane",
		}, nil
	}

	var placed []placedBlock
	if who.WindowID != "" {
		inspectArgs := []string{"window", "inspect", who.WindowID, "--json"}
		if who.SessionID != "" {
			inspectArgs = append([]string{"-s", who.SessionID}, inspectArgs...)
		}
		if raw, err := runRex(inspectArgs...); err == nil {
			var win windowInspectResp
			if err := json.Unmarshal(raw, &win); err == nil {
				placed = extractPlacedBlocks(&win)
			}
		}
	}

	// Fallback block list if window inspect did not return blocks.
	if len(placed) == 0 && who.WindowID != "" {
		listArgs := []string{"block", "ls", "--json"}
		if who.SessionID != "" {
			listArgs = append([]string{"-s", who.SessionID}, listArgs...)
		}
		if listRaw, err := runRex(listArgs...); err == nil {
			var list blockListResp
			if err := json.Unmarshal(listRaw, &list); err == nil {
				for _, blk := range list.Blocks {
					if blk.WindowID == who.WindowID {
						placed = append(placed, placedBlock{
							BlockID: blk.BlockID,
							Label:   blk.Label,
							W:       1,
							H:       1,
						})
					}
				}
			}
		}
	}

	// If any block in the current tab already runs pace (by label or foreground/child process), do not open a new one.
	for _, blk := range placed {
		if blk.Label == BlockLabel || (blk.BlockID != anchorBlock && blockRunsPace(who.SessionID, blk.BlockID)) {
			return &OpenResult{
				Opened:      false,
				AlreadyOpen: true,
				BlockID:     blk.BlockID,
				WindowID:    who.WindowID,
				Message:     "pace pane is already open in this Rex tab",
			}, nil
		}
	}

	decision, err := chooseSplitPlacement(anchorBlock, placed, opts.Direction, opts.Ratio)
	if err != nil {
		return nil, err
	}

	paceBin := opts.Binary
	if paceBin == "" {
		if exe, err := os.Executable(); err == nil && exe != "" {
			paceBin = exe
		} else {
			paceBin = "pace"
		}
	}

	splitArgs := []string{
		"split",
		"-b", decision.AnchorBlockID,
		"--split=" + decision.Direction,
		"--ratio=" + strconv.Itoa(decision.Ratio),
		"--label=" + BlockLabel,
		"--focus=" + strconv.FormatBool(opts.Focus),
		"--shell=none",
		"--json",
	}
	if cwd, err := os.Getwd(); err == nil && cwd != "" {
		splitArgs = append(splitArgs, "-c", cwd)
	}
	splitArgs = append(splitArgs, "--", paceBin)
	sessionID := strings.TrimSpace(os.Getenv("PACE_SESSION"))
	if sessionID == "" {
		sessionID = anchorBlock
	}
	if sessionID != "" {
		splitArgs = append(splitArgs, "--session="+sessionID)
	}

	out, err := runRex(splitArgs...)
	if err != nil {
		return nil, err
	}

	var res splitResp
	_ = json.Unmarshal(out, &res)

	return &OpenResult{
		Opened:   true,
		BlockID:  res.BlockID,
		WindowID: res.WindowID,
		Message:  fmt.Sprintf("opened pace HUD pane (%s, %d%%)", decision.Direction, decision.Ratio),
	}, nil
}
