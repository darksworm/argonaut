package treeview

import (
	"fmt"
	"image/color"
	"maps"
	"slices"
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

type TreeView struct {
	Model       tea.Model
	SelectedUID string

	width  int
	height int

	nodesByUID map[string]*treeNode
	nodesByApp map[string][]string
	rootByApp  map[string]*treeNode
	roots      []*treeNode
	expanded   map[string]bool
	order      []*treeNode
	selIdx     int

	appName   string
	appHealth string
	appSync   string
	appMeta   map[string]struct{ health, sync string }

	palette theme.Palette

	filterQuery  string
	matchIndices []int
	currentMatch int

	selectedUIDs map[string]bool

	desaturateMode bool

	flashAll bool

	sortConfig *model.SortConfig

	syncSummaries map[string]*model.SyncOpSummary
	appNamespaces map[string]string
	now           func() time.Time
}

type ResourceSelection struct {
	AppName       string
	Group         string
	Version       string
	Kind          string
	Namespace     string
	Name          string
	UID           string
	Status        string
	Health        string
	HealthMessage string
	CreatedAt     time.Time
}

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

func (n *treeNode) SortKey() model.SortKey {
	return model.SortKey{Health: n.health, Sync: n.status, Kind: n.kind, Name: n.name}
}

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

func (v *TreeView) rebuildOrderPreservingState() {
	snapshot := v.snapshotOrderState()
	v.rebuildOrder()
	v.restoreOrderState(snapshot)
}

func (v *TreeView) SetSort(config model.SortConfig) {
	v.sortConfig = &config
	if len(v.roots) == 0 {
		return
	}
	rowsBefore, cursor := v.shownRows(), v.selIdx
	v.sortNodeChildren(v.roots)
	for _, node := range v.nodesByUID {
		if len(node.children) > 0 {
			v.sortNodeChildren(node.children)
		}
	}
	v.rebuildOrderPreservingState()
	v.putCursorBack(rowsBefore, cursor)
}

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
		palette:      theme.Default(),
		selectedUIDs: make(map[string]bool),
		now:          time.Now,
	}
	tv.Model = tv
	return tv
}

func (v *TreeView) Init() tea.Cmd { return nil }

func (v *TreeView) ApplyTheme(palette theme.Palette) {
	v.palette = palette
}

func (v *TreeView) SetData(tree *api.ResourceTree) {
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

func (v *TreeView) UpsertAppTree(appName string, tree *api.ResourceTree) {
	rowsBefore, cursor := v.shownRows(), v.selIdx
	_, wasShown := v.rootByApp[appName]
	cursorStaysOnTop := v.selIdx <= 0 && !wasShown
	v.removeUpsertApp(appName)
	up := v.buildUpsertNodes(appName, tree)
	up.linkUpsertParents(tree)
	roots := v.filterUpsertRoots(appName, up.collectUpsertRoots())
	v.sortUpsertNodes(up, roots)
	v.addUpsertRoot(up, roots)
	v.expandUpsertKeys(up.appKeys)
	v.sortUpsertRootsByAppName()
	v.rebuildOrder()
	if !cursorStaysOnTop {
		v.putCursorBack(rowsBefore, cursor)
	}
	v.dropMarksOfGoneResources()
}

type shownRow struct{ uid, path string }

func (v *TreeView) shownRows() []shownRow {
	rows := make([]shownRow, 0, len(v.order))
	v.walkShownRows(func(n *treeNode, path string) {
		rows = append(rows, shownRow{uid: n.uid, path: path})
	})
	return rows
}

func (v *TreeView) putCursorBack(rowsBefore []shownRow, cursor int) {
	rowsNow := v.shownRows()
	for row := min(cursor, len(rowsBefore)-1); row >= 0; row-- {
		idx, stillShown := rowNowOf(rowsBefore[row], rowsBefore, rowsNow)
		if !stillShown {
			continue
		}
		if row < cursor {
			idx++
		}
		v.SetSelectedIndex(idx)
		return
	}
}

func rowNowOf(row shownRow, rowsBefore, rowsNow []shownRow) (int, bool) {
	if idx := slices.Index(rowsNow, row); idx >= 0 {
		return idx, true
	}
	if len(rowsShowing(row.uid, rowsBefore)) > 1 {
		return 0, false
	}
	itsRowsNow := rowsShowing(row.uid, rowsNow)
	if len(itsRowsNow) == 0 {
		return 0, false
	}
	return itsRowsNow[0], true
}

func rowsShowing(uid string, rows []shownRow) []int {
	var showing []int
	for i, row := range rows {
		if row.uid == uid {
			showing = append(showing, i)
		}
	}
	return showing
}

func (v *TreeView) dropMarksOfGoneResources() {
	maps.DeleteFunc(v.selectedUIDs, func(uid string, _ bool) bool {
		_, inTree := v.nodesByUID[uid]
		return !inTree
	})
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
		key := treeKey{appName, n.UID}.String()
		tn := upsertTreeNode(key, n)
		v.nodesByUID[key] = tn
		up.nodesLocal[key] = tn
		up.appKeys = append(up.appKeys, key)
	}
	return up
}

const (
	treeKeySeparator = "::"
	appRootUID       = "__app_root__"
)

type treeKey struct{ appName, uid string }

func (k treeKey) String() string {
	return k.appName + treeKeySeparator + k.uid
}

func parseTreeKey(key string) (treeKey, bool) {
	appName, uid, found := strings.Cut(key, treeKeySeparator)
	return treeKey{appName, uid}, found
}

func isAppRootKey(key string) bool {
	return strings.HasSuffix(key, treeKey{uid: appRootUID}.String())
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
		ckey := treeKey{up.appName, n.UID}.String()
		child := up.nodesLocal[ckey]
		if child == nil {
			continue
		}
		up.linkUpsertChild(child, n.ParentRefs)
	}
}

func (up *upsertApp) linkUpsertChild(child *treeNode, parentRefs []api.ResourceRef) {
	for _, pref := range parentRefs {
		pkey := treeKey{up.appName, pref.UID}.String()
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
	rootKey := treeKey{up.appName, appRootUID}.String()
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
		if _, ok := v.nodesByApp[appName]; ok {
			v.SetSort(*v.sortConfig)
		}
	}
}

func (v *TreeView) rebuildOrder() {
	v.order = v.order[:0]
	v.walkShownRows(func(n *treeNode, _ string) { v.order = append(v.order, n) })
	if v.selIdx >= len(v.order) {
		v.selIdx = max(0, len(v.order)-1)
	}
	if v.selIdx >= 0 && v.selIdx < len(v.order) {
		v.SelectedUID = v.order[v.selIdx].uid
	} else {
		v.SelectedUID = ""
	}
}

func (v *TreeView) walkShownRows(visit func(n *treeNode, path string)) {
	var walk func(n *treeNode, parentPath string)
	walk = func(n *treeNode, parentPath string) {
		path := parentPath + "/" + n.uid
		visit(n, path)
		if v.expanded[n.uid] {
			for _, c := range n.children {
				walk(c, path)
			}
		}
	}
	for _, r := range v.roots {
		walk(r, "")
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
	ps := lipgloss.NewStyle().Foreground(v.palette.Text).Render(row.lead)
	ks := lipgloss.NewStyle().Foreground(v.palette.Text).Background(rowBG).Render(n.kind)
	ns := lipgloss.NewStyle().Foreground(v.palette.DarkBG).Background(rowBG).Render("[" + name + "]")
	st := v.renderStatusPartNeutralBG(n, rowBG)
	sp := bgStyle.Render(" ")
	line = v.appendSyncSummary(ps+ks+sp+ns+sp+st, sp, n, rowBG)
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
	st := v.renderStatusPartNeutralBG(n, rowBG)
	sp := bgStyle.Render(" ")
	line := v.appendSyncSummary(ps+ks+sp+ns+sp+st, sp, n, rowBG)
	return padRightWithBG(line, v.innerWidth(), rowBG)
}

func (v *TreeView) treeRowCursorBG(row treeRow) color.Color {
	if row.cursor && row.selected {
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
	nameStyled := lipgloss.NewStyle().Foreground(v.palette.Dim).Render("[" + name + "]")
	kindStyled := lipgloss.NewStyle().Foreground(v.palette.Text).Render(n.kind)
	return fmt.Sprintf("%s %s %s", kindStyled, nameStyled, st)
}

func (v *TreeView) renderStatusPart(n *treeNode) string {
	health := n.health
	sync := n.status

	if health != "" && sync != "" && !strings.EqualFold(health, sync) {
		healthStyled := v.statusStyle(health).Render(health)
		syncStyled := v.statusStyle(sync).Render(sync)
		return fmt.Sprintf("(%s, %s)", healthStyled, syncStyled)
	}
	if health != "" {
		return v.statusStyle(health).Render(fmt.Sprintf("(%s)", health))
	}
	if sync != "" {
		return v.statusStyle(sync).Render(fmt.Sprintf("(%s)", sync))
	}
	return ""
}

func (v *TreeView) statusStyle(status string) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(v.palette.StatusColor(status))
}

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

func (v *TreeView) SetDesaturateMode(enabled bool) {
	v.desaturateMode = enabled
}

func (v *TreeView) SetFlashAll(enabled bool) {
	v.flashAll = enabled
}

func (v *TreeView) SelectedIndex() int { return v.selIdx }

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

func (v *TreeView) VisibleCount() int { return len(v.order) }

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
			extras++
		}
	}
	return v.selIdx + extras
}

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

func (v *TreeView) SetClock(now func() time.Time) {
	v.now = now
}

func (v *TreeView) SetAppNamespace(appName, appNamespace string) {
	if v.appNamespaces == nil {
		v.appNamespaces = make(map[string]string)
	}
	v.appNamespaces[appName] = appNamespace
}

func (v *TreeView) AppNamespace(appName string) (string, bool) {
	ns, ok := v.appNamespaces[appName]
	return ns, ok
}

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

func (v *TreeView) phaseGlyph(phase string) (string, color.Color) {
	switch phase {
	case "Failed", "Error", "Terminating":
		return "✖", v.palette.Danger
	case "Running":
		return "◌", v.palette.Progress
	default:
		return "✔", v.palette.Success
	}
}

func (v *TreeView) appendSyncSummary(line, sep string, n *treeNode, bg color.Color) string {
	if seg := v.compactSyncSummary(n, bg); seg != "" {
		line += sep + seg
	}
	return line
}

func (v *TreeView) compactSyncSummary(n *treeNode, bg color.Color) string {
	if n.parent != nil {
		return ""
	}
	s := v.syncSummaries[n.name]
	if s == nil {
		return ""
	}

	glyph, glyphColor := v.syncSummaryGlyph(s)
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

const PruneWaitGlyph = "‖"

func (v *TreeView) syncSummaryGlyph(s *model.SyncOpSummary) (string, color.Color) {
	if s.AwaitingPruneConfirmation {
		return PruneWaitGlyph, v.palette.Warning
	}
	return v.phaseGlyph(s.Phase)
}

func (v *TreeView) syncSummaryText(s *model.SyncOpSummary) string {
	if s.AwaitingPruneConfirmation {
		return "waiting on prune confirmation"
	}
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

func (v *TreeView) SetAppMeta(name, health, sync string) {
	if v.appMeta == nil {
		v.appMeta = make(map[string]struct{ health, sync string })
	}
	v.appMeta[name] = struct{ health, sync string }{health: health, sync: sync}
	v.appName = name
	v.appHealth = health
	v.appSync = sync
}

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

func (v *TreeView) SetFilter(query string) {
	v.filterQuery = strings.TrimSpace(query)
	v.rebuildMatches()
}

func (v *TreeView) ClearFilter() {
	v.filterQuery = ""
	v.matchIndices = nil
	v.currentMatch = 0
}

func (v *TreeView) GetFilter() string {
	return v.filterQuery
}

func (v *TreeView) MatchCount() int {
	return len(v.matchIndices)
}

func (v *TreeView) CurrentMatchIndex() int {
	if len(v.matchIndices) == 0 {
		return 0
	}
	return v.currentMatch + 1
}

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
	v.currentMatch = 0
}

func (v *TreeView) nodeMatchesQuery(n *treeNode, query string) bool {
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

func (v *TreeView) isMatchIndex(idx int) bool {
	for _, mi := range v.matchIndices {
		if mi == idx {
			return true
		}
	}
	return false
}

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

func (v *TreeView) SelectedResourceDetail() (ResourceSelection, bool) {
	if v.selIdx < 0 || v.selIdx >= len(v.order) {
		return ResourceSelection{}, false
	}
	node := v.order[v.selIdx]
	if node == nil || isAppRootKey(node.uid) {
		return ResourceSelection{}, false
	}
	appName := v.appName
	uid := node.uid
	if key, ok := parseTreeKey(node.uid); ok && key.appName != "" {
		appName, uid = key.appName, key.uid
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

func (v *TreeView) GetAppName() string {
	return v.appName
}

func (v *TreeView) IsSelectedSyntheticRoot() bool {
	if v.selIdx < 0 || v.selIdx >= len(v.order) {
		return false
	}
	node := v.order[v.selIdx]
	return node != nil && isAppRootKey(node.uid)
}

func (v *TreeView) SelectedNodeApp() string {
	if v.selIdx < 0 || v.selIdx >= len(v.order) {
		return v.appName
	}
	node := v.order[v.selIdx]
	if node == nil {
		return v.appName
	}
	if key, ok := parseTreeKey(node.uid); ok {
		return key.appName
	}
	return v.appName
}

func (v *TreeView) ToggleSelection() bool {
	if v.selIdx < 0 || v.selIdx >= len(v.order) {
		return false
	}
	node := v.order[v.selIdx]
	if node.kind == "Application" {
		return false
	}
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

func (v *TreeView) CurrentResourceIsMissing() bool {
	if v.selIdx < 0 || v.selIdx >= len(v.order) {
		return false
	}
	return v.nodeIsMissing(v.order[v.selIdx])
}

func (v *TreeView) nodeIsMissing(node *treeNode) bool {
	if node == nil {
		return false
	}
	status := strings.TrimSpace(strings.ToLower(node.status))
	health := strings.TrimSpace(strings.ToLower(node.health))
	return status == "missing" || health == "missing"
}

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
	appName := v.appName
	if key, ok := parseTreeKey(uid); ok && key.appName != "" {
		appName = key.appName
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

func (v *TreeView) ClearSelection() {
	v.selectedUIDs = make(map[string]bool)
}

func (v *TreeView) HasSelection() bool {
	return len(v.selectedUIDs) > 0
}

func (v *TreeView) SelectionCount() int {
	return len(v.selectedUIDs)
}

func (v *TreeView) IsSelected(idx int) bool {
	if idx < 0 || idx >= len(v.order) {
		return false
	}
	return v.selectedUIDs[v.order[idx].uid]
}
