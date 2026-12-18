package main

import (
	"fmt"
	"image/color"
	"reflect"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/theme"
)

var tandemStatuses = []string{
	"Healthy", "Running", "Synced", "Succeeded", "Progressing", "Pending", "Degraded", "Error",
	"CrashLoop", "Failed", "SyncFailed", "OutOfSync", "Missing", "Unknown", "Suspended", "Terminating",
}

func tandemOwnColourPalette() theme.Palette {
	c := func(n int) color.Color { return lipgloss.Color(fmt.Sprintf("#%02x%02x%02x", 200-7*n, 11*n, 40+9*n)) }
	return theme.NewPalette(c(1), c(2), c(3), c(4), c(5), c(6), c(7), c(8), c(9), c(10), c(11), c(12), c(13), c(14), c(15), c(16), c(17))
}

func tandemForeground(c color.Color) string {
	out := lipgloss.NewStyle().Foreground(c).Render("x")
	return out[:strings.Index(out, "x")]
}

func tandemPaletteRoles(p theme.Palette) map[string]string {
	roles := map[string]string{}
	v := reflect.ValueOf(p)
	for i := 0; i < v.NumField(); i++ {
		c, ok := v.Field(i).Interface().(color.Color)
		if !ok || c == nil {
			continue
		}
		code := tandemForeground(c)
		if _, taken := roles[code]; !taken {
			roles[code] = v.Type().Field(i).Name
		}
	}
	return roles
}

func tandemCodeBefore(raw, text string) string {
	at := strings.Index(raw, text)
	if at < 0 {
		return ""
	}
	start := strings.LastIndex(raw[:at], "\x1b[")
	if start < 0 {
		return ""
	}
	end := strings.IndexByte(raw[start:at], 'm')
	if end < 0 {
		return ""
	}
	return raw[start : start+end+1]
}

func tandemRole(roles map[string]string, code string) string {
	if name, ok := roles[code]; ok {
		return name
	}
	return fmt.Sprintf("%q", code)
}

func tandemLineWith(lines []string, text string) (string, bool) {
	for _, line := range lines {
		if strings.Contains(line, text) {
			return line, true
		}
	}
	return "", false
}

func tandemTreeStatusCodes(statuses []string) map[string]string {
	m := tandemModel()
	tv := m.newTreeView()
	ns := "tandem"
	nodes := make([]api.ResourceNode, len(statuses))
	for i, s := range statuses {
		nodes[i] = api.ResourceNode{Kind: "ConfigMap", Name: fmt.Sprintf("status-%02d", i), Namespace: &ns, Version: "v1",
			UID: fmt.Sprintf("status-uid-%02d", i), Status: s}
	}
	tv.UpsertAppTree("colours", &api.ResourceTree{Nodes: nodes})
	lines := tandemLines(tv.Render())
	codes := map[string]string{}
	for i, s := range statuses {
		if line, ok := tandemLineWith(lines, fmt.Sprintf("status-%02d", i)); ok {
			codes[s] = tandemCodeBefore(line, s)
		}
	}
	return codes
}

func TestTandem_StatusColoursAgree(t *testing.T) {
	tandemKeepTheme(t)
	currentPalette = tandemOwnColourPalette()
	roles := tandemPaletteRoles(currentPalette)
	tree := tandemTreeStatusCodes(tandemStatuses)
	var b strings.Builder
	for _, s := range tandemStatuses {
		pane := tandemRole(roles, tandemForeground(severityColor(s)))
		row := tandemRole(roles, tree[s])
		mark := "agree"
		if pane != row {
			mark = "DIFFER"
		}
		fmt.Fprintf(&b, "%s: pane %s, tree %s: %s\n", s, pane, row, mark)
	}
	if len(tree) < len(tandemStatuses) || len(tandemStatuses) < 15 {
		t.Fatalf("the tree showed %d of %d statuses, want all and at least 15", len(tree), len(tandemStatuses))
	}
	compareWithGolden(t, "tandem_status_colours_agree", b.String())
}

func TestTandem_NoActionsBorderMatchesNoDiffBorder(t *testing.T) {
	tandemKeepTheme(t)
	m := tandemModel()
	m.state.Modals.ResourceAction = &model.ResourceActionState{}
	noActions := m.renderResourceActionInfoModal()
	noDiff := m.renderNoDiffModal()
	compared := 0
	for _, corner := range []string{"╭", "╮", "╰", "╯"} {
		a, d := tandemCodeBefore(noActions, corner), tandemCodeBefore(noDiff, corner)
		if a == "" || a != d {
			t.Errorf("border corner %s: no-actions modal %q, no-differences modal %q", corner, a, d)
		}
		compared++
	}
	if compared < 4 {
		t.Fatalf("compared %d border corners, want 4", compared)
	}
}
