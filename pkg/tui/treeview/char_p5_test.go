package treeview

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/darksworm/argonaut/pkg/api"
	model "github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/theme"
)

var p5Now = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

func p5Golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "snapshots", "char_p5_"+name+".golden")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden %s: %v (create it with UPDATE_GOLDEN=1)", path, err)
	}
	if string(want) != got {
		t.Errorf("golden %s differs\n--- want\n%s\n--- got\n%s", path, want, got)
	}
}

func p5Str(s string) *string { return &s }

type p5Res struct {
	uid, kind, name, ns, health, status string
	parents                             []string
}

func p5Tree(res ...p5Res) *api.ResourceTree {
	tree := &api.ResourceTree{}
	for _, r := range res {
		n := api.ResourceNode{UID: r.uid, Kind: r.kind, Name: r.name, Status: r.status}
		if r.ns != "" {
			n.Namespace = p5Str(r.ns)
		}
		if r.health != "" {
			n.Health = &api.ResourceHealth{Status: p5Str(r.health)}
		}
		for _, p := range r.parents {
			n.ParentRefs = append(n.ParentRefs, api.ResourceRef{UID: p})
		}
		tree.Nodes = append(tree.Nodes, n)
	}
	return tree
}

func p5NewView(width, height int) *TreeView {
	v := NewTreeView(width, height)
	v.ApplyTheme(theme.Default())
	v.SetClock(func() time.Time { return p5Now })
	return v
}

func p5DemoTree() *api.ResourceTree {
	return p5Tree(
		p5Res{uid: "dep", kind: "Deployment", name: "web", ns: "prod", health: "Healthy", status: "Synced"},
		p5Res{uid: "rs", kind: "ReplicaSet", name: "web-6d4", ns: "prod", health: "Healthy", parents: []string{"dep"}},
		p5Res{uid: "pod1", kind: "Pod", name: "web-6d4-a", ns: "prod", health: "Healthy", parents: []string{"rs"}},
		p5Res{uid: "pod2", kind: "Pod", name: "web-6d4-b", ns: "prod", health: "Progressing", parents: []string{"rs"}},
		p5Res{uid: "svc", kind: "Service", name: "web", ns: "prod", health: "Healthy", status: "OutOfSync"},
		p5Res{uid: "cm", kind: "ConfigMap", name: "settings", ns: "prod", status: "Synced"},
	)
}

func p5OneApp(width, height int) *TreeView {
	v := p5NewView(width, height)
	v.SetAppMeta("demo", "Healthy", "Synced")
	v.UpsertAppTree("demo", p5DemoTree())
	return v
}

func p5TwoApps(width, height int) *TreeView {
	v := p5OneApp(width, height)
	v.SetAppMeta("alpha", "Degraded", "OutOfSync")
	v.UpsertAppTree("alpha", p5Tree(
		p5Res{uid: "job", kind: "Job", name: "migrate", ns: "db", health: "Degraded", status: "OutOfSync"},
		p5Res{uid: "jpod", kind: "Pod", name: "migrate-x", ns: "db", health: "Degraded", parents: []string{"job"}},
		p5Res{uid: "child", kind: "Application", name: "alpha-child", ns: "argocd", health: "Healthy", status: "Synced"},
	))
	v.SetAppNamespace("demo", "argocd")
	v.SetAppNamespace("alpha", "team-a")
	return v
}

func p5Index(t *testing.T, v *TreeView, key string) int {
	t.Helper()
	for i, n := range v.order {
		if n.uid == key {
			return i
		}
	}
	t.Fatalf("node %s not visible", key)
	return -1
}

func p5Select(t *testing.T, v *TreeView, keys ...string) {
	t.Helper()
	for _, key := range keys {
		v.SetSelectedIndex(p5Index(t, v, key))
		if !v.ToggleSelection() {
			t.Fatalf("cannot select %s", key)
		}
	}
}

func p5Collapse(t *testing.T, v *TreeView, key string) {
	t.Helper()
	v.expanded[key] = false
	v.rebuildOrder()
}

func p5Visible(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = l + "|"
	}
	return strings.Join(lines, "\n")
}

func p5Frame(t *testing.T, build func(t *testing.T, width, height int) *TreeView) string {
	t.Helper()
	raw := build(t, 100, 30).Render()
	wide := stripANSI(raw)
	narrow := stripANSI(build(t, 40, 24).Render())
	var b strings.Builder
	fmt.Fprintf(&b, "== raw 100x30 ==\n%s\n", raw)
	fmt.Fprintf(&b, "== stripped 100x30 ==\n%s\n", p5Visible(wide))
	if narrow == wide {
		b.WriteString("== stripped 40x24: same layout as 100x30 ==\n")
	} else {
		fmt.Fprintf(&b, "== stripped 40x24 ==\n%s\n", p5Visible(narrow))
	}
	return b.String()
}

type p5Case struct {
	name  string
	build func(t *testing.T, width, height int) *TreeView
}

func p5RenderCases() []p5Case {
	return []p5Case{
		{"empty", p5BuildEmpty},
		{"one_app_cursor_first", p5BuildOneAppCursorFirst},
		{"one_app_cursor_last", p5BuildOneAppCursorLast},
		{"one_app_cursor_nested", p5BuildOneAppCursorNested},
		{"two_apps", p5BuildTwoApps},
		{"collapsed", p5BuildCollapsed},
		{"collapsed_cursor_elsewhere", p5BuildCollapsedCursorElsewhere},
		{"filter_matches", p5BuildFilterMatches},
		{"filter_matches_selected", p5BuildFilterMatchesSelected},
		{"filter_no_matches", p5BuildFilterNoMatches},
		{"selection", p5BuildSelection},
		{"multi_select", p5BuildMultiSelect},
		{"desaturate", p5BuildDesaturate},
		{"flash", p5BuildFlash},
		{"tall_scrolled", p5BuildTallScrolled},
		{"statuses", p5BuildStatuses},
		{"statuses_highlighted", p5BuildStatusesHighlighted},
		{"sync_summaries", p5BuildSyncSummaries},
	}
}

func p5BuildEmpty(t *testing.T, w, h int) *TreeView {
	return p5NewView(w, h)
}

func p5BuildOneAppCursorFirst(t *testing.T, w, h int) *TreeView {
	return p5OneApp(w, h)
}

func p5BuildOneAppCursorLast(t *testing.T, w, h int) *TreeView {
	v := p5OneApp(w, h)
	v.SetSelectedIndex(v.VisibleCount() - 1)
	return v
}

func p5BuildOneAppCursorNested(t *testing.T, w, h int) *TreeView {
	v := p5OneApp(w, h)
	v.SetSelectedIndex(p5Index(t, v, "demo::pod2"))
	return v
}

func p5BuildTwoApps(t *testing.T, w, h int) *TreeView {
	v := p5TwoApps(w, h)
	v.SetSelectedIndex(p5Index(t, v, "demo::__app_root__"))
	return v
}

func p5BuildCollapsed(t *testing.T, w, h int) *TreeView {
	v := p5TwoApps(w, h)
	p5Collapse(t, v, "demo::rs")
	p5Collapse(t, v, "alpha::__app_root__")
	v.SetSelectedIndex(p5Index(t, v, "demo::rs"))
	return v
}

func p5BuildCollapsedCursorElsewhere(t *testing.T, w, h int) *TreeView {
	v := p5OneApp(w, h)
	p5Collapse(t, v, "demo::dep")
	v.SetSelectedIndex(p5Index(t, v, "demo::svc"))
	return v
}

func p5BuildFilterMatches(t *testing.T, w, h int) *TreeView {
	v := p5TwoApps(w, h)
	v.SetSelectedIndex(p5Index(t, v, "demo::pod1"))
	v.SetFilter("web")
	return v
}

func p5BuildFilterMatchesSelected(t *testing.T, w, h int) *TreeView {
	v := p5TwoApps(w, h)
	p5Select(t, v, "demo::rs", "demo::svc")
	v.SetSelectedIndex(p5Index(t, v, "demo::svc"))
	v.SetFilter("web")
	return v
}

func p5BuildFilterNoMatches(t *testing.T, w, h int) *TreeView {
	v := p5TwoApps(w, h)
	v.SetSelectedIndex(p5Index(t, v, "demo::pod1"))
	v.SetFilter("zzz-nothing")
	return v
}

func p5BuildSelection(t *testing.T, w, h int) *TreeView {
	v := p5OneApp(w, h)
	p5Select(t, v, "demo::svc")
	v.SetSelectedIndex(p5Index(t, v, "demo::dep"))
	return v
}

func p5BuildMultiSelect(t *testing.T, w, h int) *TreeView {
	v := p5TwoApps(w, h)
	p5Select(t, v, "demo::pod1", "demo::cm")
	p5Select(t, v, "alpha::jpod")
	v.SetSelectedIndex(p5Index(t, v, "demo::cm"))
	return v
}

func p5BuildDesaturate(t *testing.T, w, h int) *TreeView {
	v := p5TwoApps(w, h)
	p5Select(t, v, "demo::pod1", "demo::cm")
	v.SetSelectedIndex(p5Index(t, v, "demo::svc"))
	v.SetFilter("web")
	v.SetDesaturateMode(true)
	return v
}

func p5BuildFlash(t *testing.T, w, h int) *TreeView {
	v := p5TwoApps(w, h)
	p5Select(t, v, "demo::pod1")
	v.SetAppSyncSummary("demo", &model.SyncOpSummary{Phase: "Failed", StartedAt: p5Now.Add(-5 * time.Minute), FinishedAt: p5Now.Add(-2 * time.Minute)})
	v.SetFlashAll(true)
	return v
}

func p5BuildTallScrolled(t *testing.T, w, h int) *TreeView {
	v := p5NewView(w, h)
	v.SetAppMeta("big", "Progressing", "OutOfSync")
	res := []p5Res{{uid: "sts", kind: "StatefulSet", name: "db", ns: "data", health: "Progressing", status: "OutOfSync"}}
	for i := 0; i < 40; i++ {
		res = append(res, p5Res{uid: fmt.Sprintf("p%02d", i), kind: "Pod", name: fmt.Sprintf("db-%02d", i), ns: "data", health: "Healthy", parents: []string{"sts"}})
	}
	v.UpsertAppTree("big", p5Tree(res...))
	v.SetSelectedIndex(v.VisibleCount() - 1)
	return v
}

func p5BuildStatuses(t *testing.T, w, h int) *TreeView {
	v := p5NewView(w, h)
	v.SetAppMeta("st", "Unknown", "Unknown")
	var res []p5Res
	for i, health := range []string{"Healthy", "Progressing", "Degraded", "Suspended", "Missing", "Unknown", "Running", "Pending", "Error", "CrashLoop", ""} {
		for j, status := range []string{"Synced", "OutOfSync", "Unknown", ""} {
			res = append(res, p5Res{uid: fmt.Sprintf("n%02d%d", i, j), kind: "ConfigMap", name: fmt.Sprintf("c%02d%d", i, j), health: health, status: status})
		}
	}
	res = append(res, p5Res{uid: "same", kind: "Secret", name: "same-case", ns: "x", health: "Synced", status: "synced"})
	v.UpsertAppTree("st", p5Tree(res...))
	return v
}

func p5BuildStatusesHighlighted(t *testing.T, w, h int) *TreeView {
	v := p5NewView(w, h)
	v.SetAppMeta("hl", "", "")
	v.UpsertAppTree("hl", p5Tree(
		p5Res{uid: "a", kind: "Pod", name: "both", health: "Degraded", status: "OutOfSync"},
		p5Res{uid: "b", kind: "Pod", name: "health-only", health: "Suspended"},
		p5Res{uid: "c", kind: "Pod", name: "sync-only", status: "OutOfSync"},
		p5Res{uid: "d", kind: "Pod", name: "none"},
		p5Res{uid: "e", kind: "Pod", name: "same", health: "Synced", status: "Synced"},
	))
	p5Select(t, v, "hl::a", "hl::b", "hl::c", "hl::d", "hl::e")
	v.SetSelectedIndex(0)
	return v
}

func p5BuildSyncSummaries(t *testing.T, w, h int) *TreeView {
	v := p5NewView(w, h)
	phases := []model.SyncOpSummary{
		{Phase: "Succeeded", StartedAt: p5Now.Add(-3 * time.Hour), FinishedAt: p5Now.Add(-2 * time.Hour)},
		{Phase: "Failed", StartedAt: p5Now.Add(-10 * time.Minute), FinishedAt: p5Now.Add(-90 * time.Second)},
		{Phase: "Error", StartedAt: p5Now.Add(-26 * time.Hour)},
		{Phase: "Running", StartedAt: p5Now.Add(-30 * time.Second)},
		{Phase: "Terminating", StartedAt: p5Now.Add(-4 * time.Minute)},
		{Phase: "Cancelled", StartedAt: p5Now.Add(-9 * time.Minute), FinishedAt: p5Now.Add(-8 * time.Minute)},
	}
	for i, s := range phases {
		app := fmt.Sprintf("app%d-%s", i, strings.ToLower(s.Phase))
		v.SetAppMeta(app, "Healthy", "Synced")
		v.UpsertAppTree(app, p5Tree(p5Res{uid: "d", kind: "Deployment", name: app, ns: "ns", health: "Healthy", status: "Synced"}))
		summary := s
		v.SetAppSyncSummary(app, &summary)
	}
	v.SetAppMeta("zz-none", "Healthy", "Synced")
	v.UpsertAppTree("zz-none", p5Tree(p5Res{uid: "d", kind: "Deployment", name: "zz-none", ns: "ns"}))
	v.SetSelectedIndex(p5Index(t, v, "app1-failed::__app_root__"))
	v.SetFilter("app3")
	return v
}

func TestChar_P5_Render(t *testing.T) {
	for _, tc := range p5RenderCases() {
		t.Run(tc.name, func(t *testing.T) {
			p5Golden(t, "render_"+tc.name, p5Frame(t, tc.build))
		})
	}
}

func p5SummaryPhases() []model.SyncOpSummary {
	return []model.SyncOpSummary{
		{Phase: "Succeeded", StartedAt: p5Now.Add(-3 * time.Hour), FinishedAt: p5Now.Add(-2 * time.Hour)},
		{Phase: "Succeeded", StartedAt: p5Now.Add(-45 * time.Second)},
		{Phase: "Failed", FinishedAt: p5Now.Add(-90 * time.Second)},
		{Phase: "Error", StartedAt: p5Now.Add(-26 * time.Hour)},
		{Phase: "Running", StartedAt: p5Now.Add(-30 * time.Second), FinishedAt: p5Now.Add(-10 * time.Second)},
		{Phase: "Terminating", StartedAt: p5Now.Add(-4 * time.Minute)},
		{Phase: "Cancelled", FinishedAt: p5Now.Add(-8 * time.Minute)},
		{Phase: "", FinishedAt: p5Now.Add(time.Minute)},
	}
}

func TestChar_P5_CompactSyncSummary(t *testing.T) {
	v := p5OneApp(100, 30)
	root := v.rootByApp["demo"]
	child := v.nodesByUID["demo::dep"]
	var b strings.Builder
	fmt.Fprintf(&b, "no summary: %q\n", v.compactSyncSummary(root, nil))
	bg := v.palette.Info
	for _, s := range p5SummaryPhases() {
		summary := s
		v.SetAppSyncSummary("demo", &summary)
		plain := v.compactSyncSummary(root, nil)
		onBG := v.compactSyncSummary(root, bg)
		fmt.Fprintf(&b, "phase %q started %s finished %s\n", s.Phase, s.StartedAt.Format(time.RFC3339), s.FinishedAt.Format(time.RFC3339))
		fmt.Fprintf(&b, "  plain: %q\n  plain stripped: %q\n", plain, stripANSI(plain))
		fmt.Fprintf(&b, "  on bg: %q\n  on bg stripped: %q\n", onBG, stripANSI(onBG))
		fmt.Fprintf(&b, "  child node: %q\n", v.compactSyncSummary(child, nil))
	}
	v.SetAppSyncSummary("web", &model.SyncOpSummary{Phase: "Failed", FinishedAt: p5Now})
	fmt.Fprintf(&b, "child named like a summary key: %q\n", v.compactSyncSummary(child, bg))
	p5Golden(t, "compact_sync_summary", b.String())
}
