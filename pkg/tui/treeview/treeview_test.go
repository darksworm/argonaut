package treeview

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/darksworm/argonaut/pkg/api"
	model "github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/theme"
)

func TestRenderStatusPart(t *testing.T) {
	tests := []struct {
		name       string
		health     string
		sync       string
		wantHealth bool
		wantSync   bool
		wantBoth   bool
		wantEmpty  bool
	}{
		{
			name:       "health only",
			health:     "Healthy",
			sync:       "",
			wantHealth: true,
		},
		{
			name:     "sync only",
			health:   "",
			sync:     "OutOfSync",
			wantSync: true,
		},
		{
			name:       "both different",
			health:     "Healthy",
			sync:       "OutOfSync",
			wantHealth: true,
			wantSync:   true,
			wantBoth:   true,
		},
		{
			name:       "both same (Healthy/Healthy)",
			health:     "Healthy",
			sync:       "Healthy",
			wantHealth: true,
			wantSync:   false,
		},
		{
			name:       "both same case-insensitive",
			health:     "Synced",
			sync:       "synced",
			wantHealth: true,
			wantSync:   false,
		},
		{
			name:      "neither present",
			health:    "",
			sync:      "",
			wantEmpty: true,
		},
		{
			name:       "degraded health with OutOfSync",
			health:     "Degraded",
			sync:       "OutOfSync",
			wantHealth: true,
			wantSync:   true,
			wantBoth:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := NewTreeView(100, 20)
			v.ApplyTheme(theme.Default())

			node := &treeNode{
				health: tt.health,
				status: tt.sync,
			}

			result := v.renderStatusPart(node)

			plain := stripANSI(result)

			if tt.wantEmpty {
				if result != "" {
					t.Errorf("expected empty string, got %q", plain)
				}
				return
			}

			if tt.wantHealth && !strings.Contains(plain, tt.health) {
				t.Errorf("expected health %q in output %q", tt.health, plain)
			}

			if tt.wantSync && !strings.Contains(plain, tt.sync) {
				t.Errorf("expected sync %q in output %q", tt.sync, plain)
			}

			if tt.wantBoth {
				if !strings.Contains(plain, ",") {
					t.Errorf("expected comma separator for both statuses, got %q", plain)
				}
			}

			if !strings.HasPrefix(plain, "(") || !strings.HasSuffix(plain, ")") {
				t.Errorf("expected parentheses wrapping, got %q", plain)
			}
		})
	}
}

func TestDiscriminatorArrow(t *testing.T) {
	tests := []struct {
		name        string
		hasChildren bool
		expanded    bool
		wantArrow   bool
	}{
		{
			name:        "expanded with children - no arrow",
			hasChildren: true,
			expanded:    true,
			wantArrow:   false,
		},
		{
			name:        "collapsed with children - show arrow",
			hasChildren: true,
			expanded:    false,
			wantArrow:   true,
		},
		{
			name:        "leaf node (no children) - no arrow",
			hasChildren: false,
			expanded:    false,
			wantArrow:   false,
		},
		{
			name:        "expanded leaf (edge case) - no arrow",
			hasChildren: false,
			expanded:    true,
			wantArrow:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := NewTreeView(100, 20)
			v.ApplyTheme(theme.Default())

			root := &treeNode{
				uid:  "root",
				kind: "Application",
				name: "test-app",
			}

			if tt.hasChildren {
				child := &treeNode{
					uid:    "child",
					kind:   "Deployment",
					name:   "web",
					parent: root,
				}
				root.children = []*treeNode{child}
			}

			v.nodesByUID = map[string]*treeNode{"root": root}
			v.roots = []*treeNode{root}
			v.expanded = map[string]bool{"root": tt.expanded}
			v.rebuildOrder()

			output := v.Render()
			plain := stripANSI(output)

			hasArrow := strings.Contains(plain, "▸")

			if tt.wantArrow && !hasArrow {
				t.Errorf("expected arrow in output:\n%s", plain)
			}
			if !tt.wantArrow && hasArrow {
				t.Errorf("expected no arrow in output:\n%s", plain)
			}
		})
	}
}

func TestCollapsedNodeShowsCount(t *testing.T) {
	v := NewTreeView(100, 20)
	v.ApplyTheme(theme.Default())

	root1 := &treeNode{uid: "root1", kind: "Application", name: "app-a", health: "Healthy"}
	root2 := &treeNode{uid: "root2", kind: "Application", name: "app-b"}
	child1 := &treeNode{uid: "c1", kind: "Deployment", name: "web", parent: root2}
	child2 := &treeNode{uid: "c2", kind: "Service", name: "svc", parent: root2}
	root2.children = []*treeNode{child1, child2}

	v.nodesByUID = map[string]*treeNode{
		"root1": root1, "root2": root2, "c1": child1, "c2": child2,
	}
	v.roots = []*treeNode{root1, root2}
	v.expanded = map[string]bool{"root1": true, "root2": false}
	v.rebuildOrder()

	output := v.Render()
	plain := stripANSI(output)

	if !strings.Contains(plain, "(+2)") {
		t.Errorf("expected the collapsed root, which is not under the cursor, to show (+2):\n%s", plain)
	}
}

func TestTreeViewRenderingOrder(t *testing.T) {
	v := NewTreeView(100, 20)
	v.ApplyTheme(theme.Default())

	root := &treeNode{uid: "root", kind: "Application", name: "app", health: "Healthy"}
	deploy := &treeNode{uid: "d1", kind: "Deployment", name: "web", namespace: "ns", parent: root, health: "Healthy"}
	svc := &treeNode{uid: "s1", kind: "Service", name: "svc", namespace: "ns", parent: root, health: "Healthy"}
	root.children = []*treeNode{deploy, svc}

	v.nodesByUID = map[string]*treeNode{"root": root, "d1": deploy, "s1": svc}
	v.roots = []*treeNode{root}
	v.expanded = map[string]bool{"root": true}
	v.rebuildOrder()

	output := v.Render()
	plain := stripANSI(output)
	lines := strings.Split(plain, "\n")

	if len(lines) < 3 {
		t.Fatalf("expected at least 3 lines, got %d:\n%s", len(lines), plain)
	}

	if !strings.Contains(lines[0], "Application") {
		t.Errorf("first line should contain Application:\n%s", lines[0])
	}

	if !strings.Contains(plain, "├──") && !strings.Contains(plain, "└──") {
		t.Errorf("expected tree connectors in output:\n%s", plain)
	}
}

func TestSetResourceStatuses(t *testing.T) {
	v := NewTreeView(100, 20)
	v.ApplyTheme(theme.Default())

	appName := "test-app"
	degraded := "Degraded"
	healthy := "Healthy"

	deploy := &treeNode{
		uid:       appName + "::deploy1",
		group:     "apps",
		kind:      "Deployment",
		name:      "web",
		namespace: "default",
		status:    "",
		health:    "Healthy",
	}
	svc := &treeNode{
		uid:       appName + "::svc1",
		group:     "",
		kind:      "Service",
		name:      "web-svc",
		namespace: "default",
		status:    "",
		health:    "Healthy",
	}
	pod := &treeNode{
		uid:       appName + "::pod1",
		group:     "",
		kind:      "Pod",
		name:      "web-abc123",
		namespace: "default",
		status:    "",
		health:    "Running",
	}

	v.nodesByUID = map[string]*treeNode{
		deploy.uid: deploy,
		svc.uid:    svc,
		pod.uid:    pod,
	}
	v.nodesByApp = map[string][]string{
		appName: {deploy.uid, svc.uid, pod.uid},
	}

	resources := []api.ResourceStatus{
		{Group: "apps", Kind: "Deployment", Name: "web", Namespace: "default", Status: "OutOfSync", Health: &api.ResourceHealth{Status: &degraded}},
		{Group: "", Kind: "Service", Name: "web-svc", Namespace: "default", Status: "Synced", Health: &api.ResourceHealth{Status: &healthy}},
	}

	v.SetResourceStatuses(appName, resources)

	if deploy.status != "OutOfSync" {
		t.Errorf("expected Deployment status 'OutOfSync', got %q", deploy.status)
	}
	if deploy.health != "Degraded" {
		t.Errorf("expected Deployment health 'Degraded', got %q", deploy.health)
	}

	if svc.status != "Synced" {
		t.Errorf("expected Service status 'Synced', got %q", svc.status)
	}
	if svc.health != "Healthy" {
		t.Errorf("expected Service health 'Healthy', got %q", svc.health)
	}

	if pod.status != "" {
		t.Errorf("expected the status of the Pod, which is not a managed resource, to remain empty, got %q", pod.status)
	}
	if pod.health != "Running" {
		t.Errorf("expected Pod health to remain 'Running', got %q", pod.health)
	}
}

func TestSetResourceStatuses_DifferentApp(t *testing.T) {
	v := NewTreeView(100, 20)

	node1 := &treeNode{
		uid:       "app1::deploy1",
		group:     "apps",
		kind:      "Deployment",
		name:      "web",
		namespace: "default",
		status:    "",
	}
	node2 := &treeNode{
		uid:       "app2::deploy1",
		group:     "apps",
		kind:      "Deployment",
		name:      "web",
		namespace: "default",
		status:    "",
	}

	v.nodesByUID = map[string]*treeNode{
		node1.uid: node1,
		node2.uid: node2,
	}
	v.nodesByApp = map[string][]string{
		"app1": {node1.uid},
		"app2": {node2.uid},
	}

	resources := []api.ResourceStatus{
		{Group: "apps", Kind: "Deployment", Name: "web", Namespace: "default", Status: "OutOfSync"},
	}
	v.SetResourceStatuses("app1", resources)

	if node1.status != "OutOfSync" {
		t.Errorf("expected app1 node status 'OutOfSync', got %q", node1.status)
	}

	if node2.status != "" {
		t.Errorf("expected app2 node status to remain empty, got %q", node2.status)
	}
}

func TestUpsertAppTree_DuplicateApplicationNodeFiltered(t *testing.T) {
	v := NewTreeView(100, 20)
	v.ApplyTheme(theme.Default())
	v.SetAppMeta("my-app", "Healthy", "Synced")

	tree := &api.ResourceTree{
		Nodes: []api.ResourceNode{
			{UID: "app-uid", Group: "argoproj.io", Version: "v1alpha1", Kind: "Application", Name: "my-app"},
			{UID: "deploy-uid", Group: "apps", Version: "v1", Kind: "Deployment", Name: "web", ParentRefs: []api.ResourceRef{{UID: "app-uid"}}},
		},
	}

	v.UpsertAppTree("my-app", tree)
	output := v.Render()
	plain := stripANSI(output)

	count := strings.Count(plain, "Application")
	if count != 1 {
		t.Errorf("expected exactly 1 Application line, the synthetic root without the Application CR of the tree, got %d:\n%s", count, plain)
	}

	if !strings.Contains(plain, "Deployment") {
		t.Errorf("expected Deployment in output:\n%s", plain)
	}
}

func TestUpsertAppTree_DifferentApplicationNodePreserved(t *testing.T) {
	v := NewTreeView(100, 20)
	v.ApplyTheme(theme.Default())
	v.SetAppMeta("parent-app", "Healthy", "Synced")

	tree := &api.ResourceTree{
		Nodes: []api.ResourceNode{
			{UID: "child-app-uid", Group: "argoproj.io", Version: "v1alpha1", Kind: "Application", Name: "child-app"},
			{UID: "deploy-uid", Group: "apps", Version: "v1", Kind: "Deployment", Name: "web"},
		},
	}

	v.UpsertAppTree("parent-app", tree)
	output := v.Render()
	plain := stripANSI(output)

	count := strings.Count(plain, "Application")
	if count != 2 {
		t.Errorf("expected 2 Application lines (parent + child), got %d:\n%s", count, plain)
	}

	if !strings.Contains(plain, "parent-app") {
		t.Errorf("expected parent-app in output:\n%s", plain)
	}
	if !strings.Contains(plain, "child-app") {
		t.Errorf("expected child-app in output:\n%s", plain)
	}
}

func TestSelectedResourceDetail_ReturnsResourceWithRawUID(t *testing.T) {
	v := NewTreeView(100, 20)
	v.ApplyTheme(theme.Default())
	v.SetAppMeta("my-app", "Healthy", "Synced")

	ns := "demo"
	degraded := "Degraded"
	healthMsg := "Deployment does not have minimum availability"
	createdAt := time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)
	v.UpsertAppTree("my-app", &api.ResourceTree{
		Nodes: []api.ResourceNode{
			{
				UID: "deploy-uid", Group: "apps", Version: "v1", Kind: "Deployment", Name: "web", Namespace: &ns,
				Health:    &api.ResourceHealth{Status: &degraded, Message: &healthMsg},
				CreatedAt: &createdAt,
			},
		},
	})

	v.SetSelectedIndex(1)

	detail, ok := v.SelectedResourceDetail()
	if !ok {
		t.Fatal("expected ok for a resource row")
	}
	want := ResourceSelection{
		AppName:       "my-app",
		Group:         "apps",
		Version:       "v1",
		Kind:          "Deployment",
		Namespace:     "demo",
		Name:          "web",
		UID:           "deploy-uid",
		Health:        "Degraded",
		HealthMessage: "Deployment does not have minimum availability",
		CreatedAt:     createdAt,
	}
	if detail != want {
		t.Errorf("expected %+v, got %+v", want, detail)
	}
}

func TestSelectedResourceDetail_SyntheticRootIsNotAResource(t *testing.T) {
	v := NewTreeView(100, 20)
	v.ApplyTheme(theme.Default())
	v.SetAppMeta("my-app", "Healthy", "Synced")

	v.UpsertAppTree("my-app", &api.ResourceTree{
		Nodes: []api.ResourceNode{
			{UID: "deploy-uid", Group: "apps", Version: "v1", Kind: "Deployment", Name: "web"},
		},
	})

	v.SetSelectedIndex(0)

	if _, ok := v.SelectedResourceDetail(); ok {
		t.Error("expected ok=false on the synthetic application root")
	}
}

func TestRender_RootRow_CarriesCompactSyncSummaryInline(t *testing.T) {
	v := NewTreeView(100, 20)
	v.ApplyTheme(theme.Default())
	v.SetAppMeta("my-app", "Degraded", "Synced")
	v.SetClock(func() time.Time { return time.Date(2026, 8, 4, 12, 2, 0, 0, time.UTC) })

	v.UpsertAppTree("my-app", &api.ResourceTree{
		Nodes: []api.ResourceNode{
			{UID: "deploy-uid", Group: "apps", Version: "v1", Kind: "Deployment", Name: "web"},
		},
	})
	v.SetAppSyncSummary("my-app", &model.SyncOpSummary{
		Phase:       "Failed",
		StartedAt:   time.Date(2026, 8, 4, 11, 59, 54, 0, time.UTC),
		FinishedAt:  time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC),
		Revision:    "a1b2c3d4e5f6789",
		InitiatedBy: "alice",
	})

	v.SetSelectedIndex(1)

	lines := strings.Split(stripANSI(v.Render()), "\n")

	want := "Application [my-app] (Degraded, Synced) · ✖ sync failed 2m ago"
	if lines[0] != want {
		t.Errorf("expected the root row, unpadded without the cursor, to be %q, got %q", want, lines[0])
	}
	if !strings.Contains(lines[1], "Deployment") {
		t.Errorf("expected the resource row directly under the root, got %q", lines[1])
	}
}

func TestRender_RootRowUnderCursor_KeepsTheSyncSummary(t *testing.T) {
	v := NewTreeView(100, 20)
	v.ApplyTheme(theme.Default())
	v.SetAppMeta("my-app", "Degraded", "Synced")
	v.SetClock(func() time.Time { return time.Date(2026, 8, 4, 12, 2, 0, 0, time.UTC) })
	v.UpsertAppTree("my-app", &api.ResourceTree{
		Nodes: []api.ResourceNode{
			{UID: "deploy-uid", Group: "apps", Version: "v1", Kind: "Deployment", Name: "web"},
		},
	})
	v.SetAppSyncSummary("my-app", &model.SyncOpSummary{
		Phase:      "Failed",
		FinishedAt: time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC),
	})
	v.SetSelectedIndex(0)

	lines := strings.Split(stripANSI(v.Render()), "\n")

	if !strings.Contains(lines[0], "· ✖ sync failed 2m ago") {
		t.Errorf("expected the highlighted root row to keep the summary, got %q", lines[0])
	}
}

func TestRender_RootRow_SucceededSummaryReadsSynced(t *testing.T) {
	v := NewTreeView(100, 20)
	v.ApplyTheme(theme.Default())
	v.SetAppMeta("my-app", "Healthy", "Synced")
	v.SetClock(func() time.Time { return time.Date(2026, 8, 4, 12, 2, 0, 0, time.UTC) })
	v.UpsertAppTree("my-app", &api.ResourceTree{
		Nodes: []api.ResourceNode{
			{UID: "deploy-uid", Group: "apps", Version: "v1", Kind: "Deployment", Name: "web"},
		},
	})
	v.SetAppSyncSummary("my-app", &model.SyncOpSummary{
		Phase:      "Succeeded",
		FinishedAt: time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC),
	})

	v.SetSelectedIndex(1)

	lines := strings.Split(stripANSI(v.Render()), "\n")

	if want := "Application [my-app] (Healthy, Synced) · ✔ synced 2m ago"; lines[0] != want {
		t.Errorf("expected the root row, unpadded without the cursor, to be %q, got %q", want, lines[0])
	}
}

func TestRender_RootRow_RunningSummaryReadsSyncing(t *testing.T) {
	v := NewTreeView(100, 20)
	v.ApplyTheme(theme.Default())
	v.SetAppMeta("my-app", "Healthy", "Synced")
	v.SetClock(func() time.Time { return time.Date(2026, 8, 4, 12, 2, 0, 0, time.UTC) })
	v.UpsertAppTree("my-app", &api.ResourceTree{
		Nodes: []api.ResourceNode{
			{UID: "deploy-uid", Group: "apps", Version: "v1", Kind: "Deployment", Name: "web"},
		},
	})
	v.SetAppSyncSummary("my-app", &model.SyncOpSummary{
		Phase:     "Running",
		StartedAt: time.Date(2026, 8, 4, 12, 1, 30, 0, time.UTC),
	})

	v.SetSelectedIndex(1)

	lines := strings.Split(stripANSI(v.Render()), "\n")

	if want := "Application [my-app] (Healthy, Synced) · ◌ syncing"; lines[0] != want {
		t.Errorf("expected the root row, unpadded without the cursor, to be %q, got %q", want, lines[0])
	}
}

func TestLineAccounting_InlineSummariesAddNoLines(t *testing.T) {
	v := NewTreeView(100, 20)
	v.ApplyTheme(theme.Default())
	v.SetClock(func() time.Time { return time.Date(2026, 8, 4, 12, 2, 0, 0, time.UTC) })

	for _, app := range []string{"app-a", "app-b"} {
		v.SetAppMeta(app, "Healthy", "Synced")
		v.UpsertAppTree(app, &api.ResourceTree{
			Nodes: []api.ResourceNode{
				{UID: "deploy-uid", Group: "apps", Version: "v1", Kind: "Deployment", Name: "web"},
			},
		})
	}
	v.SetAppSyncSummary("app-a", &model.SyncOpSummary{
		Phase:      "Succeeded",
		FinishedAt: time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC),
	})

	renderedLines := len(strings.Split(stripANSI(v.Render()), "\n"))
	if got := v.VisibleLineCount(); got != renderedLines {
		t.Errorf("VisibleLineCount() = %d, but Render() produced %d lines", got, renderedLines)
	}

	v.SetSelectedIndex(3)
	if got := v.SelectedLineIndex(); got != 4 {
		t.Errorf("SelectedLineIndex() = %d, want 4: a blank line separates the two apps", got)
	}
}

func TestSetSortHealth(t *testing.T) {
	v := NewTreeView(100, 20)
	v.ApplyTheme(theme.Default())

	root := &treeNode{uid: "root", kind: "Application", name: "app", health: "Healthy"}
	healthy := &treeNode{uid: "h1", kind: "Deployment", name: "healthy-dep", health: "Healthy", parent: root}
	degraded := &treeNode{uid: "d1", kind: "Deployment", name: "degraded-dep", health: "Degraded", parent: root}
	progressing := &treeNode{uid: "p1", kind: "Deployment", name: "progressing-dep", health: "Progressing", parent: root}
	root.children = []*treeNode{healthy, degraded, progressing}

	v.nodesByUID = map[string]*treeNode{"root": root, "h1": healthy, "d1": degraded, "p1": progressing}
	v.roots = []*treeNode{root}
	v.expanded = map[string]bool{"root": true}
	v.rebuildOrder()

	v.SetSort(model.SortConfig{Field: model.SortFieldHealth, Direction: model.SortAsc})

	output := v.Render()
	plain := stripANSI(output)
	lines := strings.Split(plain, "\n")

	findLine := func(name string) int {
		for i, l := range lines {
			if strings.Contains(l, name) {
				return i
			}
		}
		return -1
	}

	degradedLine := findLine("degraded-dep")
	progressingLine := findLine("progressing-dep")
	healthyLine := findLine("healthy-dep")

	if degradedLine < 0 || progressingLine < 0 || healthyLine < 0 {
		t.Fatalf("expected all three resources in output:\n%s", plain)
	}
	if degradedLine >= progressingLine {
		t.Errorf("expected Degraded (%d) before Progressing (%d):\n%s", degradedLine, progressingLine, plain)
	}
	if progressingLine >= healthyLine {
		t.Errorf("expected Progressing (%d) before Healthy (%d):\n%s", progressingLine, healthyLine, plain)
	}
}

func TestSetSortSync(t *testing.T) {
	v := NewTreeView(100, 20)
	v.ApplyTheme(theme.Default())

	root := &treeNode{uid: "root", kind: "Application", name: "app"}
	synced := &treeNode{uid: "s1", kind: "Service", name: "synced-svc", status: "Synced", parent: root}
	outofsync := &treeNode{uid: "o1", kind: "Service", name: "outofsync-svc", status: "OutOfSync", parent: root}
	unknown := &treeNode{uid: "u1", kind: "Service", name: "unknown-svc", status: "Unknown", parent: root}
	root.children = []*treeNode{synced, outofsync, unknown}

	v.nodesByUID = map[string]*treeNode{"root": root, "s1": synced, "o1": outofsync, "u1": unknown}
	v.roots = []*treeNode{root}
	v.expanded = map[string]bool{"root": true}
	v.rebuildOrder()

	v.SetSort(model.SortConfig{Field: model.SortFieldSync, Direction: model.SortAsc})

	output := v.Render()
	plain := stripANSI(output)
	lines := strings.Split(plain, "\n")

	findLine := func(name string) int {
		for i, l := range lines {
			if strings.Contains(l, name) {
				return i
			}
		}
		return -1
	}

	outofsyncLine := findLine("outofsync-svc")
	unknownLine := findLine("unknown-svc")
	syncedLine := findLine("synced-svc")

	if outofsyncLine < 0 || unknownLine < 0 || syncedLine < 0 {
		t.Fatalf("expected all three resources in output:\n%s", plain)
	}
	if outofsyncLine >= unknownLine {
		t.Errorf("expected OutOfSync (%d) before Unknown (%d):\n%s", outofsyncLine, unknownLine, plain)
	}
	if unknownLine >= syncedLine {
		t.Errorf("expected Unknown (%d) before Synced (%d):\n%s", unknownLine, syncedLine, plain)
	}
}

func TestSetSortHealthDesc(t *testing.T) {
	v := NewTreeView(100, 20)
	v.ApplyTheme(theme.Default())

	root := &treeNode{uid: "root", kind: "Application", name: "app"}
	healthy := &treeNode{uid: "h1", kind: "Deployment", name: "healthy-dep", health: "Healthy", parent: root}
	degraded := &treeNode{uid: "d1", kind: "Deployment", name: "degraded-dep", health: "Degraded", parent: root}
	root.children = []*treeNode{healthy, degraded}

	v.nodesByUID = map[string]*treeNode{"root": root, "h1": healthy, "d1": degraded}
	v.roots = []*treeNode{root}
	v.expanded = map[string]bool{"root": true}
	v.rebuildOrder()

	v.SetSort(model.SortConfig{Field: model.SortFieldHealth, Direction: model.SortDesc})

	output := v.Render()
	plain := stripANSI(output)
	lines := strings.Split(plain, "\n")

	findLine := func(name string) int {
		for i, l := range lines {
			if strings.Contains(l, name) {
				return i
			}
		}
		return -1
	}

	healthyLine := findLine("healthy-dep")
	degradedLine := findLine("degraded-dep")

	if healthyLine < 0 || degradedLine < 0 {
		t.Fatalf("expected both resources in output:\n%s", plain)
	}
	if healthyLine >= degradedLine {
		t.Errorf("expected Healthy (%d) before Degraded (%d) in desc order:\n%s", healthyLine, degradedLine, plain)
	}
}

func TestSetSortNameRestoresDefault(t *testing.T) {
	v := NewTreeView(100, 20)
	v.ApplyTheme(theme.Default())

	root := &treeNode{uid: "root", kind: "Application", name: "app"}
	a := &treeNode{uid: "a1", kind: "Deployment", name: "aaa", health: "Healthy", parent: root}
	b := &treeNode{uid: "b1", kind: "Deployment", name: "bbb", health: "Degraded", parent: root}
	root.children = []*treeNode{b, a}

	v.nodesByUID = map[string]*treeNode{"root": root, "a1": a, "b1": b}
	v.roots = []*treeNode{root}
	v.expanded = map[string]bool{"root": true}
	v.rebuildOrder()

	v.SetSort(model.SortConfig{Field: model.SortFieldName, Direction: model.SortAsc})

	output := v.Render()
	plain := stripANSI(output)
	lines := strings.Split(plain, "\n")

	findLine := func(name string) int {
		for i, l := range lines {
			if strings.Contains(l, name) {
				return i
			}
		}
		return -1
	}

	aaaLine := findLine("aaa")
	bbbLine := findLine("bbb")

	if aaaLine < 0 || bbbLine < 0 {
		t.Fatalf("expected both resources in output:\n%s", plain)
	}
	if aaaLine >= bbbLine {
		t.Errorf("expected aaa (%d) before bbb (%d) after name sort:\n%s", aaaLine, bbbLine, plain)
	}
}

func TestStatusStyle_OutOfSyncUsesDangerColor(t *testing.T) {
	v := NewTreeView(80, 24)
	v.ApplyTheme(theme.Default())

	danger := fmt.Sprintf("%v", v.statusStyle("degraded").GetForeground())
	if danger != fmt.Sprintf("%v", v.palette.Danger) {
		t.Fatalf("degraded foreground = %v, want palette.Danger %v", danger, v.palette.Danger)
	}

	for _, status := range []string{"outofsync", "OutOfSync", "OUTOFSYNC"} {
		got := fmt.Sprintf("%v", v.statusStyle(status).GetForeground())
		if got != danger {
			t.Errorf("statusStyle(%q) foreground = %v, want Danger %v (same as degraded)", status, got, danger)
		}
	}
}

func stripANSI(s string) string {
	var result strings.Builder
	inEscape := false
	for _, r := range s {
		if r == '\x1b' {
			inEscape = true
			continue
		}
		if inEscape {
			if r == 'm' {
				inEscape = false
			}
			continue
		}
		result.WriteRune(r)
	}
	return result.String()
}

func TestAppNamespace_RecordsLoadedNamespace(t *testing.T) {
	v := NewTreeView(100, 20)
	if _, ok := v.AppNamespace("payments"); ok {
		t.Fatal("a fresh tree must not know any app namespace")
	}

	v.SetAppNamespace("payments", "team-a")

	if ns, ok := v.AppNamespace("payments"); !ok || ns != "team-a" {
		t.Errorf("expected team-a, so that updates of a same-name app elsewhere can be ignored (ADR-0004), got %q (known=%v)", ns, ok)
	}
	if _, ok := v.AppNamespace("other"); ok {
		t.Error("an app that was never loaded must stay unknown")
	}
}
