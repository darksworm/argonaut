package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"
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
			m = treeRowMoveToChildAppOfWeb(t, m, "team-a/child")

			sameNameFeedKeys(t, m, "d")

			parent := treeRowPlace{owner: "team-b/web"}
			treeRowRequireOnly(t, treeRowRequests(apiLog, treeRowIsDiff), parent.request(http.MethodGet, "/managed-resources"))
		})
	}
}
