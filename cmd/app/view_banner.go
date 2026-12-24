package main

import (
	"fmt"
	"net/url"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

func (m *Model) renderBanner() string {
	if m.state.Terminal.Rows <= 22 {
		return m.renderCompactBanner()
	}

	isNarrow := m.state.Terminal.Cols <= 100
	if isNarrow {
		return m.renderNarrowBanner()
	}
	return m.renderWideBanner()
}

func (m *Model) renderNarrowBanner() string {
	ctx := m.renderContextBlock(true)
	ctxLines := strings.Split(ctx, "\n")
	first := ""
	rest := ""
	if len(ctxLines) > 0 {
		first = ctxLines[0]
		if len(ctxLines) > 1 {
			rest = strings.Join(ctxLines[1:], "\n")
		}
	}
	total := max(0, m.state.Terminal.Cols-2)
	top := joinWithRightAlignment(first, m.renderHeaderBadge().thatFitsBeside(first, total), total)
	if rest != "" {
		return top + "\n" + rest
	}
	return top
}

func (m *Model) renderWideBanner() string {
	left := m.renderContextBlock(false)
	right := m.renderAsciiLogo()
	leftLines := strings.Count(left, "\n") + 1
	rightLines := strings.Count(right, "\n") + 1
	if leftLines < rightLines {
		left = strings.Repeat("\n", rightLines-leftLines) + left
	}
	if rightLines < leftLines {
		right = strings.Repeat("\n", leftLines-rightLines) + right
	}
	total := max(0, m.state.Terminal.Cols-2)
	return joinWithRightAlignment(left, right, total)
}

func (m *Model) renderSmallBadge(grayscale bool, withVersion bool) string {
	return smallBadgeStyle(grayscale).Render(smallBadgeText(withVersion))
}

func smallBadgeStyle(grayscale bool) lipgloss.Style {
	st := lipgloss.NewStyle().
		Bold(true).
		PaddingLeft(1).
		PaddingRight(1)
	if grayscale {
		return st.Background(mutedBG).Foreground(ensureContrastingForeground(mutedBG, whiteBright))
	}
	return st.Background(cyanBright).Foreground(textOnInfo)
}

func smallBadgeText(withVersion bool) string {
	if withVersion {
		return "Argonaut " + appVersion
	}
	return "Argonaut"
}

func (m *Model) renderCompactBanner() string {
	b := compactBanner{total: max(0, m.state.Terminal.Cols-2), parts: m.compactBreadcrumbParts(), badge: m.renderHeaderBadge()}

	if out, ok := b.withBadge(); ok {
		return out
	}
	if out, ok := b.withoutBadge(); ok {
		return out
	}
	return clipAnsiToWidth(" "+joinBreadcrumb(b.parts), b.total)
}

func (m *Model) compactBreadcrumbParts() []string {
	host := "—"
	if m.currentContextName != "" {
		host = m.currentContextName
	} else if m.state.Server != nil {
		host = hostFromURL(m.state.Server.BaseURL)
	}
	cls := scopeToText(m.state.Selections.ScopeClusters)
	ns, pr := m.effectiveNamespaceProjectScope()
	return []string{host, cls, ns, pr}
}

func joinBreadcrumb(items []string) string {
	sep := " " + lipgloss.NewStyle().Foreground(dimColor).Render(">") + " "
	xs := make([]string, 0, len(items))
	for _, s := range items {
		if strings.TrimSpace(s) != "" && s != "—" {
			xs = append(xs, s)
		}
	}
	if len(xs) == 0 {
		xs = []string{"—"}
	}
	return strings.Join(xs, sep)
}

type compactBanner struct {
	parts []string
	badge headerBadge
	total int
}

func (b compactBanner) withBadge() (string, bool) {
	left1 := " " + joinBreadcrumb(b.parts)
	if lipgloss.Width(left1)+lipgloss.Width(b.badge.plain) <= b.total {
		return joinWithRightAlignment(left1, b.badge.thatFitsBeside(left1, b.total), b.total), true
	}

	left1 = " " + joinBreadcrumb(b.parts[:2])
	left2 := " " + joinBreadcrumb(b.parts[2:])
	if lipgloss.Width(left1)+lipgloss.Width(b.badge.plain) <= b.total && lipgloss.Width(left2) <= b.total {
		top := joinWithRightAlignment(left1, b.badge.thatFitsBeside(left1, b.total), b.total)
		bottom := joinWithRightAlignment(left2, "", b.total)
		return top + "\n" + bottom, true
	}
	return "", false
}

func (b compactBanner) withoutBadge() (string, bool) {
	left1 := " " + joinBreadcrumb(b.parts[:2])
	left2 := " " + joinBreadcrumb(b.parts[2:])
	if lipgloss.Width(left1) <= b.total && lipgloss.Width(left2) <= b.total {
		return left1 + "\n" + left2, true
	}

	dropOrders := [][]int{{0}, {1}, {2}}
	for _, toDrop := range dropOrders {
		if out, ok := b.fitWithout(toDrop); ok {
			return out, true
		}
	}
	return "", false
}

func (b compactBanner) fitWithout(toDrop []int) (string, bool) {
	w := withoutIndexes(b.parts, toDrop)
	left1 := " " + joinBreadcrumb(w[:min(2, len(w))])
	left2 := ""
	if len(w) > 2 {
		left2 = " " + joinBreadcrumb(w[2:])
	}
	if lipgloss.Width(left1) <= b.total && (left2 == "" || lipgloss.Width(left2) <= b.total) {
		if left2 == "" {
			return left1, true
		}
		return left1 + "\n" + left2, true
	}
	return "", false
}

func withoutIndexes(parts []string, indexes []int) []string {
	w := make([]string, 0, len(parts))
	drop := make(map[int]bool)
	for _, di := range indexes {
		drop[di] = true
	}
	for i, s := range parts {
		if !drop[i] {
			w = append(w, s)
		}
	}
	return w
}

func (m *Model) renderContextBlock(isNarrow bool) string {
	if m.state.Server == nil {
		return ""
	}
	label := lipgloss.NewStyle().Bold(true).Foreground(whiteBright)
	cyan := lipgloss.NewStyle().Foreground(cyanBright)
	green := lipgloss.NewStyle().Foreground(syncedColor)

	serverHost := hostFromURL(m.state.Server.BaseURL)

	var lines []string
	if m.currentContextName != "" {
		lines = append(lines, fmt.Sprintf("%s %s", label.Render("Context:"), cyan.Render(m.currentContextName)))
		if !isNarrow {
			lines = append(lines, fmt.Sprintf("%s  %s", label.Render("Server:"), cyan.Render(serverHost)))
		}
	} else {
		lines = append(lines, fmt.Sprintf("%s %s", label.Render("Context:"), cyan.Render(serverHost)))
	}
	lines = append(lines, m.contextScopeLines(label)...)
	if !isNarrow && m.state.APIVersion != "" {
		lines = append(lines, fmt.Sprintf("%s %s", label.Render("ArgoCD:"), green.Render(m.state.APIVersion)))
	}
	block := strings.Join(lines, "\n")
	return lipgloss.NewStyle().PaddingRight(2).Render(block)
}

func (m *Model) contextScopeLines(label lipgloss.Style) []string {
	clusterScope := scopeToText(m.state.Selections.ScopeClusters)
	namespaceScope, projectScope := m.effectiveNamespaceProjectScope()
	var lines []string
	if clusterScope != "—" {
		lines = append(lines, fmt.Sprintf("%s %s", label.Render("Cluster:"), clusterScope))
	}
	if namespaceScope != "—" {
		lines = append(lines, fmt.Sprintf("%s %s", label.Render("Namespace:"), namespaceScope))
	}
	if projectScope != "—" {
		lines = append(lines, fmt.Sprintf("%s %s", label.Render("Project:"), projectScope))
	}
	return lines
}

func (m *Model) renderAsciiLogo() string {
	cyan := lipgloss.NewStyle().Foreground(cyanBright)
	white := lipgloss.NewStyle().Foreground(whiteBright)
	dim := lipgloss.NewStyle().Foreground(dimColor)
	version := appVersion
	versionPadded := fmt.Sprintf("%13s", version)
	l1 := cyan.Render("   _____") + m.renderLogoGap() + white.Render(" __   ")
	l2 := cyan.Render("  /  _  \\_______  ____   ____") + white.Render("   ____ _____   __ ___/  |_ ")
	l3 := cyan.Render(" /  /_\\  \\_  __ \\/ ___\\ /  _ \\ ") + white.Render("/    \\\\__  \\ |  |  \\   __\\")
	l4 := cyan.Render(" /    |    \\  | \\/ /_/  >  <_> )  ") + white.Render(" |  \\/ __ \\|  |  /|  |  ")
	l5 := cyan.Render("\\____|__  /__|  \\___  / \\____/") + white.Render("|___|  (____  /____/ |__|  ")
	l6 := cyan.Render("        \\/     /_____/             ") + white.Render("\\/     \\/") + dim.Render(versionPadded)
	return strings.Join([]string{l1, l2, l3, l4, l5, l6}, "\n")
}

func scopeToText(set map[string]bool) string {
	if len(set) == 0 {
		return "—"
	}
	vals := make([]string, 0, len(set))
	for k := range set {
		vals = append(vals, k)
	}
	sortStrings(vals)
	return strings.Join(vals, ",")
}

func (m *Model) effectiveNamespaceProjectScope() (string, string) {
	ns := scopeToText(m.state.Selections.ScopeNamespaces)
	pr := scopeToText(m.state.Selections.ScopeProjects)

	if m.state.Navigation.View == model.ViewTree && m.state.UI.TreeApp != nil {
		if ns == "—" && m.state.UI.TreeApp.DestNamespace != nil && strings.TrimSpace(*m.state.UI.TreeApp.DestNamespace) != "" {
			ns = *m.state.UI.TreeApp.DestNamespace
		}
		if pr == "—" && m.state.UI.TreeApp.Project != nil && strings.TrimSpace(*m.state.UI.TreeApp.Project) != "" {
			pr = *m.state.UI.TreeApp.Project
		}
	}

	return ns, pr
}

func hostFromURL(s string) string {
	if s == "" {
		return "—"
	}
	if u, err := url.Parse(s); err == nil && u.Host != "" {
		return u.Host
	}
	return s
}

func joinWithRightAlignment(left, right string, totalWidth int) string {
	leftLines := strings.Split(left, "\n")
	rightLines := strings.Split(right, "\n")
	n := len(leftLines)
	if len(rightLines) > n {
		n = len(rightLines)
	}
	if len(leftLines) < n {
		pad := make([]string, n-len(leftLines))
		leftLines = append(pad, leftLines...)
	}
	if len(rightLines) < n {
		pad := make([]string, n-len(rightLines))
		rightLines = append(pad, rightLines...)
	}
	var out []string
	for i := 0; i < n; i++ {
		l := leftLines[i]
		r := rightLines[i]
		lw := lipgloss.Width(l)
		rw := lipgloss.Width(r)
		filler := totalWidth - lw - rw
		if filler < 1 {
			filler = 1
		}
		out = append(out, l+strings.Repeat(" ", filler)+r)
	}
	return strings.Join(out, "\n")
}
