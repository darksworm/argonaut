package services

import "github.com/darksworm/argonaut/pkg/model"

type NavigationService interface {
	DrillDown(currentView model.View, selectedItem interface{}, visibleItems []interface{}, selectedIdx int) *NavigationUpdate

	ToggleSelection(currentView model.View, selectedItem interface{}, visibleItems []interface{}, selectedIdx int, currentSelectedApps map[string]bool) *SelectionUpdate

	ValidateBounds(selectedIdx, itemCount int) int

	ClearLowerLevelSelections(view model.View) map[string]interface{}

	ResetNavigation(view *model.View) map[string]interface{}

	ClearAllSelections() map[string]interface{}

	ClearFilters() map[string]interface{}

	CanDrillDown(view model.View) bool

	CanToggleSelection(view model.View) bool

	GetNextView(currentView model.View) *model.View

	GetPreviousView(currentView model.View) *model.View
}

type NavigationUpdate struct {
	NewView                         *model.View     `json:"newView,omitempty"`
	ScopeClusters                   map[string]bool `json:"scopeClusters,omitempty"`
	ScopeNamespaces                 map[string]bool `json:"scopeNamespaces,omitempty"`
	ScopeProjects                   map[string]bool `json:"scopeProjects,omitempty"`
	ScopeApplicationSets            map[string]bool `json:"scopeApplicationSets,omitempty"`
	SelectedApps                    map[string]bool `json:"selectedApps,omitempty"`
	ShouldResetNavigation           bool            `json:"shouldResetNavigation"`
	ShouldClearLowerLevelSelections bool            `json:"shouldClearLowerLevelSelections"`
}

type SelectionUpdate struct {
	SelectedApps map[string]bool `json:"selectedApps"`
}

type NavigationServiceImpl struct{}

func NewNavigationService() NavigationService {
	return &NavigationServiceImpl{}
}

func (s *NavigationServiceImpl) DrillDown(currentView model.View, selectedItem interface{}, visibleItems []interface{}, selectedIdx int) *NavigationUpdate {
	item := navItemAt(visibleItems, selectedIdx)
	if item == nil {
		return nil
	}

	val := stringValue(item)
	next := model.AddToStringSet(model.NewStringSet(), val)

	result := &NavigationUpdate{
		ShouldResetNavigation:           true,
		ShouldClearLowerLevelSelections: true,
	}

	if !setDrillDownTarget(result, currentView, next) {
		return nil
	}

	return result
}

func navItemAt(visibleItems []interface{}, selectedIdx int) interface{} {
	if selectedIdx >= len(visibleItems) || selectedIdx < 0 {
		return nil
	}
	return visibleItems[selectedIdx]
}

func setDrillDownTarget(result *NavigationUpdate, currentView model.View, next map[string]bool) bool {
	switch currentView {
	case model.ViewClusters:
		newView := model.ViewNamespaces
		result.NewView = &newView
		result.ScopeClusters = next
	case model.ViewNamespaces:
		newView := model.ViewProjects
		result.NewView = &newView
		result.ScopeNamespaces = next
	case model.ViewProjects:
		newView := model.ViewApps
		result.NewView = &newView
		result.ScopeProjects = next
	case model.ViewApplicationSets:
		newView := model.ViewApps
		result.NewView = &newView
		result.ScopeApplicationSets = next
	default:
		return false
	}
	return true
}

func (s *NavigationServiceImpl) ToggleSelection(currentView model.View, selectedItem interface{}, visibleItems []interface{}, selectedIdx int, currentSelectedApps map[string]bool) *SelectionUpdate {
	if currentView != model.ViewApps {
		return nil
	}

	item := navItemAt(visibleItems, selectedIdx)
	if item == nil {
		return nil
	}

	checkKey := checkKeyFromItem(item)
	next := make(map[string]bool)
	for k, v := range currentSelectedApps {
		next[k] = v
	}

	if model.HasInStringSet(next, checkKey) {
		next = model.RemoveFromStringSet(next, checkKey)
	} else {
		next = model.AddToStringSet(next, checkKey)
	}

	return &SelectionUpdate{
		SelectedApps: next,
	}
}

func (s *NavigationServiceImpl) ValidateBounds(selectedIdx, itemCount int) int {
	if itemCount == 0 {
		return 0
	}
	if selectedIdx < 0 {
		return 0
	}
	if selectedIdx >= itemCount {
		return itemCount - 1
	}
	return selectedIdx
}

func (s *NavigationServiceImpl) ClearLowerLevelSelections(view model.View) map[string]interface{} {
	emptySet := model.NewStringSet()
	result := make(map[string]interface{})

	switch view {
	case model.ViewClusters:
		result["scopeNamespaces"] = emptySet
		result["scopeProjects"] = emptySet
		result["selectedApps"] = emptySet
	case model.ViewNamespaces:
		result["scopeProjects"] = emptySet
		result["selectedApps"] = emptySet
	case model.ViewProjects:
		result["selectedApps"] = emptySet
	}

	return result
}

func (s *NavigationServiceImpl) ResetNavigation(view *model.View) map[string]interface{} {
	result := map[string]interface{}{
		"selectedIdx":  0,
		"activeFilter": "",
		"searchQuery":  "",
	}
	if view != nil {
		result["view"] = *view
	}
	return result
}

func (s *NavigationServiceImpl) ClearAllSelections() map[string]interface{} {
	return map[string]interface{}{
		"scopeClusters":   model.NewStringSet(),
		"scopeNamespaces": model.NewStringSet(),
		"scopeProjects":   model.NewStringSet(),
		"selectedApps":    model.NewStringSet(),
	}
}

func (s *NavigationServiceImpl) ClearFilters() map[string]interface{} {
	return map[string]interface{}{
		"activeFilter": "",
		"searchQuery":  "",
	}
}

func (s *NavigationServiceImpl) CanDrillDown(view model.View) bool {
	return view != model.ViewApps
}

func (s *NavigationServiceImpl) CanToggleSelection(view model.View) bool {
	return view == model.ViewApps
}

func (s *NavigationServiceImpl) GetNextView(currentView model.View) *model.View {
	switch currentView {
	case model.ViewClusters:
		view := model.ViewNamespaces
		return &view
	case model.ViewNamespaces:
		view := model.ViewProjects
		return &view
	case model.ViewProjects:
		view := model.ViewApps
		return &view
	default:
		return nil
	}
}

func (s *NavigationServiceImpl) GetPreviousView(currentView model.View) *model.View {
	switch currentView {
	case model.ViewApps:
		view := model.ViewProjects
		return &view
	case model.ViewProjects:
		view := model.ViewNamespaces
		return &view
	case model.ViewNamespaces:
		view := model.ViewClusters
		return &view
	default:
		return nil
	}
}

func stringValue(item interface{}) string {
	if item == nil {
		return ""
	}
	if str, ok := item.(string); ok {
		return str
	}
	if app, ok := item.(model.App); ok {
		return app.Name
	}
	if app, ok := item.(*model.App); ok && app != nil {
		return app.Name
	}
	return ""
}

func checkKeyFromItem(item interface{}) string {
	if app, ok := item.(model.App); ok {
		return app.CheckKey()
	}
	if app, ok := item.(*model.App); ok && app != nil {
		return app.CheckKey()
	}
	return ""
}
