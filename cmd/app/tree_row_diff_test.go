package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func treeRowIsDiff(req charAPIRequest) bool {
	return strings.HasSuffix(req.Path, "/managed-resources")
}

func treeRowAnswerDiffs(apiLog *charAPILog) {
	for _, name := range []string{"api", "web"} {
		apiLog.answer("GET /api/v1/applications/"+name+"/managed-resources", http.StatusOK, `{"items":[]}`)
	}
}

func TestTreeDiff_AsksForTheAppThatOwnsTheRow(t *testing.T) {
	for _, place := range slices.Concat(treeRowPlacesInOneTree(), treeRowPlacesInTwoTrees()) {
		t.Run(place.String(), func(t *testing.T) {
			m, apiLog := treeRowModelAt(t, place)
			treeRowAnswerDiffs(apiLog)

			sameNameFeedKeys(t, m, "d")

			treeRowRequireOnly(t, treeRowRequests(apiLog, treeRowIsDiff), place.request(http.MethodGet, "/managed-resources"))
		})
	}
}

func TestTreeDiff_OnAChildAppAsksForTheParentApp(t *testing.T) {
	for _, loadOrder := range [][]string{{"team-b/web"}, {"argocd/api", "team-b/web"}, {"team-b/web", "argocd/api"}} {
		t.Run(strings.Join(loadOrder, " then "), func(t *testing.T) {
			m, apiLog := treeRowModel(t, loadOrder)
			treeRowAnswerDiffs(apiLog)
			tree := `{"nodes":[{"uid":"child-uid","group":"argoproj.io","version":"v1alpha1","kind":"Application","name":"child","namespace":"team-a"}]}`
			next, _ := m.Update(model.ResourceTreeStreamMsg{AppName: "web", AppNamespace: "team-b", TreeJSON: []byte(tree)})
			m = next.(*Model)
			m.treeView.SetSelectedIndex(m.treeView.VisibleCount() - 1)
			treeRowRequireCursorOn(t, m, "Application child")

			sameNameFeedKeys(t, m, "d")

			parent := treeRowPlace{owner: "team-b/web"}
			treeRowRequireOnly(t, treeRowRequests(apiLog, treeRowIsDiff), parent.request(http.MethodGet, "/managed-resources"))
		})
	}
}
