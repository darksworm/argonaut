package model

import "sort"

// AppIndex holds pre-computed indices over the app list for O(1) lookups.
// Rebuilt every time m.state.Apps is mutated.
type AppIndex struct {
	// Pre-computed sorted unique dimension values (derived from ALL apps)
	Clusters        []string
	Namespaces      []string
	Projects        []string
	ApplicationSets []string

	// Reverse mappings: dimension value → app indices in the Apps slice
	ByCluster        map[string][]int
	ByNamespace      map[string][]int
	ByProject        map[string][]int
	ByApplicationSet map[string][]int

	// App name → index in the Apps slice for O(1) upsert/delete
	NameToIndex map[string]int

	// Total number of apps when the index was built
	Total int
}

// BuildAppIndex constructs an AppIndex from the given app slice.
// The caller must rebuild whenever the Apps slice is mutated.
func BuildAppIndex(apps []App) *AppIndex {
	idx := &AppIndex{
		ByCluster:        make(map[string][]int),
		ByNamespace:      make(map[string][]int),
		ByProject:        make(map[string][]int),
		ByApplicationSet: make(map[string][]int),
		NameToIndex:      make(map[string]int, len(apps)),
		Total:            len(apps),
	}

	dims := idx.dimensions()
	for i, app := range apps {
		idx.NameToIndex[app.Name] = i
		dims.add(i, app)
	}

	idx.Clusters = sortedKeys(dims.cluster.seen)
	idx.Namespaces = sortedKeys(dims.namespace.seen)
	idx.Projects = sortedKeys(dims.project.seen)
	idx.ApplicationSets = sortedKeys(dims.appSet.seen)

	return idx
}

// indexDimension collects the values of one app field while the index is
// built: the set of values seen and the reverse mapping of the index.
type indexDimension struct {
	seen    map[string]bool
	byValue map[string][]int
}

// add records app index i under value. Empty values are not indexed.
func (d indexDimension) add(value string, i int) {
	if value == "" {
		return
	}
	d.seen[value] = true
	d.byValue[value] = append(d.byValue[value], i)
}

// indexDimensions holds the 4 dimensions that BuildAppIndex fills.
type indexDimensions struct {
	cluster, namespace, project, appSet indexDimension
}

// dimensions returns fresh value sets bound to the index's reverse mappings.
func (idx *AppIndex) dimensions() indexDimensions {
	return indexDimensions{
		cluster:   indexDimension{seen: make(map[string]bool), byValue: idx.ByCluster},
		namespace: indexDimension{seen: make(map[string]bool), byValue: idx.ByNamespace},
		project:   indexDimension{seen: make(map[string]bool), byValue: idx.ByProject},
		appSet:    indexDimension{seen: make(map[string]bool), byValue: idx.ByApplicationSet},
	}
}

// add records app index i in every dimension the app has a value for.
func (d indexDimensions) add(i int, app App) {
	d.cluster.add(stringOrEmpty(app.ClusterLabel), i)
	d.namespace.add(stringOrEmpty(app.Namespace), i)
	d.project.add(stringOrEmpty(app.Project), i)
	d.appSet.add(stringOrEmpty(app.ApplicationSet), i)
}

// stringOrEmpty returns the string p points to, or "" for nil.
func stringOrEmpty(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// sortedKeys extracts keys from a bool map and returns them sorted.
func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ScopedNamespaces returns sorted unique namespaces for apps matching the cluster scope.
// If clusterScope is empty, returns all namespaces.
func (idx *AppIndex) ScopedNamespaces(apps []App, clusterScope map[string]bool) []string {
	if idx == nil {
		return nil
	}
	if len(clusterScope) == 0 {
		return idx.Namespaces
	}
	var inScope []int
	for cl, ok := range clusterScope {
		if ok {
			inScope = append(inScope, idx.ByCluster[cl]...)
		}
	}
	return sortedAppValues(apps, inScope, func(app App) *string { return app.Namespace })
}

// ScopedProjects returns sorted unique projects from apps matching cluster+namespace scopes.
// Empty scopes are treated as "all".
func (idx *AppIndex) ScopedProjects(apps []App, clusterScope, nsScope map[string]bool) []string {
	if idx == nil {
		return nil
	}
	if len(clusterScope) == 0 && len(nsScope) == 0 {
		return idx.Projects
	}

	// Build a set of in-scope app indices using bitwise intersection
	inScope := idx.scopeFilter(clusterScope, nsScope, nil, nil)
	return sortedAppValues(apps, inScope, func(app App) *string { return app.Project })
}

// sortedAppValues returns the sorted unique non-empty values that field reads
// from the apps at the given indices. Indices past the end of apps are skipped.
func sortedAppValues(apps []App, indices []int, field func(App) *string) []string {
	seen := make(map[string]bool)
	for _, i := range indices {
		if i >= len(apps) {
			continue
		}
		if value := stringOrEmpty(field(apps[i])); value != "" {
			seen[value] = true
		}
	}
	return sortedKeys(seen)
}

// ScopedApps returns the apps matching all active scope filters, preserving order.
func (idx *AppIndex) ScopedApps(apps []App, sel *SelectionState) []App {
	if idx == nil {
		return apps
	}
	hasClusters := len(sel.ScopeClusters) > 0
	hasNs := len(sel.ScopeNamespaces) > 0
	hasProjects := len(sel.ScopeProjects) > 0
	hasAppSets := len(sel.ScopeApplicationSets) > 0

	if !hasClusters && !hasNs && !hasProjects && !hasAppSets {
		return apps
	}

	indices := idx.scopeFilter(sel.ScopeClusters, sel.ScopeNamespaces, sel.ScopeProjects, sel.ScopeApplicationSets)
	result := make([]App, 0, len(indices))
	for _, i := range indices {
		if i < len(apps) {
			result = append(result, apps[i])
		}
	}
	return result
}

// scopeFilter returns ordered app indices matching all non-empty scope filters.
func (idx *AppIndex) scopeFilter(clusterScope, nsScope, projScope, appsetScope map[string]bool) []int {
	// Start with all indices as a bitset
	bits := make([]bool, idx.Total)
	for i := range bits {
		bits[i] = true
	}

	intersectScope(bits, clusterScope, idx.ByCluster)
	intersectScope(bits, nsScope, idx.ByNamespace)
	intersectScope(bits, projScope, idx.ByProject)
	intersectScope(bits, appsetScope, idx.ByApplicationSet)

	result := make([]int, 0)
	for i, ok := range bits {
		if ok {
			result = append(result, i)
		}
	}
	return result
}

// intersectScope clears the bits of apps outside a non-empty scope. byValue
// maps each scope value to its app indices.
func intersectScope(bits []bool, scope map[string]bool, byValue map[string][]int) {
	if len(scope) == 0 {
		return
	}
	match := scopeMatches(len(bits), scope, byValue)
	for i := range bits {
		bits[i] = bits[i] && match[i]
	}
}

// scopeMatches marks the apps that have a value the scope selects with true.
func scopeMatches(total int, scope map[string]bool, byValue map[string][]int) []bool {
	match := make([]bool, total)
	for value, ok := range scope {
		if !ok {
			continue
		}
		for _, i := range byValue[value] {
			match[i] = true
		}
	}
	return match
}
