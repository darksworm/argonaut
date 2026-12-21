package treeview

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/api"
	model "github.com/darksworm/argonaut/pkg/model"
)

func p6Golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "snapshots", "char_p6_"+name+".golden")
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

func p6Keys[T any](m map[string]T) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func p6Depth(n *treeNode) int {
	depth := 0
	for p := n.parent; p != nil; p = p.parent {
		depth++
	}
	return depth
}

func p6UID(n *treeNode) string {
	if n == nil {
		return "-"
	}
	return n.uid
}

func p6UIDs(nodes []*treeNode) string {
	parts := make([]string, len(nodes))
	for i, n := range nodes {
		parts[i] = p6UID(n)
	}
	return "[" + strings.Join(parts, " ") + "]"
}

func p6Ints(xs []int) string {
	if xs == nil {
		return "nil"
	}
	return fmt.Sprint(xs)
}

func p6Time(at time.Time) string {
	if at.IsZero() {
		return "zero"
	}
	return at.Format(time.RFC3339)
}

func p6Sort(v *TreeView) string {
	if v.sortConfig == nil {
		return "sort=nil\n"
	}
	return fmt.Sprintf("sort=%s/%s\n", v.sortConfig.Field, v.sortConfig.Direction)
}

func p6State(v *TreeView) string {
	var b strings.Builder
	fmt.Fprintf(&b, "size=%dx%d selIdx=%d SelectedUID=%q\n", v.width, v.height, v.selIdx, v.SelectedUID)
	fmt.Fprintf(&b, "filter=%q matches=%s currentMatch=%d\n", v.filterQuery, p6Ints(v.matchIndices), v.currentMatch)
	b.WriteString(p6Sort(v))
	for i, n := range v.order {
		fmt.Fprintf(&b, "row %d: %s%s expanded=%v\n", i, strings.Repeat("  ", p6Depth(n)), n.uid, v.expanded[n.uid])
	}
	return b.String()
}

func p6RootHeld(v *TreeView, root *treeNode) bool {
	for _, r := range v.roots {
		if r == root {
			return v.nodesByUID[root.uid] == root
		}
	}
	return false
}

func p6Maps(v *TreeView) string {
	var b strings.Builder
	fmt.Fprintf(&b, "roots=%s\n", p6UIDs(v.roots))
	for _, app := range p6Keys(v.nodesByApp) {
		fmt.Fprintf(&b, "nodesByApp[%s]=%v\n", app, v.nodesByApp[app])
	}
	for _, app := range p6Keys(v.rootByApp) {
		root := v.rootByApp[app]
		fmt.Fprintf(&b, "rootByApp[%s]=%s held=%v\n", app, root.uid, p6RootHeld(v, root))
	}
	for _, key := range p6Keys(v.expanded) {
		fmt.Fprintf(&b, "expanded[%s]=%v\n", key, v.expanded[key])
	}
	return b.String()
}

func p6Nodes(v *TreeView) string {
	var b strings.Builder
	for _, key := range p6Keys(v.nodesByUID) {
		n := v.nodesByUID[key]
		fmt.Fprintf(&b, "node %s: uid=%s kind=%q name=%q group=%q version=%q ns=%q\n", key, n.uid, n.kind, n.name, n.group, n.version, n.namespace)
		fmt.Fprintf(&b, "  status=%q health=%q healthMsg=%q created=%s\n", n.status, n.health, n.healthMsg, p6Time(n.createdAt))
		fmt.Fprintf(&b, "  parent=%s children=%s\n", p6UID(n.parent), p6UIDs(n.children))
	}
	return b.String()
}

func p6Dump(v *TreeView) string {
	return p6State(v) + p6Maps(v) + p6Nodes(v)
}

type p6Log struct {
	v *TreeView
	b strings.Builder
}

func (l *p6Log) dump(label string) {
	fmt.Fprintf(&l.b, "== %s ==\n%s\n", label, p6Dump(l.v))
}

func (l *p6Log) state(label string) {
	fmt.Fprintf(&l.b, "== %s ==\n%s\n", label, p6State(l.v))
}

func (l *p6Log) send(msg tea.Msg) {
	got, cmd := l.v.Update(msg)
	fmt.Fprintf(&l.b, "== %T %q: self=%v nilCmd=%v ==\n%s\n", msg, fmt.Sprint(msg), got == tea.Model(l.v), cmd == nil, p6State(l.v))
}

func (l *p6Log) keys(names ...string) {
	for _, name := range names {
		l.send(p6Key(name))
	}
}

func p6Key(name string) tea.KeyPressMsg {
	codes := map[string]rune{"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight}
	if code, ok := codes[name]; ok {
		return tea.KeyPressMsg{Code: code}
	}
	r := []rune(name)[0]
	return tea.KeyPressMsg{Code: r, Text: name}
}

func p6Refs(uids ...string) []api.ResourceRef {
	refs := make([]api.ResourceRef, len(uids))
	for i, uid := range uids {
		refs[i] = api.ResourceRef{UID: uid}
	}
	return refs
}

func p6Health(status, message string) *api.ResourceHealth {
	h := &api.ResourceHealth{}
	if status != "" {
		h.Status = p5Str(status)
	}
	if message != "" {
		h.Message = p5Str(message)
	}
	return h
}

func p6RichTree() *api.ResourceTree {
	created := p5Now.Add(-2 * time.Hour)
	return &api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "dep", Kind: "Deployment", Name: "web", Namespace: p5Str("prod"), Group: "apps", Version: "v1", Status: "Synced", Health: p6Health("Healthy", "ok"), CreatedAt: &created},
		{UID: "rs", Kind: "ReplicaSet", Name: "web-6d4", Namespace: p5Str("prod"), Group: "apps", Version: "v1", Health: p6Health("Healthy", ""), ParentRefs: p6Refs("dep")},
		{UID: "pod", Kind: "Pod", Name: "web-6d4-a", Namespace: p5Str("prod"), Version: "v1", Health: p6Health("Progressing", "pulling image"), ParentRefs: p6Refs("rs")},
		{UID: "svc", Kind: "Service", Name: "web", Namespace: p5Str("prod"), Version: "v1", Status: "OutOfSync", Health: p6Health("", "no endpoints")},
		{UID: "role", Kind: "ClusterRole", Name: "reader", Group: "rbac.authorization.k8s.io", Version: "v1"},
		{UID: "cm", Kind: "ConfigMap", Name: "settings", Namespace: p5Str("prod"), Version: "v1", Status: "Synced", ParentRefs: p6Refs("gone")},
	}}
}

func p6RichApp() *TreeView {
	v := p5NewView(100, 30)
	v.SetAppMeta("demo", "Healthy", "Synced")
	v.UpsertAppTree("demo", p6RichTree())
	return v
}

func TestChar_P6_UpsertFirstTree(t *testing.T) {
	l := &p6Log{v: p5NewView(100, 30)}
	l.dump("empty view")
	l.v.SetAppMeta("demo", "Healthy", "Synced")
	l.v.UpsertAppTree("demo", p6RichTree())
	l.dump("first tree of demo")
	p6Golden(t, "upsert_first_tree", l.b.String())
}

func p6FewerTree() *api.ResourceTree {
	return &api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "dep", Kind: "Deployment", Name: "web", Namespace: p5Str("prod"), Status: "OutOfSync", Health: p6Health("Degraded", "crash")},
		{UID: "svc", Kind: "Service", Name: "web", Namespace: p5Str("prod")},
	}}
}

func p6MoreTree() *api.ResourceTree {
	tree := p6RichTree()
	tree.Nodes = append(tree.Nodes,
		api.ResourceNode{UID: "pod2", Kind: "Pod", Name: "web-6d4-b", Namespace: p5Str("prod"), ParentRefs: p6Refs("rs")},
		api.ResourceNode{UID: "job", Kind: "Job", Name: "migrate", Namespace: p5Str("prod")},
	)
	return tree
}

func p6MovedTree() *api.ResourceTree {
	tree := p6MoreTree()
	tree.Nodes[2].ParentRefs = p6Refs("dep")
	tree.Nodes[3].ParentRefs = p6Refs("job")
	return tree
}

func TestChar_P6_UpsertSameAppAgain(t *testing.T) {
	l := &p6Log{v: p6RichApp()}
	p5Collapse(t, l.v, "demo::rs")
	l.v.SetSelectedIndex(l.v.VisibleCount() - 1)
	l.v.SetFilter("web")
	l.dump("before: rs collapsed, cursor last, filter web")
	l.v.UpsertAppTree("demo", p6FewerTree())
	l.dump("fewer nodes")
	p5Collapse(t, l.v, "demo::dep")
	l.v.UpsertAppTree("demo", p6MoreTree())
	l.dump("more nodes")
	l.v.SetSelectedIndex(3)
	l.v.UpsertAppTree("demo", p6MovedTree())
	l.dump("moved nodes: pod under dep, svc under job")
	p6Golden(t, "upsert_same_app_again", l.b.String())
}

func p6AlphaTree() *api.ResourceTree {
	return &api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "job", Kind: "Job", Name: "migrate", Namespace: p5Str("db"), Status: "OutOfSync", Health: p6Health("Degraded", "")},
		{UID: "jpod", Kind: "Pod", Name: "migrate-x", Namespace: p5Str("db"), ParentRefs: p6Refs("job")},
	}}
}

func TestChar_P6_UpsertSecondApp(t *testing.T) {
	l := &p6Log{v: p6RichApp()}
	l.v.SetSelectedIndex(2)
	l.v.SetAppMeta("alpha", "Degraded", "OutOfSync")
	l.v.UpsertAppTree("alpha", p6AlphaTree())
	l.dump("alpha added before demo")
	l.v.UpsertAppTree("zeta", &api.ResourceTree{})
	l.dump("zeta added with an empty tree and no meta")
	l.v.UpsertAppTree("demo", p6FewerTree())
	l.dump("demo replaced between alpha and zeta")
	p6Golden(t, "upsert_second_app", l.b.String())
}

func p6AppCRTree() *api.ResourceTree {
	return &api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "self", Kind: "Application", Name: "demo", Namespace: p5Str("argocd"), Health: p6Health("Healthy", "")},
		{UID: "dep", Kind: "Deployment", Name: "web", Namespace: p5Str("prod"), ParentRefs: p6Refs("self")},
		{UID: "rs", Kind: "ReplicaSet", Name: "web-6d4", Namespace: p5Str("prod"), ParentRefs: p6Refs("dep")},
		{UID: "cm", Kind: "ConfigMap", Name: "settings", Namespace: p5Str("prod"), ParentRefs: p6Refs("self")},
		{UID: "nested", Kind: "Application", Name: "demo", Namespace: p5Str("argocd"), ParentRefs: p6Refs("dep")},
		{UID: "child", Kind: "Application", Name: "child-app", Namespace: p5Str("argocd")},
		{UID: "other", Kind: "Deployment", Name: "demo", Namespace: p5Str("prod")},
	}}
}

func TestChar_P6_UpsertApplicationCR(t *testing.T) {
	l := &p6Log{v: p5NewView(100, 30)}
	l.v.SetAppMeta("demo", "Healthy", "Synced")
	l.v.UpsertAppTree("demo", p6AppCRTree())
	l.dump("Application CR demo as a root with children")
	lone := &api.ResourceTree{Nodes: []api.ResourceNode{{UID: "self", Kind: "Application", Name: "demo"}}}
	l.v.UpsertAppTree("demo", lone)
	l.dump("Application CR demo alone")
	p6Golden(t, "upsert_application_cr", l.b.String())
}

func TestChar_P6_UpsertTwoParents(t *testing.T) {
	l := &p6Log{v: p5NewView(100, 30)}
	l.v.UpsertAppTree("demo", &api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "a", Kind: "Deployment", Name: "a"},
		{UID: "b", Kind: "Deployment", Name: "b"},
		{UID: "shared", Kind: "Pod", Name: "shared", ParentRefs: p6Refs("a", "gone", "b")},
	}})
	l.dump("node with two parents in the tree and one missing")
	p6Golden(t, "upsert_two_parents", l.b.String())
}

func TestChar_P6_UpsertSortedBeforehand(t *testing.T) {
	l := &p6Log{v: p5NewView(100, 30)}
	l.v.SetSort(model.SortConfig{Field: model.SortFieldHealth, Direction: model.SortAsc})
	l.dump("sort by health set on an empty view")
	l.v.SetAppMeta("demo", "Healthy", "Synced")
	l.v.UpsertAppTree("demo", p6MoreTree())
	l.dump("tree upserted under sort by health")
	l.v.SetSort(model.SortConfig{Field: model.SortFieldName, Direction: model.SortDesc})
	l.v.UpsertAppTree("demo", p6MoreTree())
	l.dump("tree upserted again under sort by name desc")
	p6Golden(t, "upsert_sorted_beforehand", l.b.String())
}

func p6TeamTree(ns string) *api.ResourceTree {
	return &api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: ns + "-dep", Kind: "Deployment", Name: "web", Namespace: p5Str(ns), Status: "Synced"},
		{UID: ns + "-svc", Kind: "Service", Name: "web-" + ns, Namespace: p5Str(ns), ParentRefs: p6Refs(ns + "-dep")},
	}}
}

func TestChar_P6_UpsertSameNameApps(t *testing.T) {
	l := &p6Log{v: p5NewView(100, 30)}
	l.v.SetAppMeta("web", "Healthy", "Synced")
	l.v.SetAppNamespace("web", "team-a")
	l.v.UpsertAppTree("web", p6TeamTree("team-a"))
	l.dump("web of team-a")
	l.v.SetAppMeta("web", "Degraded", "OutOfSync")
	l.v.SetAppNamespace("web", "team-b")
	l.v.UpsertAppTree("web", p6TeamTree("team-b"))
	l.dump("web of team-b upserted after it")
	ns, ok := l.v.AppNamespace("web")
	fmt.Fprintf(&l.b, "AppNamespace(web)=%q %v\n", ns, ok)
	p6Golden(t, "upsert_same_name_apps", l.b.String())
}

func (l *p6Log) snapshot() orderStateSnapshot {
	snap := l.v.snapshotOrderState()
	fmt.Fprintf(&l.b, "snapshot=%+v\n", snap)
	return snap
}

func (l *p6Log) restored(label string, snap orderStateSnapshot) {
	l.v.restoreOrderState(snap)
	l.state(label)
}

func (l *p6Log) upsertKeeping(label, app string, tree *api.ResourceTree) {
	snap := l.snapshot()
	l.v.UpsertAppTree(app, tree)
	l.state(label + ": after upsert")
	l.restored(label+": after restore", snap)
}

func p6FilteredTwoApps(t *testing.T, query string, cursor string) *p6Log {
	l := &p6Log{v: p5TwoApps(100, 30)}
	l.v.SetFilter(query)
	l.v.SetSelectedIndex(p5Index(t, l.v, cursor))
	return l
}

func TestChar_P6_OrderStateThroughSort(t *testing.T) {
	l := p6FilteredTwoApps(t, "web", "demo::svc")
	l.v.currentMatch = 2
	l.state("start: filter web, current match 2, cursor on svc")
	for _, field := range []model.SortField{model.SortFieldHealth, model.SortFieldSync, model.SortFieldName} {
		for _, dir := range []model.SortDirection{model.SortAsc, model.SortDesc} {
			l.snapshot()
			l.v.SetSort(model.SortConfig{Field: field, Direction: dir})
			l.state(fmt.Sprintf("SetSort %s/%s", field, dir))
		}
	}
	p6Golden(t, "order_state_through_sort", l.b.String())
}

func p6DemoTreeWith(extra ...p5Res) *api.ResourceTree {
	tree := p5DemoTree()
	tree.Nodes = append(tree.Nodes, p5Tree(extra...).Nodes...)
	return tree
}

func p6DemoTreeWithout(uids ...string) *api.ResourceTree {
	tree := &api.ResourceTree{}
	drop := strings.Join(uids, ",") + ","
	for _, n := range p5DemoTree().Nodes {
		if !strings.Contains(drop, n.UID+",") {
			tree.Nodes = append(tree.Nodes, n)
		}
	}
	return tree
}

type p6Upsert struct {
	query, cursor string
	current       int
	label, app    string
	tree          *api.ResourceTree
}

func p6UpsertKeepingLog(t *testing.T, c p6Upsert) string {
	l := p6FilteredTwoApps(t, c.query, c.cursor)
	l.v.currentMatch = c.current
	l.upsertKeeping(c.label, c.app, c.tree)
	return l.b.String()
}

func TestChar_P6_OrderStateThroughUpsert(t *testing.T) {
	cases := []p6Upsert{
		{"web", "demo::svc", 4, "selected moves, all matches and the current one survive", "demo", p6DemoTreeWith(p5Res{uid: "aaa", kind: "ConfigMap", name: "aaa"})},
		{"web", "demo::pod2", 3, "selected and current match gone, some matches survive", "demo", p6DemoTreeWithout("pod1", "pod2")},
		{"web", "demo::rs", 1, "no match survives", "demo", p6DemoTreeWithout("dep", "rs", "pod1", "pod2", "svc")},
		{"zzz", "alpha::jpod", 3, "no matches before", "alpha", p5Tree(p5Res{uid: "job", kind: "Job", name: "migrate"})},
		{"web", "demo::svc", 4, "other app emptied, selection and matches move up", "alpha", p5Tree()},
	}
	var b strings.Builder
	for _, c := range cases {
		b.WriteString(p6UpsertKeepingLog(t, c))
	}
	p6Golden(t, "order_state_through_upsert", b.String())
}

func TestChar_P6_OrderStateOddInputs(t *testing.T) {
	p6Golden(t, "order_state_odd_inputs", p6OrderStateOddLog(t))
}

func p6OrderStateOddLog(t *testing.T) string {
	l := p6FilteredTwoApps(t, "web", "demo::svc")
	l.v.selIdx, l.v.SelectedUID = 99, "demo::rs"
	l.restored("selIdx out of range, SelectedUID rs exists", l.snapshot())
	l.v.selIdx, l.v.SelectedUID = 99, "demo::gone"
	l.restored("selIdx out of range, SelectedUID gone: clamp", l.snapshot())
	l.v.selIdx, l.v.SelectedUID = -1, ""
	l.restored("selIdx -1, no SelectedUID", l.snapshot())
	l.v.selIdx, l.v.SelectedUID = -1, "demo::dep"
	l.restored("selIdx -1, SelectedUID dep", l.snapshot())
	l.v.matchIndices = append(l.v.matchIndices, 99, -1)
	l.v.currentMatch = 99
	l.restored("match index and current match out of range", l.snapshot())
	l.v.matchIndices, l.v.currentMatch = []int{10, 6}, 1
	l.restored("matches out of order", l.snapshot())
	return l.b.String() + p6OrderStateEmptyLog()
}

func p6OrderStateEmptyLog() string {
	l := &p6Log{v: p5NewView(100, 30)}
	l.v.SelectedUID, l.v.selIdx, l.v.currentMatch = "stale", 5, 2
	l.restored("empty view", l.snapshot())
	return l.b.String()
}

func p6Statuses() []api.ResourceStatus {
	return []api.ResourceStatus{
		{Kind: "Deployment", Name: "web", Namespace: "prod", Status: "OutOfSync", Health: p6Health("Degraded", "")},
		{Group: "apps", Kind: "Deployment", Name: "web", Namespace: "prod", Status: "Unknown", Health: p6Health("Missing", "")},
		{Kind: "Service", Name: "web", Namespace: "prod", Status: ""},
		{Kind: "Pod", Name: "web-6d4-a", Namespace: "prod", Status: "", Health: p6Health("", "no status")},
		{Kind: "ReplicaSet", Name: "web-6d4", Namespace: "prod", Status: "OutOfSync", Health: p6Health("Missing", "")},
		{Kind: "ConfigMap", Name: "settings", Namespace: "prod", Status: "OutOfSync"},
		{Kind: "ConfigMap", Name: "settings", Namespace: "prod", Status: "Synced", Health: p6Health("Degraded", "")},
		{Kind: "ConfigMap", Name: "nope", Namespace: "prod", Status: "OutOfSync"},
		{Kind: "Job", Name: "migrate", Namespace: "db", Status: "Synced", Health: p6Health("Healthy", "")},
		{Kind: "Application", Name: "demo", Status: "Unknown", Health: p6Health("Suspended", "")},
	}
}

func TestChar_P6_ResourceStatusForApp(t *testing.T) {
	l := p6FilteredTwoApps(t, "outofsync", "demo::svc")
	l.v.NextMatch()
	l.dump("before: filter outofsync, next match")
	l.v.SetResourceStatuses("demo", p6Statuses())
	l.dump("statuses for demo, no sort config")
	p6Golden(t, "resource_status_for_app", l.b.String())
}

func TestChar_P6_ResourceStatusGroup(t *testing.T) {
	l := &p6Log{v: p6RichApp()}
	l.v.SetResourceStatuses("demo", []api.ResourceStatus{
		{Kind: "Deployment", Name: "web", Namespace: "prod", Status: "Unknown", Health: p6Health("Missing", "")},
		{Group: "apps", Kind: "ReplicaSet", Name: "web-6d4", Namespace: "prod", Status: "OutOfSync", Health: p6Health("Degraded", "")},
		{Group: "rbac.authorization.k8s.io", Kind: "ClusterRole", Name: "reader", Status: "Synced"},
	})
	l.dump("statuses matched by group, kind, namespace and name")
	p6Golden(t, "resource_status_group", l.b.String())
}

func TestChar_P6_ResourceStatusUnknownApp(t *testing.T) {
	l := p6FilteredTwoApps(t, "web", "demo::svc")
	l.v.SetSort(model.SortConfig{Field: model.SortFieldHealth, Direction: model.SortAsc})
	l.v.NextMatch()
	l.v.nodesByUID["demo::svc"].health = "Degraded"
	l.state("before: sort by health, svc made Degraded without a re-sort")
	l.v.SetResourceStatuses("ghost", p6Statuses())
	l.dump("statuses for an app not in the view")
	l.v.SetResourceStatuses("demo", nil)
	l.state("no statuses for demo")
	p6Golden(t, "resource_status_unknown_app", l.b.String())
}

func TestChar_P6_ResourceStatusResort(t *testing.T) {
	l := p6FilteredTwoApps(t, "web", "demo::cm")
	l.v.SetSort(model.SortConfig{Field: model.SortFieldSync, Direction: model.SortAsc})
	l.v.NextMatch()
	l.v.SetSelectedIndex(p5Index(t, l.v, "demo::cm"))
	l.state("before: sort by sync, next match, cursor on cm")
	l.v.SetResourceStatuses("demo", p6Statuses())
	l.state("statuses for demo under sort by sync")
	l.v.SetSort(model.SortConfig{Field: model.SortFieldHealth, Direction: model.SortDesc})
	l.v.NextMatch()
	l.v.SetResourceStatuses("demo", []api.ResourceStatus{{Kind: "Pod", Name: "web-6d4-b", Namespace: "prod", Health: p6Health("Degraded", "")}})
	l.state("pod2 Degraded under sort by health desc")
	l.v.SetSort(model.SortConfig{Field: model.SortFieldName, Direction: model.SortAsc})
	l.v.nodesByUID["demo::cm"].name = "zzz"
	l.v.SetResourceStatuses("demo", []api.ResourceStatus{{Kind: "Service", Name: "web", Namespace: "prod", Status: "OutOfSync"}})
	l.state("cm renamed zzz without a re-sort, statuses under sort by name")
	p6Golden(t, "resource_status_resort", l.b.String())
}

type p6Other struct{}

func TestChar_P6_UpdateVertical(t *testing.T) {
	l := &p6Log{v: p5TwoApps(100, 30)}
	l.state("start")
	l.keys("up", "k", "down", "j")
	l.v.SetSelectedIndex(l.v.VisibleCount() - 1)
	l.state("cursor on the last row")
	l.keys("down", "j", "up", "k")
	p6Golden(t, "update_vertical", l.b.String())
}

func p6At(t *testing.T, l *p6Log, key string) {
	t.Helper()
	l.v.SetSelectedIndex(p5Index(t, l.v, key))
	l.state("cursor on " + key)
}

func TestChar_P6_UpdateLeft(t *testing.T) {
	l := &p6Log{v: p5TwoApps(100, 30)}
	p6At(t, l, "demo::dep")
	l.keys("left", "left", "h", "left", "right")
	p6At(t, l, "demo::dep")
	l.keys("l")
	p6At(t, l, "demo::pod1")
	l.keys("left")
	p6At(t, l, "alpha::child")
	l.keys("h")
	p6At(t, l, "alpha::jpod")
	l.v.expanded["alpha::jpod"] = false
	l.keys("h")
	l.v.order[p5Index(t, l.v, "demo::svc")].parent = &treeNode{uid: "ghost"}
	p6At(t, l, "demo::svc")
	l.keys("left")
	p6Golden(t, "update_left", l.b.String())
}

func TestChar_P6_UpdateRight(t *testing.T) {
	l := &p6Log{v: p5TwoApps(100, 30)}
	p5Collapse(t, l.v, "demo::dep")
	p5Collapse(t, l.v, "demo::__app_root__")
	p6At(t, l, "demo::__app_root__")
	l.keys("right", "down", "down", "l", "right")
	p6At(t, l, "demo::pod1")
	l.v.expanded["demo::pod1"] = false
	l.keys("right", "l")
	p6Golden(t, "update_right", l.b.String())
}

func TestChar_P6_UpdateOtherMessages(t *testing.T) {
	l := &p6Log{v: p5TwoApps(100, 30)}
	l.v.selIdx = 6
	l.state("selIdx set to 6 without syncing SelectedUID")
	l.keys("x")
	l.v.selIdx = 7
	l.state("selIdx set to 7 without syncing SelectedUID")
	l.send(p6Other{})
	l.send(tea.WindowSizeMsg{Width: 80, Height: 20})
	l.send(tea.KeyReleaseMsg{Code: tea.KeyDown})
	l.send(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift})
	p6Golden(t, "update_other_messages", l.b.String())
}

func TestChar_P6_UpdateEmptyTree(t *testing.T) {
	l := &p6Log{v: p5NewView(100, 30)}
	l.v.SelectedUID = "stale"
	l.state("empty view with a stale SelectedUID")
	l.keys("up", "down", "left", "right", "k", "j", "h", "l", "x")
	l.send(tea.WindowSizeMsg{Width: 40, Height: 24})
	p6Golden(t, "update_empty_tree", l.b.String())
}

func (l *p6Log) selections(label string) {
	res := l.v.GetSelectedResources()
	lines := make([]string, len(res))
	for i, r := range res {
		lines[i] = fmt.Sprintf("  %+v missing=%v", r, r.IsMissing())
	}
	sort.Strings(lines)
	fmt.Fprintf(&l.b, "== %s ==\nselIdx=%d nil=%v len=%d\n", label, l.v.selIdx, res == nil, len(res))
	for _, line := range lines {
		l.b.WriteString(line + "\n")
	}
}

func TestChar_P6_SelectedResourcesExplicit(t *testing.T) {
	l := &p6Log{v: p5TwoApps(100, 30)}
	p5Select(t, l.v, "demo::pod1", "demo::cm", "alpha::jpod")
	l.v.SetSelectedIndex(p5Index(t, l.v, "demo::svc"))
	l.selections("pod1, cm and jpod selected across 2 apps, cursor on svc")
	l.v.selectedUIDs["demo::gone"] = true
	l.v.selectedUIDs["alpha::child"] = true
	l.v.selectedUIDs["demo::__app_root__"] = true
	l.selections("a uid that does not exist, a child Application and the synthetic root added")
	l.v.nodesByUID["demo::svc"].status = "Missing"
	l.v.selectedUIDs["demo::svc"] = true
	l.selections("svc Missing and selected")
	p6Golden(t, "selected_resources_explicit", l.b.String())
}

func TestChar_P6_SelectedResourcesStale(t *testing.T) {
	l := &p6Log{v: p6RichApp()}
	p5Select(t, l.v, "demo::pod")
	l.selections("pod selected")
	l.v.UpsertAppTree("demo", p6FewerTree())
	l.selections("pod gone after an upsert")
	fmt.Fprintf(&l.b, "HasSelection=%v SelectionCount=%d\n", l.v.HasSelection(), l.v.SelectionCount())
	p6Golden(t, "selected_resources_stale", l.b.String())
}

func TestChar_P6_SelectedResourcesCursor(t *testing.T) {
	l := &p6Log{v: p5TwoApps(100, 30)}
	for _, key := range []string{"alpha::jpod", "demo::svc", "demo::__app_root__", "alpha::child"} {
		l.v.SetSelectedIndex(p5Index(t, l.v, key))
		l.selections("cursor on " + key)
	}
	l.v.selIdx = 99
	l.selections("selIdx past the end")
	l.v.selIdx = -1
	l.selections("selIdx -1")
	l.v = p5NewView(100, 30)
	l.selections("empty tree")
	p6Golden(t, "selected_resources_cursor", l.b.String())
}

func TestChar_P6_SelectedResourcesAppNameFallback(t *testing.T) {
	l := &p6Log{v: p5NewView(100, 30)}
	l.v.SetAppMeta("other", "", "")
	l.v.UpsertAppTree("", p5Tree(p5Res{uid: "dep", kind: "Deployment", name: "web", ns: "prod", status: "Synced"}))
	l.v.SetSelectedIndex(p5Index(t, l.v, "::dep"))
	l.selections("cursor on a node of the app with an empty name")
	bare := &treeNode{uid: "bare", kind: "Pod", name: "bare"}
	l.v.order = append(l.v.order, bare)
	l.v.SetSelectedIndex(len(l.v.order) - 1)
	l.selections("cursor on a node whose uid has no app prefix")
	l.v.nodesByUID["bare"] = bare
	l.v.nodesByUID["team::web::dep"] = &treeNode{uid: "team::web::dep", kind: "Deployment", name: "web"}
	l.v.selectedUIDs = map[string]bool{"::dep": true, "bare": true, "team::web::dep": true}
	l.selections("explicit: empty prefix, no prefix, two separators")
	p6Golden(t, "selected_resources_app_name_fallback", l.b.String())
}

func TestChar_P6_ResourceStatusAfterAppCR(t *testing.T) {
	l := &p6Log{v: p5NewView(100, 30)}
	l.v.SetAppMeta("demo", "Healthy", "Synced")
	l.v.UpsertAppTree("demo", p6AppCRTree())
	l.v.SetResourceStatuses("demo", p6Statuses())
	l.dump("statuses after a tree whose Application CR was filtered out")
	l.v.SetSort(model.SortConfig{Field: model.SortFieldSync, Direction: model.SortAsc})
	l.v.SetResourceStatuses("demo", p6Statuses())
	l.state("statuses again under sort by sync")
	p6Golden(t, "resource_status_after_app_cr", l.b.String())
}

func TestChar_P6_OrderStateRowZeroMatch(t *testing.T) {
	l := p6FilteredTwoApps(t, "alpha", "alpha::__app_root__")
	l.state("filter alpha matches row 0")
	l.snapshot()
	l.v.SetSort(model.SortConfig{Field: model.SortFieldName, Direction: model.SortDesc})
	l.state("SetSort name/desc")
	l.snapshot()
	l.v.rebuildOrderPreservingState()
	l.state("rebuild with the row-0 match current")
	p6Golden(t, "order_state_row_zero_match", l.b.String())
}

func TestChar_P6_UpdateCursorBeforeFirstRow(t *testing.T) {
	l := &p6Log{v: p5TwoApps(100, 30)}
	l.v.selIdx = -1
	l.state("selIdx -1 on a non-empty tree")
	l.keys("left", "right", "x", "up", "down")
	p6Golden(t, "update_cursor_before_first_row", l.b.String())
}
