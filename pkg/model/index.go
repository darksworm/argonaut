package model

import "sort"

type AppIndex struct {
	Clusters        []string
	Namespaces      []string
	Projects        []string
	ApplicationSets []string

	ByCluster        map[string][]int
	ByNamespace      map[string][]int
	ByProject        map[string][]int
	ByApplicationSet map[string][]int

	NameToIndex map[string]int

	Total int
}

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

type indexDimension struct {
	seen    map[string]bool
	byValue map[string][]int
}

func (d indexDimension) add(value string, i int) {
	if value == "" {
		return
	}
	d.seen[value] = true
	d.byValue[value] = append(d.byValue[value], i)
}

type indexDimensions struct {
	cluster, namespace, project, appSet indexDimension
}

func (idx *AppIndex) dimensions() indexDimensions {
	return indexDimensions{
		cluster:   indexDimension{seen: make(map[string]bool), byValue: idx.ByCluster},
		namespace: indexDimension{seen: make(map[string]bool), byValue: idx.ByNamespace},
		project:   indexDimension{seen: make(map[string]bool), byValue: idx.ByProject},
		appSet:    indexDimension{seen: make(map[string]bool), byValue: idx.ByApplicationSet},
	}
}

func (d indexDimensions) add(i int, app App) {
	d.cluster.add(stringOrEmpty(app.ClusterLabel), i)
	d.namespace.add(stringOrEmpty(app.Namespace), i)
	d.project.add(stringOrEmpty(app.Project), i)
	d.appSet.add(stringOrEmpty(app.ApplicationSet), i)
}

func stringOrEmpty(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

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

func (idx *AppIndex) ScopedProjects(apps []App, clusterScope, nsScope map[string]bool) []string {
	if idx == nil {
		return nil
	}
	if len(clusterScope) == 0 && len(nsScope) == 0 {
		return idx.Projects
	}

	inScope := idx.scopeFilter(clusterScope, nsScope, nil, nil)
	return sortedAppValues(apps, inScope, func(app App) *string { return app.Project })
}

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

func (idx *AppIndex) scopeFilter(clusterScope, nsScope, projScope, appsetScope map[string]bool) []int {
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

func intersectScope(bits []bool, scope map[string]bool, byValue map[string][]int) {
	if len(scope) == 0 {
		return
	}
	match := scopeMatches(len(bits), scope, byValue)
	for i := range bits {
		bits[i] = bits[i] && match[i]
	}
}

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
