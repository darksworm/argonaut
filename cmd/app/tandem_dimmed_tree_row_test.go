package main

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/tui/treeview"
)

const (
	tandemB2Selected   = "selected-"
	tandemB2Unselected = "unselected-"
	tandemB2Kind       = "ConfigMap"
)

func tandemB2StatusTree() *api.ResourceTree {
	tree := &api.ResourceTree{}
	for i, status := range tandemStatuses {
		number := fmt.Sprintf("%02d", i)
		tree.Nodes = append(tree.Nodes,
			tandemB2StatusNode(tandemB2Selected+number, status),
			tandemB2StatusNode(tandemB2Unselected+number, status))
	}
	return tree
}

func tandemB2StatusNode(name, status string) api.ResourceNode {
	node := api.ResourceNode{Kind: tandemB2Kind, Name: name, Version: "v1", UID: name, Status: status}
	if !strings.HasSuffix(name, "00") {
		node.ParentRefs = []api.ResourceRef{{UID: tandemB2Unselected + "00"}}
	}
	return node
}

func tandemB2SelectRows(tv *treeview.TreeView) {
	for i := 0; i < tv.VisibleCount(); i++ {
		tv.SetSelectedIndex(i)
		if row, ok := tv.SelectedResourceDetail(); ok && strings.HasPrefix(row.Name, tandemB2Selected) {
			tv.ToggleSelection()
		}
	}
}

func tandemB2PutCursorOnUnselectedRow(t *testing.T, tv *treeview.TreeView) {
	t.Helper()
	for i := 0; i < tv.VisibleCount(); i++ {
		tv.SetSelectedIndex(i)
		if row, ok := tv.SelectedResourceDetail(); ok && strings.HasPrefix(row.Name, tandemB2Unselected) {
			return
		}
	}
	t.Fatal("the tree shows no unselected resource row")
}

func tandemB2StatusHues() map[string]string {
	hues := map[string]string{}
	for _, status := range tandemStatuses {
		code := tandemForeground(currentPalette.StatusColor(status))
		hues[strings.TrimSuffix(strings.TrimPrefix(code, "\x1b["), "m")] = status
	}
	return hues
}

func tandemB2HuesIn(line string, hues map[string]string) []string {
	var found []string
	for code, status := range hues {
		if strings.Contains(line, code) {
			found = append(found, status)
		}
	}
	return found
}

func tandemB2CheckDimmedRow(t *testing.T, row string, hues map[string]string) (selected bool) {
	t.Helper()
	prefix, _, _ := strings.Cut(stripANSI(row), tandemB2Kind)
	dimmedPrefix := lipgloss.NewStyle().Foreground(dimColor).Render(prefix)
	resource, isDimmed := strings.CutPrefix(row, dimmedPrefix)
	if prefix == "" || !isDimmed {
		t.Errorf("the row prefix %q is not dimmed: %q", prefix, row)
	}
	if left := tandemB2HuesIn(row, hues); len(left) > 0 {
		t.Errorf("the dimmed row keeps the colour of status %v: %q", left, row)
	}
	selected = strings.Contains(row, "["+tandemB2Selected)
	if hasBackground := segmentHasBgColor(resource); hasBackground && !selected {
		t.Errorf("an unselected row keeps a background: %q", row)
	}
	return selected && segmentHasBgColor(resource)
}

func TestTandem_DimmedTreeRow(t *testing.T) {
	tandemKeepTheme(t)
	applyTheme(tandemOwnColourPalette())
	hues := tandemB2StatusHues()
	tv := tandemModel().newTreeView()
	tv.UpsertAppTree("dimmed", tandemB2StatusTree())
	tandemB2SelectRows(tv)
	tandemB2PutCursorOnUnselectedRow(t, tv)
	tv.SetDesaturateMode(true)

	rows, coloured, highlighted := 0, 0, 0
	for _, row := range tandemLines(tv.Render()) {
		if !strings.Contains(row, tandemB2Kind) {
			continue
		}
		rows++
		if len(tandemB2HuesIn(row, hues)) > 0 {
			coloured++
		}
		if tandemB2CheckDimmedRow(t, desaturateANSI(row), hues) {
			highlighted++
		}
	}
	if rows < 32 || coloured < 16 || highlighted < 15 || len(hues) < 4 {
		t.Fatalf("saw %d rows, %d with a status colour before dimming, %d highlighted after it, %d status colours; want at least 32, 16, 15 and 4",
			rows, coloured, highlighted, len(hues))
	}
}
