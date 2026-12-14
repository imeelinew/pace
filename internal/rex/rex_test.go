package rex

import "testing"

func TestChooseSplitPlacementPriorities(t *testing.T) {
	// 1. Single full-width agent pane -> open on left (never right).
	single := []placedBlock{
		{BlockID: "agent", X: 0, Y: 0, W: 1, H: 1},
	}
	dec, err := chooseSplitPlacement("agent", single, "", 0)
	if err != nil {
		t.Fatalf("single pane error: %v", err)
	}
	if dec.AnchorBlockID != "agent" || dec.Direction != "left" || dec.Ratio != 30 {
		t.Fatalf("expected agent/left/30, got %+v", dec)
	}

	// 2. Agent on right, two stacked panels on left -> choose top-left panel and split above (left > right, top > bottom).
	leftStacked := []placedBlock{
		{BlockID: "bottom-left", X: 0, Y: 0.66, W: 0.5, H: 0.34},
		{BlockID: "top-left", X: 0, Y: 0, W: 0.5, H: 0.66},
		{BlockID: "agent", X: 0.5, Y: 0, W: 0.5, H: 1},
	}
	dec, err = chooseSplitPlacement("agent", leftStacked, "", 0)
	if err != nil {
		t.Fatalf("leftStacked error: %v", err)
	}
	if dec.AnchorBlockID != "top-left" || dec.Direction != "above" || dec.Ratio != 40 {
		t.Fatalf("expected top-left/above/40, got %+v", dec)
	}

	// 3. Multiple columns left of agent -> leftmost column wins over middle column, top > bottom.
	multiCol := []placedBlock{
		{BlockID: "mid", X: 0.33, Y: 0, W: 0.33, H: 1},
		{BlockID: "far-left-bottom", X: 0, Y: 0.5, W: 0.33, H: 0.5},
		{BlockID: "far-left-top", X: 0, Y: 0, W: 0.33, H: 0.5},
		{BlockID: "agent", X: 0.66, Y: 0, W: 0.34, H: 1},
	}
	dec, err = chooseSplitPlacement("agent", multiCol, "", 0)
	if err != nil {
		t.Fatalf("multiCol error: %v", err)
	}
	if dec.AnchorBlockID != "far-left-top" || dec.Direction != "above" {
		t.Fatalf("expected far-left-top/above, got %+v", dec)
	}

	// 4. Agent on left half, another panel on right half -> stay on left side (above agent), never open right of agent.
	agentLeft := []placedBlock{
		{BlockID: "agent", X: 0, Y: 0, W: 0.5, H: 1},
		{BlockID: "right-pane", X: 0.5, Y: 0, W: 0.5, H: 1},
	}
	dec, err = chooseSplitPlacement("agent", agentLeft, "", 0)
	if err != nil {
		t.Fatalf("agentLeft error: %v", err)
	}
	if dec.AnchorBlockID != "agent" || dec.Direction != "above" {
		t.Fatalf("expected agent/above, got %+v", dec)
	}

	// 5. Explicit --split=right is disallowed.
	if _, err := chooseSplitPlacement("agent", single, "right", 0); err == nil {
		t.Fatalf("expected error when requesting --split=right")
	}

	// 6. Explicit --split=below is respected.
	dec, err = chooseSplitPlacement("agent", single, "below", 25)
	if err != nil {
		t.Fatalf("explicit below error: %v", err)
	}
	if dec.AnchorBlockID != "agent" || dec.Direction != "below" || dec.Ratio != 25 {
		t.Fatalf("expected agent/below/25, got %+v", dec)
	}
}

func TestIsPaceProcess(t *testing.T) {
	if !isPaceProcess(&blockProcessResp{Foreground: &procDetail{Name: "pace"}}) {
		t.Fatalf("expected foreground name pace to match")
	}
	if !isPaceProcess(&blockProcessResp{Foreground: &procDetail{Name: "other", Path: "/Users/eli/.local/bin/pace"}}) {
		t.Fatalf("expected foreground path pace to match")
	}
	if !isPaceProcess(&blockProcessResp{Child: &procDetail{Name: "pace"}}) {
		t.Fatalf("expected child name pace to match")
	}
	if isPaceProcess(&blockProcessResp{Foreground: &procDetail{Name: "zsh", Path: "/bin/zsh"}}) {
		t.Fatalf("did not expect zsh to match pace")
	}
}
