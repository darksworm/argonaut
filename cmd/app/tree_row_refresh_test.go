package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func treeRowIsRefresh(req charAPIRequest) bool {
	return strings.Contains(req.Query, "refresh=")
}

func treeRowRefreshRequest(p treeRowPlace, kind string) string {
	app := p.ownerApp()
	namespace := ""
	if app.AppNamespace != nil && *app.AppNamespace != "" {
		namespace = "appNamespace=" + *app.AppNamespace + "&"
	}
	return fmt.Sprintf("GET /api/v1/applications/%s?%srefresh=%s", app.Name, namespace, kind)
}

func TestTreeRefresh_RefreshesTheAppThatOwnsTheRow(t *testing.T) {
	commands := map[string]string{"true": ": r e f r e s h enter", "hard": ": r e f r e s h ! enter"}
	for kind, keys := range commands {
		for _, place := range slices.Concat(treeRowPlacesInOneTree(), treeRowPlacesInTwoTrees()) {
			t.Run("refresh="+kind+", "+place.String(), func(t *testing.T) {
				m, apiLog := treeRowModelAt(t, place)

				treeRowPressKeys(t, m, keys)

				treeRowRequireOnly(t, treeRowRequests(apiLog, treeRowIsRefresh), treeRowRefreshRequest(place, kind))
			})
		}
	}
}

func TestTreeRefresh_OnAChildAppRefreshesTheParentApp(t *testing.T) {
	for _, loadOrder := range treeRowLoadOrdersWithWeb {
		t.Run(strings.Join(loadOrder, " then "), func(t *testing.T) {
			m, apiLog := treeRowModel(t, loadOrder)
			m = treeRowMoveToChildAppOfWeb(t, m, "team-a/child")

			treeRowPressKeys(t, m, ": r e f r e s h enter")

			parent := treeRowPlace{owner: "team-b/web"}
			treeRowRequireOnly(t, treeRowRequests(apiLog, treeRowIsRefresh), treeRowRefreshRequest(parent, "true"))
		})
	}
}
