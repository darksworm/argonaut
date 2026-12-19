package treeview

import (
	"fmt"
	"image/color"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/humantime"
	model "github.com/darksworm/argonaut/pkg/model"
	pkgsort "github.com/darksworm/argonaut/pkg/sort"
	"github.com/darksworm/argonaut/pkg/theme"
)

// TreeView wraps a simple interactive tree for displaying ArgoCD resource trees.
// It intentionally keeps state minimal and integrates with Bubble Tea.
type TreeView struct {
	Model       tea.Model // kept to satisfy requested shape; this instance is itself a tea.Model
	SelectedUID string

	width  int
	height int

	nodesByUID map[string]*treeNode
	// Per-app bookkeeping so we can upsert multiple apps into a single view
	nodesByApp map[string][]string // appName -> list of node keys
	rootByApp  map[string]*treeNode
	roots      []*treeNode
	expanded   map[string]bool
	order      []*treeNode // visible nodes in DFS order based on expanded
	selIdx     int

	// Deprecated single-app fields; kept for compatibility in legacy SetData path
	appName   string
	appHealth string
	appSync   string
	// Multi-app metadata for synthetic roots
	appMeta map[string]struct{ health, sync string }

	// Theme colors
	palette theme.Palette

	// Filter/search state
	filterQuery  string // Current search query (empty = no filter)
	matchIndices []int  // Indices in 'order' that match the query
	currentMatch int    // Current position in matchIndices (for n/N navigation)

	// Multi-selection state for resource deletion
	selectedUIDs map[string]bool // UIDs of selected resources

	// Desaturate mode: when true, only highlight selected items (not cursor),
	// and scope highlights to just the resource text (not tree prefixes or padding)
	desaturateMode bool

	// Flash mode: when true, all rows are highlighted with success color (refresh feedback)
	flashAll bool

	// Sort configuration for ordering siblings in the tree
	sortConfig *model.SortConfig

	// Last-sync-operation summaries rendered under each app root
	syncSummaries map[string]*model.SyncOpSummary
	// Argo CD namespace each app root was loaded from. One tree never shows
	// two apps with the same name, so the name keys stay unique; this lets
	// callers check a same-name app elsewhere is not the one shown (ADR-0004)
	appNamespaces map[string]string
	// Time source for relative timestamps; overridable for deterministic tests
	now func() time.Time
}

// ResourceSelection represents a selected resource for deletion
type ResourceSelection struct {
	AppName   string
	Group     string
	Version   string
	Kind      string
	Namespace string
	Name      string
	UID       string // Kubernetes object UID (without the treeview's appName:: prefix)
	Status    string // Sync status (e.g., "Synced", "OutOfSync", "Missing")
	Health    string // Health status (e.g., "Healthy", "Degraded", "Missing")
	// HealthMessage is the controller's explanation of the health status
	HealthMessage string
	// CreatedAt is the resource's creation time; zero when unknown
	CreatedAt time.Time
}

// IsMissing returns true if the resource has Missing status or health
func (r ResourceSelection) IsMissing() bool {
	status := strings.TrimSpace(strings.ToLower(r.Status))
	health := strings.TrimSpace(strings.ToLower(r.Health))
	return status == "missing" || health == "missing"
}

type treeNode struct {
	uid       string
	group     string
	version   string
	kind      string
	name      string
	namespace string
	status    string
	health    string
	healthMsg string
	createdAt time.Time
	parent    *treeNode
	children  []*treeNode
}

// SortKey satisfies pkgsort.Sortable.
func (n *treeNode) SortKey() model.SortKey {
	return model.SortKey{Health: n.health, Sync: n.status, Kind: n.kind, Name: n.name}
}

// sortNodeChildren sorts a sibling list using the current sort config via pkgsort.Sort.
// A nil sortConfig resolves to the default: name ascending, with kind as tiebreak.
func (v *TreeView) sortNodeChildren(list []*treeNode) {
	cfg := model.SortConfig{Field: model.SortFieldName, Direction: model.SortAsc}
	if v.sortConfig != nil {
		cfg = *v.sortConfig
	}
	pkgsort.Sort(list, cfg)
}

type orderStateSnapshot struct {
	selectedUID string
	matchUIDs   []string
	currentUID  string
}

// snapshotOrderState captures selection and search state by node UID so it can
// survive a rebuild that changes row ordering.
func (v *TreeView) snapshotOrderState() orderStateSnapshot {
	snapshot := orderStateSnapshot{selectedUID: v.orderStateSelectedUID()}
	if len(v.matchIndices) > 0 {
		snapshot.matchUIDs = v.orderStateMatchUIDs()
		if v.currentMatch >= 0 && v.currentMatch < len(snapshot.matchUIDs) {
			snapshot.currentUID = snapshot.matchUIDs[v.currentMatch]
		}
	}
	return snapshot
}

func (v *TreeView) orderStateSelectedUID() string {
	if v.selIdx >= 0 && v.selIdx < len(v.order) {
		return v.order[v.selIdx].uid
	}
	if v.SelectedUID == "" {
		return ""
	}
	if _, ok := v.nodesByUID[v.SelectedUID]; ok {
		return v.SelectedUID
	}
	return ""
}

func (v *TreeView) orderStateMatchUIDs() []string {
	matchUIDs := make([]string, 0, len(v.matchIndices))
	for _, idx := range v.matchIndices {
		if idx >= 0 && idx < len(v.order) {
			matchUIDs = append(matchUIDs, v.order[idx].uid)
		}
	}
	return matchUIDs
}

// restoreOrderState remaps preserved UIDs back onto the rebuilt row order,
// restoring the selected row and active search matches if those nodes still exist.
func (v *TreeView) restoreOrderState(snapshot orderStateSnapshot) {
	uidToIndex := v.orderStateIndexByUID()
	v.restoreOrderStateSelection(snapshot.selectedUID, uidToIndex)
	if len(snapshot.matchUIDs) == 0 {
		v.matchIndices = nil
		v.currentMatch = 0
		return
	}
	v.restoreOrderStateMatches(snapshot, uidToIndex)
}

func (v *TreeView) orderStateIndexByUID() map[string]int {
	uidToIndex := make(map[string]int, len(v.order))
	for idx, node := range v.order {
		uidToIndex[node.uid] = idx
	}
	return uidToIndex
}

func (v *TreeView) restoreOrderStateSelection(selectedUID string, uidToIndex map[string]int) {
	if selectedUID != "" {
		if idx, ok := uidToIndex[selectedUID]; ok {
			v.selIdx = idx
		}
	}
	if v.selIdx >= len(v.order) {
		v.selIdx = max(0, len(v.order)-1)
	}
	if v.selIdx >= 0 && v.selIdx < len(v.order) {
		v.SelectedUID = v.order[v.selIdx].uid
	} else {
		v.SelectedUID = ""
	}
}

func (v *TreeView) restoreOrderStateMatches(snapshot orderStateSnapshot, uidToIndex map[string]int) {
	matchIndices, currentMatchIndex := orderStateMatchIndices(snapshot, uidToIndex)
	v.matchIndices = matchIndices
	if len(v.matchIndices) == 0 {
		v.currentMatch = 0
		return
	}
	v.currentMatch = 0
	if currentMatchIndex >= 0 {
		v.currentMatch = currentMatchIndex
	}
	if v.currentMatch >= len(v.matchIndices) {
		v.currentMatch = len(v.matchIndices) - 1
	}
}

func orderStateMatchIndices(snapshot orderStateSnapshot, uidToIndex map[string]int) ([]int, int) {
	matchIndices := make([]int, 0, len(snapshot.matchUIDs))
	currentMatchIndex := -1
	for _, uid := range snapshot.matchUIDs {
		idx, ok := uidToIndex[uid]
		if !ok {
			continue
		}
		if uid == snapshot.currentUID {
			currentMatchIndex = len(matchIndices)
		}
		matchIndices = append(matchIndices, idx)
	}
	return matchIndices, currentMatchIndex
}

// rebuildOrderPreservingState wraps rebuildOrder for callers that reorder nodes
// but want selection and filter match state to follow the same nodes afterward.
func (v *TreeView) rebuildOrderPreservingState() {
	snapshot := v.snapshotOrderState()
	v.rebuildOrder()
	v.restoreOrderState(snapshot)
}

// SetSort applies a sort configuration to the tree view, re-sorting all sibling groups.
func (v *TreeView) SetSort(config model.SortConfig) {
	v.sortConfig = &config
	// Skip sorting if no nodes have been loaded into the tree view
	if len(v.roots) == 0 {
		return
	}
	v.sortNodeChildren(v.roots)
	for _, node := range v.nodesByUID {
		if len(node.children) > 0 {
			v.sortNodeChildren(node.children)
		}
	}
	v.rebuildOrderPreservingState()
}

// statusStyle returns a lipgloss style for the given status using theme colors
func (v *TreeView) statusStyle(s string) lipgloss.Style {
	switch strings.ToLower(s) {
	case "healthy", "running", "synced":
		return lipgloss.NewStyle().Foreground(v.palette.Success)
	case "progressing", "pending":
		return lipgloss.NewStyle().Foreground(v.palette.Progress)
	case "degraded", "error", "crashloop", "outofsync":
		return lipgloss.NewStyle().Foreground(v.palette.Danger)
	default:
		return lipgloss.NewStyle().Foreground(v.palette.Unknown)
	}
}

// NewTreeView creates a new tree view instance
func NewTreeView(width, height int) *TreeView {
	tv := &TreeView{
		width:        width,
		height:       height,
		nodesByUID:   make(map[string]*treeNode),
		nodesByApp:   make(map[string][]string),
		rootByApp:    make(map[string]*treeNode),
		expanded:     make(map[string]bool),
		selIdx:       0,
		appMeta:      make(map[string]struct{ health, sync string }),
		palette:      theme.Default(), // Start with default theme
		selectedUIDs: make(map[string]bool),
		now:          time.Now,
	}
	tv.Model = tv // self
	return tv
}

// Init implements tea.Model; no async startup required
func (v *TreeView) Init() tea.Cmd { return nil }

// ApplyTheme updates the tree view's color palette
func (v *TreeView) ApplyTheme(palette theme.Palette) {
	v.palette = palette
}

// SetData converts api.ResourceTree to internal nodes and builds adjacency
func (v *TreeView) SetData(tree *api.ResourceTree) {
	// Legacy single-app path: reset state and insert once under v.appName
	v.nodesByUID = make(map[string]*treeNode)
	v.nodesByApp = make(map[string][]string)
	v.rootByApp = make(map[string]*treeNode)
	v.roots = nil
	v.expanded = make(map[string]bool)
	v.order = nil
	v.selIdx = 0
	v.SelectedUID = ""
	v.UpsertAppTree(v.appName, tree)
}

// UpsertAppTree replaces/adds a single application's tree under a synthetic root
func (v *TreeView) UpsertAppTree(appName string, tree *api.ResourceTree) {
	v.removeUpsertApp(appName)
	up := v.buildUpsertNodes(appName, tree)
	up.linkUpsertParents(tree)
	roots := v.filterUpsertRoots(appName, up.collectUpsertRoots())
	v.sortUpsertNodes(up, roots)
	v.addUpsertRoot(up, roots)
	v.expandUpsertKeys(up.appKeys)
	v.sortUpsertRootsByAppName()
	v.rebuildOrder()
}

type upsertApp struct {
	appName    string
	nodesLocal map[string]*treeNode
	appKeys    []string
}

func (v *TreeView) removeUpsertApp(appName string) {
	if keys, ok := v.nodesByApp[appName]; ok {
		for _, k := range keys {
			delete(v.nodesByUID, k)
			delete(v.expanded, k)
		}
		delete(v.nodesByApp, appName)
	}
	if oldRoot, ok := v.rootByApp[appName]; ok {
		v.removeUpsertRoot(oldRoot)
		delete(v.rootByApp, appName)
	}
}

func (v *TreeView) removeUpsertRoot(oldRoot *treeNode) {
	idx := -1
	for i, r := range v.roots {
		if r == oldRoot {
			idx = i
			break
		}
	}
	if idx >= 0 {
		v.roots = append(v.roots[:idx], v.roots[idx+1:]...)
	}
}

func (v *TreeView) buildUpsertNodes(appName string, tree *api.ResourceTree) *upsertApp {
	up := &upsertApp{appName: appName, nodesLocal: make(map[string]*treeNode), appKeys: make([]string, 0, len(tree.Nodes)+1)}
	for _, n := range tree.Nodes {
		key := treeKey(appName, n.UID)
		tn := upsertTreeNode(key, n)
		v.nodesByUID[key] = tn
		up.nodesLocal[key] = tn
		up.appKeys = append(up.appKeys, key)
	}
	return up
}

func treeKey(appName, uid string) string {
	// Key scoping to avoid collisions across apps
	return appName + "::" + uid
}

func upsertTreeNode(key string, n api.ResourceNode) *treeNode {
	ns := ""
	if n.Namespace != nil {
		ns = *n.Namespace
	}
	health, healthMsg := upsertNodeHealth(n.Health)
	createdAt := time.Time{}
	if n.CreatedAt != nil {
		createdAt = *n.CreatedAt
	}
	return &treeNode{uid: key, group: n.Group, version: n.Version, kind: n.Kind, name: n.Name, status: n.Status, health: health, healthMsg: healthMsg, createdAt: createdAt, namespace: ns}
}

func upsertNodeHealth(h *api.ResourceHealth) (string, string) {
	health := ""
	healthMsg := ""
	if h == nil {
		return health, healthMsg
	}
	if h.Status != nil {
		health = *h.Status
	}
	if h.Message != nil {
		healthMsg = *h.Message
	}
	return health, healthMsg
}

func (up *upsertApp) linkUpsertParents(tree *api.ResourceTree) {
	for _, n := range tree.Nodes {
		ckey := treeKey(up.appName, n.UID)
		child := up.nodesLocal[ckey]
		if child == nil {
			continue
		}
		up.linkUpsertChild(child, n.ParentRefs)
	}
}

func (up *upsertApp) linkUpsertChild(child *treeNode, parentRefs []api.ResourceRef) {
	for _, pref := range parentRefs {
		pkey := treeKey(up.appName, pref.UID)
		if p, ok := up.nodesLocal[pkey]; ok {
			child.parent = p
			p.children = append(p.children, child)
		}
	}
}

func (up *upsertApp) collectUpsertRoots() []*treeNode {
	tempRoots := make([]*treeNode, 0)
	for _, node := range up.nodesLocal {
		if node.parent == nil {
			tempRoots = append(tempRoots, node)
		}
	}
	return tempRoots
}

func (v *TreeView) filterUpsertRoots(appName string, tempRoots []*treeNode) []*treeNode {
	// Filter out Application nodes that would duplicate the synthetic root.
	// ArgoCD's resource tree stream sometimes includes the Application CR itself.
	// Promote any children of the filtered node to roots.
	filtered := make([]*treeNode, 0, len(tempRoots))
	for _, node := range tempRoots {
		if node.kind == "Application" && node.name == appName {
			filtered = v.dropUpsertAppCR(node, filtered)
			continue
		}
		filtered = append(filtered, node)
	}
	return filtered
}

func (v *TreeView) dropUpsertAppCR(node *treeNode, filtered []*treeNode) []*treeNode {
	for _, child := range node.children {
		child.parent = nil
		filtered = append(filtered, child)
	}
	delete(v.nodesByUID, node.uid)
	return filtered
}

func (v *TreeView) sortUpsertNodes(up *upsertApp, roots []*treeNode) {
	v.sortNodeChildren(roots)
	for _, n := range up.nodesLocal {
		if len(n.children) > 0 {
			v.sortNodeChildren(n.children)
		}
	}
}

func (v *TreeView) addUpsertRoot(up *upsertApp, roots []*treeNode) {
	meta := v.appMeta[up.appName]
	rootKey := treeKey(up.appName, "__app_root__")
	root := &treeNode{uid: rootKey, kind: "Application", name: up.appName, status: meta.sync, health: meta.health}
	for _, r := range roots {
		r.parent = root
		root.children = append(root.children, r)
	}
	v.nodesByUID[rootKey] = root
	v.rootByApp[up.appName] = root
	v.roots = append(v.roots, root)
	up.appKeys = append(up.appKeys, rootKey)
	v.nodesByApp[up.appName] = up.appKeys
}

func (v *TreeView) expandUpsertKeys(appKeys []string) {
	for _, k := range appKeys {
		v.expanded[k] = true
	}
}

func (v *TreeView) sortUpsertRootsByAppName() {
	sort.SliceStable(v.roots, func(i, j int) bool { return v.roots[i].name < v.roots[j].name })
}

// SetResourceStatuses updates sync and health status for nodes matching the given resources.
// Resources are matched by (group, kind, namespace, name).
func (v *TreeView) SetResourceStatuses(appName string, resources []api.ResourceStatus) {
	v.applyResourceStatuses(appName, newResourceStatusLookup(resources))
	v.rebuildMatches()
	v.resortByResourceStatus(appName)
}

type resourceStatusLookup struct {
	statusByKey map[string]string
	healthByKey map[string]string
}

func newResourceStatusLookup(resources []api.ResourceStatus) resourceStatusLookup {
	lookup := resourceStatusLookup{statusByKey: make(map[string]string), healthByKey: make(map[string]string)}
	for _, r := range resources {
		key := fmt.Sprintf("%s/%s/%s/%s", r.Group, r.Kind, r.Namespace, r.Name)
		lookup.statusByKey[key] = r.Status
		if r.Health != nil && r.Health.Status != nil {
			lookup.healthByKey[key] = *r.Health.Status
		}
	}
	return lookup
}

func (v *TreeView) applyResourceStatuses(appName string, lookup resourceStatusLookup) {
	keys, ok := v.nodesByApp[appName]
	if !ok {
		return
	}
	for _, nodeKey := range keys {
		if node, ok := v.nodesByUID[nodeKey]; ok {
			lookup.applyResourceStatus(node)
		}
	}
}

func (lookup resourceStatusLookup) applyResourceStatus(node *treeNode) {
	lookupKey := fmt.Sprintf("%s/%s/%s/%s", node.group, node.kind, node.namespace, node.name)
	if status, found := lookup.statusByKey[lookupKey]; found {
		node.status = status
	}
	if health, found := lookup.healthByKey[lookupKey]; found {
		node.health = health
	}
}

func (v *TreeView) resortByResourceStatus(appName string) {
	if v.sortConfig != nil && (v.sortConfig.Field == model.SortFieldSync || v.sortConfig.Field == model.SortFieldHealth) {
		// Skip if this app has no nodes in the tree view (e.g. SSE event for a
		// sibling app in an app-of-apps setup that isn't displayed here).
		if _, ok := v.nodesByApp[appName]; ok {
			v.SetSort(*v.sortConfig)
		}
	}
}

func (v *TreeView) rebuildOrder() {
	v.order = v.order[:0]
	var walk func(n *treeNode, depth int)
	walk = func(n *treeNode, depth int) {
		v.order = append(v.order, n)
		if v.expanded[n.uid] {
			for _, c := range n.children {
				walk(c, depth+1)
			}
		}
	}
	for _, r := range v.roots {
		walk(r, 0)
	}
	// Clamp selection
	if v.selIdx >= len(v.order) {
		v.selIdx = max(0, len(v.order)-1)
	}
	if v.selIdx >= 0 && v.selIdx < len(v.order) {
		v.SelectedUID = v.order[v.selIdx].uid
	} else {
		v.SelectedUID = ""
	}
}

func (v *TreeView) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case tea.KeyMsg:
		v.handleTreeKey(m.String())
	case tea.WindowSizeMsg:
		v.width = m.Width
		v.height = m.Height
	}
	return v, nil
}

func (v *TreeView) handleTreeKey(key string) {
	switch key {
	case "up", "k":
		v.treeKeyUp()
	case "down", "j":
		v.treeKeyDown()
	case "left", "h":
		v.treeKeyLeft()
	case "right", "l":
		v.treeKeyRight()
	}
	if v.selIdx >= 0 && v.selIdx < len(v.order) {
		v.SelectedUID = v.order[v.selIdx].uid
	}
}

func (v *TreeView) treeKeyUp() {
	if v.selIdx > 0 {
		v.selIdx--
	}
}

func (v *TreeView) treeKeyDown() {
	if v.selIdx < len(v.order)-1 {
		v.selIdx++
	}
}

func (v *TreeView) treeKeyLeft() {
	if v.selIdx < 0 || v.selIdx >= len(v.order) {
		return
	}
	cur := v.order[v.selIdx]
	if v.expanded[cur.uid] && len(cur.children) > 0 {
		v.treeKeyCollapse(cur)
	} else if cur.parent != nil {
		v.treeKeyToParent(cur)
	}
}

func (v *TreeView) treeKeyCollapse(cur *treeNode) {
	v.expanded[cur.uid] = false
	v.rebuildOrder()
}

func (v *TreeView) treeKeyToParent(cur *treeNode) {
	pidx := v.indexOf(cur.parent)
	if pidx >= 0 {
		v.selIdx = pidx
	}
}

func (v *TreeView) treeKeyRight() {
	if v.selIdx < 0 || v.selIdx >= len(v.order) {
		return
	}
	cur := v.order[v.selIdx]
	if len(cur.children) > 0 {
		v.expanded[cur.uid] = true
		v.rebuildOrder()
	}
}

func (v *TreeView) indexOf(n *treeNode) int {
	for i, x := range v.order {
		if x == n {
			return i
		}
	}
	return -1
}

// Render returns the current string representation of the tree.
func (v *TreeView) Render() string {
	if len(v.order) == 0 {
		return "(no resources)"
	}
	var b strings.Builder
	for i, n := range v.order {
		if n.parent == nil && i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(v.renderTreeRow(i, n))
		if i < len(v.order)-1 {
			b.WriteString("\n")
		}
	}
	return b.String()
}

type treeRow struct {
	node     *treeNode
	lead     string
	match    bool
	selected bool
	cursor   bool
}

func (v *TreeView) renderTreeRow(i int, n *treeNode) string {
	row := treeRow{node: n, lead: treeRowPrefix(n) + v.treeRowDisclosure(n)}
	line := v.renderTreeRowPlain(row)
	row.match = v.filterQuery != "" && v.isMatchIndex(i)
	row.selected = v.selectedUIDs[n.uid]
	row.cursor = i == v.selIdx
	return v.highlightTreeRow(row, line)
}

func treeRowPrefix(n *treeNode) string {
	var prefixParts []string
	for _, anc := range treeRowAncestors(n) {
		if anc.parent == nil {
			continue
		}
		prefixParts = append(prefixParts, treeRowIndent(anc))
	}
	return strings.Join(prefixParts, "") + treeRowConnector(n)
}

func treeRowAncestors(n *treeNode) []*treeNode {
	stack := make([]*treeNode, 0)
	pp := n.parent
	for pp != nil {
		stack = append(stack, pp)
		pp = pp.parent
	}
	for l, r := 0, len(stack)-1; l < r; l, r = l+1, r-1 {
		stack[l], stack[r] = stack[r], stack[l]
	}
	return stack
}

func treeRowIndent(anc *treeNode) string {
	siblings := anc.parent.children
	last := len(siblings) > 0 && siblings[len(siblings)-1] == anc
	if last {
		return "    "
	}
	return "│   "
}

func treeRowConnector(n *treeNode) string {
	if n.parent == nil {
		return ""
	}
	siblings := n.parent.children
	if len(siblings) > 0 && siblings[len(siblings)-1] == n {
		return "└── "
	}
	return "├── "
}

func (v *TreeView) treeRowDisclosure(n *treeNode) string {
	if len(n.children) > 0 && !v.expanded[n.uid] {
		return "▸ "
	}
	return ""
}

func (v *TreeView) renderTreeRowPlain(row treeRow) string {
	n := row.node
	prefixStyled := lipgloss.NewStyle().Foreground(v.palette.Text).Render(row.lead)
	label := v.renderLabel(n)
	line := v.appendSyncSummary(prefixStyled+label, " ", n, nil)
	if len(n.children) > 0 && !v.expanded[n.uid] {
		hidden := countDescendants(n)
		if hidden > 0 {
			hint := lipgloss.NewStyle().Foreground(v.palette.Dim).Render(fmt.Sprintf(" (+%d)", hidden))
			line += hint
		}
	}
	return line
}

func (v *TreeView) highlightTreeRow(row treeRow, line string) string {
	if v.flashAll {
		return v.renderTreeRowFlash(row)
	}
	if v.desaturateMode {
		return v.renderTreeRowDesaturated(row, line)
	}
	return v.renderTreeRowNormal(row, line)
}

func (v *TreeView) renderTreeRowFlash(row treeRow) string {
	n := row.node
	name := treeRowDisplayName(n)
	flashBG := v.palette.Success
	bgStyle := lipgloss.NewStyle().Background(flashBG)
	ps := lipgloss.NewStyle().Foreground(v.palette.Text).Background(flashBG).Render(row.lead)
	ks := lipgloss.NewStyle().Foreground(v.palette.Text).Background(flashBG).Render(n.kind)
	ns := lipgloss.NewStyle().Foreground(v.palette.DarkBG).Background(flashBG).Render("[" + name + "]")
	st := v.renderStatusPartNeutralBG(n, flashBG)
	sp := bgStyle.Render(" ")
	line := v.appendSyncSummary(ps+ks+sp+ns+sp+st, sp, n, flashBG)
	return padRightWithBG(line, v.innerWidth(), flashBG)
}

func treeRowDisplayName(n *treeNode) string {
	name := n.name
	if n.namespace != "" {
		name = fmt.Sprintf("%s/%s", n.namespace, n.name)
	}
	return name
}

func (v *TreeView) renderTreeRowDesaturated(row treeRow, line string) string {
	if !row.selected {
		return line
	}
	n := row.node
	name := treeRowDisplayName(n)
	rowBG := v.palette.SelectedBG
	bgStyle := lipgloss.NewStyle().Background(rowBG)
	// Prefix rendered WITHOUT background (will be dimmed by desaturateANSI)
	ps := lipgloss.NewStyle().Foreground(v.palette.Text).Render(row.lead)
	// Only resource text (kind, name, status) gets background.
	// In desaturate mode the row's status uses the neutral
	// text color rather than status hues — otherwise the
	// green/red fg survives our outer per-segment preserve
	// logic (the bg keeps the segment, but the saturated fg
	// rides along) and "(Healthy)" / "(OutOfSync)" stay
	// brightly colored under a popup.
	ks := lipgloss.NewStyle().Foreground(v.palette.Text).Background(rowBG).Render(n.kind)
	ns := lipgloss.NewStyle().Foreground(v.palette.DarkBG).Background(rowBG).Render("[" + name + "]")
	st := v.renderStatusPartNeutralBG(n, rowBG)
	sp := bgStyle.Render(" ")
	line = v.appendSyncSummary(ps+ks+sp+ns+sp+st, sp, n, rowBG)
	// NO padRightWithBG - don't extend highlight to full width
	return line
}

func (v *TreeView) renderTreeRowNormal(row treeRow, line string) string {
	if row.cursor || row.selected {
		return v.renderTreeRowCursor(row)
	}
	if row.match {
		return v.renderTreeRowMatch(row)
	}
	return line
}

func (v *TreeView) renderTreeRowCursor(row treeRow) string {
	n := row.node
	name := treeRowDisplayName(n)
	rowBG := v.treeRowCursorBG(row)
	bgStyle := lipgloss.NewStyle().Background(rowBG)
	ps := lipgloss.NewStyle().Foreground(v.palette.Text).Background(rowBG).Render(row.lead)
	ks := lipgloss.NewStyle().Foreground(v.palette.Text).Background(rowBG).Render(n.kind)
	ns := lipgloss.NewStyle().Foreground(v.palette.DarkBG).Background(rowBG).Render("[" + name + "]")
	// Use the inverted/neutral fg for status too. The
	// natural status hue (e.g. yellow for Suspended) can
	// blend into rowBG and make the text disappear when
	// the row is hovered/selected.
	st := v.renderStatusPartNeutralBG(n, rowBG)
	sp := bgStyle.Render(" ")
	line := v.appendSyncSummary(ps+ks+sp+ns+sp+st, sp, n, rowBG)
	return padRightWithBG(line, v.innerWidth(), rowBG)
}

func (v *TreeView) treeRowCursorBG(row treeRow) color.Color {
	if row.cursor && row.selected {
		// Cursor on selected: distinct color to show both states
		return v.palette.CursorSelectedBG
	}
	if row.match {
		return v.palette.Info
	}
	return v.palette.SelectedBG
}

func (v *TreeView) renderTreeRowMatch(row treeRow) string {
	n := row.node
	name := treeRowDisplayName(n)
	matchBG := v.palette.Warning
	bgStyle := lipgloss.NewStyle().Background(matchBG)
	ps := lipgloss.NewStyle().Foreground(v.palette.Text).Background(matchBG).Render(row.lead)
	ks := lipgloss.NewStyle().Foreground(v.palette.DarkBG).Background(matchBG).Render(n.kind)
	ns := lipgloss.NewStyle().Foreground(v.palette.DarkBG).Background(matchBG).Render("[" + name + "]")
	st := v.renderStatusPartNeutralBG(n, matchBG)
	sp := bgStyle.Render(" ")
	line := v.appendSyncSummary(ps+ks+sp+ns+sp+st, sp, n, matchBG)
	return padRightWithBG(line, v.innerWidth(), matchBG)
}

func (v *TreeView) View() tea.View {
	return tea.NewView(v.Render())
}

func (v *TreeView) renderLabel(n *treeNode) string {
	name := n.name
	if n.namespace != "" {
		name = fmt.Sprintf("%s/%s", n.namespace, n.name)
	}
	st := v.renderStatusPart(n)
	// Only the bracketed name should be gray/dim
	nameStyled := lipgloss.NewStyle().Foreground(v.palette.Dim).Render("[" + name + "]")
	kindStyled := lipgloss.NewStyle().Foreground(v.palette.Text).Render(n.kind)
	return fmt.Sprintf("%s %s %s", kindStyled, nameStyled, st)
}

// renderStatusPart returns styled status string showing health and/or sync status
func (v *TreeView) renderStatusPart(n *treeNode) string {
	health := n.health
	sync := n.status

	// Both present and different: show both
	if health != "" && sync != "" && !strings.EqualFold(health, sync) {
		healthStyled := v.statusStyle(health).Render(health)
		syncStyled := v.statusStyle(sync).Render(sync)
		return fmt.Sprintf("(%s, %s)", healthStyled, syncStyled)
	}
	// Only health present (or both same)
	if health != "" {
		return v.statusStyle(health).Render(fmt.Sprintf("(%s)", health))
	}
	// Only sync present
	if sync != "" {
		return v.statusStyle(sync).Render(fmt.Sprintf("(%s)", sync))
	}
	return ""
}

// renderStatusPartNeutralBG renders the status with a contrasting,
// non-status-hue foreground over the given background. Used when the
// row already conveys highlight via bg — keeping the status fg in its
// natural green/red/yellow either makes the text unreadable against
// the highlight bg, or (under a desaturating modal overlay) leaves a
// saturated patch that survives outer dimming. Mirrors the contrast
// treatment used for the "[name]" portion of selected rows.
func (v *TreeView) renderStatusPartNeutralBG(n *treeNode, bg color.Color) string {
	health := n.health
	sync := n.status

	textStyle := lipgloss.NewStyle().Foreground(v.palette.DarkBG).Background(bg)

	if health != "" && sync != "" && !strings.EqualFold(health, sync) {
		return textStyle.Render(fmt.Sprintf("(%s, %s)", health, sync))
	}
	if health != "" {
		return textStyle.Render(fmt.Sprintf("(%s)", health))
	}
	if sync != "" {
		return textStyle.Render(fmt.Sprintf("(%s)", sync))
	}
	return ""
}

func (v *TreeView) innerWidth() int {
	return v.width
}

func (v *TreeView) SetSize(width, height int) {
	v.width, v.height = width, height
}

// SetDesaturateMode enables or disables desaturate mode.
// When enabled, only selected items are highlighted (not the cursor),
// and highlights are scoped to just the resource text (not tree prefixes or padding).
func (v *TreeView) SetDesaturateMode(enabled bool) {
	v.desaturateMode = enabled
}

// SetFlashAll enables or disables flash mode.
// When enabled, all rows are highlighted with success color (refresh feedback).
func (v *TreeView) SetFlashAll(enabled bool) {
	v.flashAll = enabled
}

// Expose selected index for integration (optional)
func (v *TreeView) SelectedIndex() int { return v.selIdx }

// SetSelectedIndex sets the selected index directly with bounds checking.
// This is useful for external navigation (e.g., PageUp/PageDown from a ListNavigator).
func (v *TreeView) SetSelectedIndex(idx int) {
	if idx < 0 {
		idx = 0
	}
	if len(v.order) > 0 && idx >= len(v.order) {
		idx = len(v.order) - 1
	}
	v.selIdx = idx
	if v.selIdx >= 0 && v.selIdx < len(v.order) {
		v.SelectedUID = v.order[v.selIdx].uid
	}
}

// VisibleCount returns the number of currently visible nodes in DFS order.
func (v *TreeView) VisibleCount() int { return len(v.order) }

// SelectedLineIndex returns the index of the selected line in the rendered
// output, accounting for the blank separator lines inserted between app
// roots in View().
func (v *TreeView) SelectedLineIndex() int {
	if v.selIdx <= 0 || v.selIdx >= len(v.order) {
		if v.selIdx < 0 {
			return 0
		}
		return min(v.selIdx, max(0, len(v.order)-1))
	}
	extras := 0
	for i := 1; i <= v.selIdx && i < len(v.order); i++ {
		if v.order[i].parent == nil {
			extras++ // blank separator before this root
		}
	}
	return v.selIdx + extras
}

// VisibleLineCount returns the number of lines produced by View(): visible
// nodes plus blank separators (roots-1).
func (v *TreeView) VisibleLineCount() int {
	roots := 0
	for _, n := range v.order {
		if n.parent == nil {
			roots++
		}
	}
	if roots > 0 {
		roots--
	}
	return len(v.order) + roots
}

func padRightWithBG(s string, width int, bg color.Color) string {
	w := lipgloss.Width(s)
	if w >= width {
		return s
	}
	padding := lipgloss.NewStyle().Background(bg).Render(strings.Repeat(" ", width-w))
	return s + padding
}

// SetClock overrides the time source used for relative timestamps (tests).
func (v *TreeView) SetClock(now func() time.Time) {
	v.now = now
}

// SetAppNamespace records the Argo CD namespace the named app root was
// loaded from.
func (v *TreeView) SetAppNamespace(appName, appNamespace string) {
	if v.appNamespaces == nil {
		v.appNamespaces = make(map[string]string)
	}
	v.appNamespaces[appName] = appNamespace
}

// AppNamespace returns the Argo CD namespace the named app root was loaded
// from, and false when the tree has not loaded that app.
func (v *TreeView) AppNamespace(appName string) (string, bool) {
	ns, ok := v.appNamespaces[appName]
	return ns, ok
}

// SetAppSyncSummary sets (or clears, with nil) the last-sync-operation
// summary rendered as a one-line annotation under the app's root row.
func (v *TreeView) SetAppSyncSummary(appName string, summary *model.SyncOpSummary) {
	if v.syncSummaries == nil {
		v.syncSummaries = make(map[string]*model.SyncOpSummary)
	}
	if summary == nil {
		delete(v.syncSummaries, appName)
		return
	}
	v.syncSummaries[appName] = summary
}

// phaseGlyph maps an operation phase to its status glyph and color.
func (v *TreeView) phaseGlyph(phase string) (string, color.Color) {
	switch phase {
	case "Failed", "Error", "Terminating":
		return "✖", v.palette.Danger
	case "Running":
		return "◌", v.palette.Progress
	default: // Succeeded
		return "✔", v.palette.Success
	}
}

// appendSyncSummary adds the last-operation summary to an application root row.
func (v *TreeView) appendSyncSummary(line, sep string, n *treeNode, bg color.Color) string {
	if seg := v.compactSyncSummary(n, bg); seg != "" {
		line += sep + seg
	}
	return line
}

// compactSyncSummary is the root row's inline last-operation segment:
// "· ✖ sync failed 2m ago". Empty for non-roots and for apps without a
// summary. A non-nil bg renders it over a highlighted row's background;
// the details (revision, initiator) live in the events pane.
func (v *TreeView) compactSyncSummary(n *treeNode, bg color.Color) string {
	if n.parent != nil {
		return ""
	}
	s := v.syncSummaries[n.name]
	if s == nil {
		return ""
	}

	glyph, glyphColor := v.phaseGlyph(s.Phase)
	text := v.syncSummaryText(s)

	if bg != nil {
		return lipgloss.NewStyle().Foreground(v.palette.DarkBG).Background(bg).
			Render("· " + glyph + " " + text)
	}
	dim := lipgloss.NewStyle().Foreground(v.palette.Dim)
	return dim.Render("· ") +
		lipgloss.NewStyle().Foreground(glyphColor).Render(glyph) +
		dim.Render(" "+text)
}

func (v *TreeView) syncSummaryText(s *model.SyncOpSummary) string {
	text := syncSummaryPhaseText(s.Phase)
	if s.Phase != "Running" {
		at := s.FinishedAt
		if at.IsZero() {
			at = s.StartedAt
		}
		text += " " + humantime.Ago(at, v.now())
	}
	return text
}

func syncSummaryPhaseText(phase string) string {
	switch phase {
	case "Succeeded":
		return "synced"
	case "Failed", "Error":
		return "sync failed"
	case "Running":
		return "syncing"
	default:
		return "sync " + strings.ToLower(phase)
	}
}

// SetAppMeta sets the application metadata used for the synthetic top-level node
func (v *TreeView) SetAppMeta(name, health, sync string) {
	if v.appMeta == nil {
		v.appMeta = make(map[string]struct{ health, sync string })
	}
	v.appMeta[name] = struct{ health, sync string }{health: health, sync: sync}
	// Keep legacy fields for single-app compatibility
	v.appName = name
	v.appHealth = health
	v.appSync = sync
}

// countDescendants returns the number of nodes under n (deep)
func countDescendants(n *treeNode) int {
	if n == nil || len(n.children) == 0 {
		return 0
	}
	total := 0
	for _, c := range n.children {
		total++
		total += countDescendants(c)
	}
	return total
}

// SetFilter sets the filter query and rebuilds match indices
func (v *TreeView) SetFilter(query string) {
	v.filterQuery = strings.TrimSpace(query)
	v.rebuildMatches()
}

// ClearFilter clears the filter state
func (v *TreeView) ClearFilter() {
	v.filterQuery = ""
	v.matchIndices = nil
	v.currentMatch = 0
}

// GetFilter returns the current filter query
func (v *TreeView) GetFilter() string {
	return v.filterQuery
}

// MatchCount returns the number of matching nodes
func (v *TreeView) MatchCount() int {
	return len(v.matchIndices)
}

// CurrentMatchIndex returns the 1-based index of the current match (for display)
func (v *TreeView) CurrentMatchIndex() int {
	if len(v.matchIndices) == 0 {
		return 0
	}
	return v.currentMatch + 1
}

// NextMatch moves to the next matching node and returns true if moved
func (v *TreeView) NextMatch() bool {
	if len(v.matchIndices) == 0 {
		return false
	}
	v.currentMatch = (v.currentMatch + 1) % len(v.matchIndices)
	v.selIdx = v.matchIndices[v.currentMatch]
	if v.selIdx >= 0 && v.selIdx < len(v.order) {
		v.SelectedUID = v.order[v.selIdx].uid
	}
	return true
}

// PrevMatch moves to the previous matching node and returns true if moved
func (v *TreeView) PrevMatch() bool {
	if len(v.matchIndices) == 0 {
		return false
	}
	v.currentMatch--
	if v.currentMatch < 0 {
		v.currentMatch = len(v.matchIndices) - 1
	}
	v.selIdx = v.matchIndices[v.currentMatch]
	if v.selIdx >= 0 && v.selIdx < len(v.order) {
		v.SelectedUID = v.order[v.selIdx].uid
	}
	return true
}

// JumpToFirstMatch moves to the first match if any exist
func (v *TreeView) JumpToFirstMatch() bool {
	if len(v.matchIndices) == 0 {
		return false
	}
	v.currentMatch = 0
	v.selIdx = v.matchIndices[0]
	if v.selIdx >= 0 && v.selIdx < len(v.order) {
		v.SelectedUID = v.order[v.selIdx].uid
	}
	return true
}

// rebuildMatches scans the order slice and finds indices of matching nodes
func (v *TreeView) rebuildMatches() {
	v.matchIndices = nil
	if v.filterQuery == "" {
		v.currentMatch = 0
		return
	}
	query := strings.ToLower(v.filterQuery)
	for i, node := range v.order {
		if v.nodeMatchesQuery(node, query) {
			v.matchIndices = append(v.matchIndices, i)
		}
	}
	// Reset current match position
	v.currentMatch = 0
}

// nodeMatchesQuery checks if a node matches the search query (case-insensitive)
func (v *TreeView) nodeMatchesQuery(n *treeNode, query string) bool {
	// Match against kind, name, namespace, status, health
	if strings.Contains(strings.ToLower(n.kind), query) {
		return true
	}
	if strings.Contains(strings.ToLower(n.name), query) {
		return true
	}
	if strings.Contains(strings.ToLower(n.namespace), query) {
		return true
	}
	if strings.Contains(strings.ToLower(n.status), query) {
		return true
	}
	if strings.Contains(strings.ToLower(n.health), query) {
		return true
	}
	return false
}

// isMatchIndex checks if the given index is in the matchIndices slice
func (v *TreeView) isMatchIndex(idx int) bool {
	for _, mi := range v.matchIndices {
		if mi == idx {
			return true
		}
	}
	return false
}

// SelectedResource returns the group, kind, namespace, and name of the currently selected resource.
// Returns ok=false if no resource is selected or the selection is invalid.
func (v *TreeView) SelectedResource() (group, kind, namespace, name string, ok bool) {
	if v.selIdx < 0 || v.selIdx >= len(v.order) {
		return "", "", "", "", false
	}
	node := v.order[v.selIdx]
	if node == nil {
		return "", "", "", "", false
	}
	return node.group, node.kind, node.namespace, node.name, true
}

// SelectedResourceDetail returns the full selection details of the cursor
// row. ok is false when the cursor is not on a real Kubernetes resource
// (e.g. the synthetic application root).
func (v *TreeView) SelectedResourceDetail() (ResourceSelection, bool) {
	if v.selIdx < 0 || v.selIdx >= len(v.order) {
		return ResourceSelection{}, false
	}
	node := v.order[v.selIdx]
	if node == nil || strings.HasSuffix(node.uid, "::__app_root__") {
		return ResourceSelection{}, false
	}
	appName := v.appName
	uid := node.uid
	if idx := strings.Index(node.uid, "::"); idx > 0 {
		appName = node.uid[:idx]
		uid = node.uid[idx+2:]
	}
	return ResourceSelection{
		AppName:       appName,
		Group:         node.group,
		Version:       node.version,
		Kind:          node.kind,
		Namespace:     node.namespace,
		Name:          node.name,
		UID:           uid,
		Status:        node.status,
		Health:        node.health,
		HealthMessage: node.healthMsg,
		CreatedAt:     node.createdAt,
	}, true
}

// GetAppName returns the name of the application being displayed.
func (v *TreeView) GetAppName() string {
	return v.appName
}

// IsSelectedSyntheticRoot returns true if the currently selected node is a synthetic
// Application root node (i.e., represents the app being viewed, not a child Application CR).
func (v *TreeView) IsSelectedSyntheticRoot() bool {
	if v.selIdx < 0 || v.selIdx >= len(v.order) {
		return false
	}
	node := v.order[v.selIdx]
	return node != nil && strings.HasSuffix(node.uid, "::__app_root__")
}

// SelectedNodeApp returns the app name that owns the currently selected node.
// The app name is encoded as the prefix before "::" in the node UID.
func (v *TreeView) SelectedNodeApp() string {
	if v.selIdx < 0 || v.selIdx >= len(v.order) {
		return v.appName
	}
	node := v.order[v.selIdx]
	if node == nil {
		return v.appName
	}
	if idx := strings.Index(node.uid, "::"); idx >= 0 {
		return node.uid[:idx]
	}
	return v.appName
}

// ToggleSelection toggles selection for the current resource.
// Application nodes and Missing resources cannot be selected.
// Returns true if selection was toggled, false if the resource cannot be selected.
func (v *TreeView) ToggleSelection() bool {
	if v.selIdx < 0 || v.selIdx >= len(v.order) {
		return false
	}
	node := v.order[v.selIdx]
	// Don't allow selecting synthetic Application root nodes
	if node.kind == "Application" {
		return false
	}
	// Don't allow selecting Missing resources (already deleted)
	if v.nodeIsMissing(node) {
		return false
	}
	if v.selectedUIDs == nil {
		v.selectedUIDs = make(map[string]bool)
	}
	if v.selectedUIDs[node.uid] {
		delete(v.selectedUIDs, node.uid)
	} else {
		v.selectedUIDs[node.uid] = true
	}
	return true
}

// CurrentResourceIsMissing returns true if the current resource has "Missing" status or health.
func (v *TreeView) CurrentResourceIsMissing() bool {
	if v.selIdx < 0 || v.selIdx >= len(v.order) {
		return false
	}
	return v.nodeIsMissing(v.order[v.selIdx])
}

// nodeIsMissing checks if a node has Missing status or health (case-insensitive, with whitespace trimming)
func (v *TreeView) nodeIsMissing(node *treeNode) bool {
	if node == nil {
		return false
	}
	status := strings.TrimSpace(strings.ToLower(node.status))
	health := strings.TrimSpace(strings.ToLower(node.health))
	return status == "missing" || health == "missing"
}

// GetSelectedResources returns all selected resources.
// If no resources are explicitly selected, returns the current resource (if not an Application).
func (v *TreeView) GetSelectedResources() []ResourceSelection {
	if len(v.selectedUIDs) > 0 {
		return v.explicitSelectedResources()
	}
	return v.cursorSelectedResource()
}

func (v *TreeView) explicitSelectedResources() []ResourceSelection {
	var result []ResourceSelection
	for uid := range v.selectedUIDs {
		if node, ok := v.nodesByUID[uid]; ok {
			result = append(result, v.selectedResourceOf(uid, node))
		}
	}
	return result
}

func (v *TreeView) cursorSelectedResource() []ResourceSelection {
	var result []ResourceSelection
	if v.selIdx < 0 || v.selIdx >= len(v.order) {
		return result
	}
	node := v.order[v.selIdx]
	if node.kind != "Application" {
		result = append(result, v.selectedResourceOf(node.uid, node))
	}
	return result
}

func (v *TreeView) selectedResourceOf(uid string, node *treeNode) ResourceSelection {
	// Extract app name from uid (format: "appName::uid")
	appName := v.appName
	if idx := strings.Index(uid, "::"); idx > 0 {
		appName = uid[:idx]
	}
	return ResourceSelection{
		AppName:   appName,
		Group:     node.group,
		Version:   node.version,
		Kind:      node.kind,
		Namespace: node.namespace,
		Name:      node.name,
		Status:    node.status,
		Health:    node.health,
	}
}

// ClearSelection clears all resource selections.
func (v *TreeView) ClearSelection() {
	v.selectedUIDs = make(map[string]bool)
}

// HasSelection returns true if any resources are explicitly selected.
func (v *TreeView) HasSelection() bool {
	return len(v.selectedUIDs) > 0
}

// SelectionCount returns the number of explicitly selected resources.
func (v *TreeView) SelectionCount() int {
	return len(v.selectedUIDs)
}

// IsSelected returns true if the resource at the given index is selected.
func (v *TreeView) IsSelected(idx int) bool {
	if idx < 0 || idx >= len(v.order) {
		return false
	}
	return v.selectedUIDs[v.order[idx].uid]
}
