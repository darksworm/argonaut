package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

func pruneConfirmReview() model.PruneReview {
	return model.PruneReview{
		Wait:          model.PruneWaitOpen,
		SyncStartedAt: time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC),
		InitiatedBy:   "alice",
		Message:       pruneWaitMessage,
		Resources: []model.PrunedResource{
			{Kind: "Namespace", Name: "legacy", AskedForConfirmation: true},
			{Kind: "ConfigMap", Namespace: "demo", Name: "orphan-config", AskedForConfirmation: true},
			{Kind: "Service", Namespace: "demo", Name: "old-api"},
		},
	}
}

func pruneConfirmLongNames(count int) []model.PrunedResource {
	resources := []model.PrunedResource{{Kind: "Namespace", Name: "legacy", AskedForConfirmation: true}}
	for i := 1; i < count; i++ {
		resources = append(resources, model.PrunedResource{Kind: "ConfigMap", Namespace: "team-payments-production",
			Name: fmt.Sprintf("orphaned-configuration-of-the-old-service-%d", i), AskedForConfirmation: i%2 == 0})
	}
	return resources
}

func pruneConfirmDialog(cols, rows int, step model.PruneDialogStep) (*Model, *model.PruneConfirmState) {
	m := buildBaseModel(cols, rows)
	m.now = func() time.Time { return time.Date(2026, 12, 22, 9, 3, 0, 0, time.UTC) }
	m.currentUsername = "alice"
	namespace := "argocd"
	st := &model.PruneConfirmState{
		Target: model.AppActionTarget{AppName: "shop", AppNamespace: &namespace},
		Step:   step,
		Review: pruneConfirmReview(),
	}
	m.state.Mode = model.ModeConfirmPrune
	m.state.Modals.PruneConfirm = st
	return m, st
}

func pruneConfirmForbidden() model.PruneFailure {
	return model.PruneFailure{Reason: "Not confirmed. Argo CD refused: permission denied.", Advice: `You need the right "applications, update".`}
}

func TestGolden_PruneConfirm(t *testing.T) {
	cases := []struct {
		golden string
		cols   int
		rows   int
		step   model.PruneDialogStep
		edit   func(st *model.PruneConfirmState)
	}{
		{"prune_confirm_a7_loading", 100, 30, model.PruneDialogLoading, func(st *model.PruneConfirmState) { st.Review = model.PruneReview{} }},
		{"prune_confirm_a8_ready", 100, 30, model.PruneDialogReady, func(*model.PruneConfirmState) {}},
		{"prune_confirm_a9_delete_focused", 100, 30, model.PruneDialogReady, func(st *model.PruneConfirmState) { st.DeleteFocused = true }},
		{"prune_confirm_a10_long_list", 100, 30, model.PruneDialogReady, func(st *model.PruneConfirmState) { st.Review.Resources = pruneConfirmLongNames(17) }},
		{"prune_confirm_a11_no_list", 100, 30, model.PruneDialogReady, func(st *model.PruneConfirmState) { st.Review.Resources = nil }},
		{"prune_confirm_a12_in_flight", 100, 30, model.PruneDialogConfirming, func(*model.PruneConfirmState) {}},
		{"prune_confirm_a13_forbidden", 100, 30, model.PruneDialogReady, func(st *model.PruneConfirmState) { st.Failure = pruneConfirmForbidden() }},
		{"prune_confirm_a14_sync_changed", 100, 30, model.PruneDialogStopped, func(st *model.PruneConfirmState) { st.Failure = pruneSyncChanged }},
		{"prune_confirm_a15_40x20", 40, 20, model.PruneDialogReady, func(st *model.PruneConfirmState) { st.Review.Resources = pruneConfirmLongNames(8) }},
		{"prune_confirm_a15_40x20_forbidden", 40, 20, model.PruneDialogReady, func(st *model.PruneConfirmState) {
			st.Review.Resources, st.Failure = pruneConfirmLongNames(8), pruneConfirmForbidden()
		}},
		{"prune_confirm_a15_40x20_no_list", 40, 20, model.PruneDialogReady, func(st *model.PruneConfirmState) { st.Review.Resources = nil }},
	}
	for _, tc := range cases {
		t.Run(tc.golden, func(t *testing.T) {
			m, st := pruneConfirmDialog(tc.cols, tc.rows, tc.step)
			tc.edit(st)
			compareWithGolden(t, tc.golden, stripANSI(m.renderPruneConfirmModal()))
		})
	}
}

func pruneConfirmScreen(m *Model) string {
	return stripANSI(fmt.Sprint(m.View().Content))
}

func pruneConfirmWithoutLayout(screen string) string {
	return strings.NewReplacer(" ", "", "\n", "", "│", "").Replace(screen)
}

func TestPruneConfirmModal_FitsWithBothButtonsAndTheWholeAdvice(t *testing.T) {
	longReason := pruneConfirmForbidden()
	longReason.Reason = "Not confirmed. Argo CD refused: permission denied: applications, update, payments/argocd/shop, sub: 7c1b7d2e-aaaa-bbbb-cccc-0123456789ab, iat: 2026-12-22T09:00:00Z."
	for _, size := range [][2]int{{140, 40}, {100, 30}, {100, 16}, {80, 24}, {60, 20}, {40, 24}, {40, 20}} {
		for name, failure := range map[string]model.PruneFailure{"no error": {}, "forbidden": pruneConfirmForbidden(), "long reason": longReason} {
			for listed, resources := range map[string][]model.PrunedResource{"list": pruneConfirmLongNames(8), "no list": nil} {
				t.Run(fmt.Sprintf("%dx%d %s %s", size[0], size[1], name, listed), func(t *testing.T) {
					m, st := pruneConfirmDialog(size[0], size[1], model.PruneDialogReady)
					st.Review.Resources, st.Failure = resources, failure

					modal := m.renderPruneConfirmModal()
					screen := pruneConfirmScreen(m)

					if height := lipgloss.Height(modal); height > size[1] {
						t.Errorf("%d rows in a terminal of %d:\n%s", height, size[1], stripANSI(modal))
					}
					if width := lipgloss.Width(modal); width > size[0] {
						t.Errorf("%d columns in a terminal of %d", width, size[0])
					}
					confirm := "Delete 8"
					if resources == nil {
						confirm = "Confirm prune"
					}
					for _, want := range []string{confirm, "▐ Cancel ▌"} {
						if !strings.Contains(screen, want) {
							t.Errorf("%q is not on the screen:\n%s", want, screen)
						}
					}
					if want := pruneConfirmWithoutLayout(failure.Advice); !strings.Contains(pruneConfirmWithoutLayout(stripANSI(modal)), want) {
						t.Errorf("the advice is cut:\n%s", stripANSI(modal))
					}
				})
			}
		}
	}
}

func TestPruneConfirmModal_ScrollingShowsEveryNameWhole(t *testing.T) {
	for _, size := range [][2]int{{100, 30}, {80, 24}, {40, 20}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m, st := pruneConfirmDialog(size[0], size[1], model.PruneDialogReady)
			st.Review.Resources = pruneConfirmLongNames(30)
			missing := map[string]bool{}
			for _, r := range st.Review.Resources {
				missing[pruneConfirmWithoutLayout(r.Kind+" "+strings.TrimPrefix(r.Namespace+"/"+r.Name, "/"))] = true
			}

			for range 40 {
				shown := pruneConfirmWithoutLayout(stripANSI(m.renderPruneConfirmModal()))
				for name := range missing {
					if strings.Contains(shown, name) {
						delete(missing, name)
					}
				}
				pruneConfirmPress(m, "j")
			}

			if len(missing) > 0 {
				t.Errorf("never shown whole: %v", missing)
			}
			if last := stripANSI(m.renderPruneConfirmModal()); strings.Contains(last, "▼") || !strings.Contains(last, "▲") {
				t.Errorf("the end of the list still points down:\n%s", last)
			}
		})
	}
}

func TestPruneConfirmModal_NamesTheGroupOfResourcesThatWouldLookTheSame(t *testing.T) {
	core := model.PrunedResource{Kind: "Service", Namespace: "demo", Name: "api"}
	knative, other := core, core
	knative.Group, other.Group = "serving.knative.dev", "example.com"
	other.AskedForConfirmation = true
	elsewhere := knative
	elsewhere.Namespace = "prod"
	cases := []struct {
		name      string
		resources []model.PrunedResource
		want      []string
	}{
		{"core and custom", []model.PrunedResource{core, knative}, []string{"Service demo/api", "Service demo/api (serving.knative.dev)"}},
		{"2 custom", []model.PrunedResource{other, knative}, []string{"! Service demo/api (example.com)", "Service demo/api (serving.knative.dev)"}},
		{"different namespaces", []model.PrunedResource{core, elsewhere}, []string{"Service demo/api", "Service prod/api"}},
	}
	for _, tc := range cases {
		for _, size := range [][2]int{{100, 30}, {40, 24}} {
			t.Run(fmt.Sprintf("%s %dx%d", tc.name, size[0], size[1]), func(t *testing.T) {
				m, st := pruneConfirmDialog(size[0], size[1], model.PruneDialogReady)
				st.Review.Resources = tc.resources

				rows := make([]string, len(tc.resources))
				for _, line := range m.pruneDialogLayout(st).list {
					rows[line.item] += " " + stripANSI(line.text)
				}

				for i := range rows {
					if pruneConfirmWithoutLayout(rows[i]) != pruneConfirmWithoutLayout(tc.want[i]) {
						t.Errorf("row %d = %q, want %q", i, rows[i], tc.want[i])
					}
				}
			})
		}
	}
}

func pruneConfirmEnterOnDelete(cols, rows int, resources []model.PrunedResource) (confirms, wholeDialogVisible bool) {
	m, st := pruneConfirmDialog(cols, rows, model.PruneDialogReady)
	st.Review.Resources = resources
	pruneConfirmPress(m, "h")
	wholeDialogVisible = pruneConfirmScreenShows(m, m.renderPruneConfirmModal())
	pruneConfirmPress(m, "enter")
	return st.Step == model.PruneDialogConfirming, wholeDialogVisible
}

func pruneConfirmScreenShows(m *Model, modal string) bool {
	screen := strings.Split(pruneConfirmScreen(m), "\n")
	dialog := strings.Split(strings.Trim(stripANSI(modal), " \n"), "\n")
	for top := 0; top+len(dialog) <= min(len(screen), m.state.Terminal.Rows); top++ {
		if !slices.ContainsFunc(dialog, func(line string) bool {
			row := top + slices.Index(dialog, line)
			return !strings.Contains(screen[row], strings.TrimSpace(line))
		}) {
			return true
		}
	}
	return false
}

func TestPruneConfirmModal_OnlyADialogThatIsVisibleAsAWholeConfirms(t *testing.T) {
	for name, resources := range map[string][]model.PrunedResource{"list": pruneConfirmReview().Resources, "long list": pruneConfirmLongNames(30), "no list": nil} {
		t.Run(name, func(t *testing.T) {
			for _, cols := range []int{16, 18, 20, 22, 24, 26, 36, 40} {
				for _, rows := range []int{20, 30, 45, 60} {
					if confirms, visible := pruneConfirmEnterOnDelete(cols, rows, resources); confirms && !visible {
						t.Errorf("%dx%d confirms, but does not show the whole dialog", cols, rows)
					}
				}
			}
		})
	}
}

func TestPruneConfirmModal_AWindowThatClipsTheDialogConfirmsNothing(t *testing.T) {
	few, many := pruneConfirmReview().Resources, pruneConfirmLongNames(30)
	cases := []struct {
		name               string
		smallest           [2]int
		resources          []model.PrunedResource
		oneColumnLessClips bool
		oneRowLessClips    bool
	}{
		{"few resources, low window", [2]int{37, 12}, few, true, true},
		{"few resources, narrow window", [2]int{35, 14}, few, true, true},
		{"few resources, very narrow window", [2]int{24, 33}, few, true, true},
		{"many resources, narrow window", [2]int{36, 45}, many, true, false},
		{"many resources, narrow and low window", [2]int{36, 14}, many, true, true},
		{"no list, narrow window", [2]int{35, 16}, nil, true, true},
		{"no list, very narrow window", [2]int{24, 36}, nil, true, true},
		{"few resources, 40x20", [2]int{40, 20}, few, false, false},
		{"many resources, 40x20", [2]int{40, 20}, many, false, false},
		{"no list, 40x20", [2]int{40, 20}, nil, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cols, rows := tc.smallest[0], tc.smallest[1]
			for size, want := range map[[2]int]bool{{cols, rows}: true, {cols - 1, rows}: !tc.oneColumnLessClips, {cols, rows - 1}: !tc.oneRowLessClips} {
				if confirms, _ := pruneConfirmEnterOnDelete(size[0], size[1], tc.resources); confirms != want {
					t.Errorf("%dx%d confirms = %t, want %t", size[0], size[1], confirms, want)
				}
			}
		})
	}
}

func pruneConfirmScrolledToTheEnd(size [2]int, resources int) (*Model, *model.PruneConfirmState) {
	m, st := pruneConfirmDialog(size[0], size[1], model.PruneDialogReady)
	st.Review.Resources = pruneConfirmLongNames(resources)
	st.Scroll = m.pruneDialogLayout(st).maxScroll()
	return m, st
}

func TestPruneConfirmModal_EveryKeyWorksWhenTheScrolledListGotShorter(t *testing.T) {
	small := [2]int{40, 20}
	cases := []struct {
		name          string
		before, after [2]int
		resourcesLeft int
	}{
		{"wider window", small, [2]int{80, 24}, 30},
		{"much wider window", small, [2]int{120, 40}, 30},
		{"wider window of the same height", small, [2]int{100, 20}, 30},
		{"wider window, position still inside the list", [2]int{80, 24}, [2]int{120, 30}, 30},
		{"window that shows the whole list", small, [2]int{120, 90}, 30},
		{"fewer resources", small, small, 8},
		{"1 resource", small, small, 1},
	}
	for _, tc := range cases {
		for _, key := range []string{"k", "up", "j", "down", "h", "l", "tab", "enter", "y", "esc", "q"} {
			t.Run(tc.name+" "+key, func(t *testing.T) {
				m, st := pruneConfirmScrolledToTheEnd(tc.before, 30)
				st.Review.Resources = pruneConfirmLongNames(tc.resourcesLeft)
				m.state.Terminal.Cols, m.state.Terminal.Rows = tc.after[0], tc.after[1]
				want, _ := pruneConfirmScrolledToTheEnd(tc.after, tc.resourcesLeft)
				if got := m.renderPruneConfirmModal(); got != want.renderPruneConfirmModal() {
					t.Fatalf("want the end of the list, got\n%s", stripANSI(got))
				}

				pruneConfirmPress(m, key)
				pruneConfirmPress(want, key)

				if got := m.renderPruneConfirmModal(); got != want.renderPruneConfirmModal() {
					t.Errorf("want the same as from the end of the list, got\n%s", stripANSI(got))
				}
			})
		}
	}
}

func TestPruneConfirmModal_ShowsNoNameInPart(t *testing.T) {
	for _, size := range [][2]int{{100, 30}, {80, 24}, {40, 20}} {
		for name, failure := range map[string]model.PruneFailure{"no error": {}, "forbidden": pruneConfirmForbidden()} {
			t.Run(fmt.Sprintf("%dx%d %s", size[0], size[1], name), func(t *testing.T) {
				m, st := pruneConfirmDialog(size[0], size[1], model.PruneDialogReady)
				st.Review.Resources, st.Failure = pruneConfirmLongNames(30), failure
				height := lipgloss.Height(m.renderPruneConfirmModal())

				for _, key := range append(slices.Repeat([]string{"j"}, 40), slices.Repeat([]string{"k"}, 40)...) {
					modal := stripANSI(m.renderPruneConfirmModal())
					shown := pruneConfirmWithoutLayout(modal)
					for i := len(st.Review.Resources) - 1; i > 0; i-- {
						r := st.Review.Resources[i]
						shown = strings.ReplaceAll(shown, r.Kind+r.Namespace+"/"+r.Name, "")
					}
					if strings.Contains(shown, "ConfigMap") || strings.Contains(shown, "service") {
						t.Fatalf("a name is shown in part:\n%s", modal)
					}
					if got := lipgloss.Height(modal); got != height {
						t.Fatalf("the dialog went from %d to %d rows while it scrolled", height, got)
					}
					pruneConfirmPress(m, key)
				}
				if st.Scroll != 0 {
					t.Errorf("scroll = %d after as many k as j", st.Scroll)
				}
			})
		}
	}
}

func TestPruneConfirmModal_ANameLongerThanTheRoomCanBeReadLineByLine(t *testing.T) {
	m, st := pruneConfirmDialog(40, 20, model.PruneDialogReady)
	var words []string
	for i := range 28 {
		words = append(words, fmt.Sprintf("part%03d.x", i))
	}
	st.Review.Resources = []model.PrunedResource{{Kind: "Secret", Name: strings.Join(words, "")}, {Kind: "Secret", Name: "last"}}
	missing := map[string]bool{"last": true}
	for _, word := range words {
		missing[word] = true
	}

	for range 40 {
		shown := pruneConfirmWithoutLayout(stripANSI(m.renderPruneConfirmModal()))
		for word := range missing {
			if strings.Contains(shown, word) {
				delete(missing, word)
			}
		}
		pruneConfirmPress(m, "j")
	}

	if len(missing) > 0 {
		t.Errorf("never shown: %v", missing)
	}
}

func TestPruneConfirmModal_WithoutAListItClaimsNoCount(t *testing.T) {
	m, st := pruneConfirmDialog(100, 30, model.PruneDialogReady)
	st.Review.Resources = nil

	out := stripANSI(m.renderPruneConfirmModal())

	for _, claim := range []string{"Delete", "marks", "0 resources"} {
		if strings.Contains(out, claim) {
			t.Errorf("the dialog claims %q:\n%s", claim, out)
		}
	}
	if !strings.Contains(pruneConfirmWithoutLayout(out), pruneConfirmWithoutLayout(pruneWaitMessage)) {
		t.Errorf("the message of Argo CD is missing:\n%s", out)
	}
}

func TestPruneConfirmModal_NamesTheAppWithItsNamespaceAndWhoStartedTheSync(t *testing.T) {
	cases := map[string]struct {
		edit func(m *Model, st *model.PruneConfirmState)
		want string
	}{
		"you":               {func(*Model, *model.PruneConfirmState) {}, "sync started 3 minutes ago by you"},
		"someone else":      {func(m *Model, _ *model.PruneConfirmState) { m.currentUsername = "bob" }, "3 minutes ago by alice"},
		"auto-sync":         {func(_ *Model, st *model.PruneConfirmState) { st.Review.InitiatedBy, st.Review.Automated = "", true }, "3 minutes ago by auto-sync"},
		"unknown initiator": {func(m *Model, st *model.PruneConfirmState) { m.currentUsername, st.Review.InitiatedBy = "", "" }, "sync started 3 minutes ago Argo CD marks"},
		"no namespace":      {func(_ *Model, st *model.PruneConfirmState) { st.Target.AppNamespace = nil }, "Confirm prune in shop?"},
		"one resource":      {func(_ *Model, st *model.PruneConfirmState) { st.Review.Resources = st.Review.Resources[:1] }, "Argo CD marks 1 resource for deletion:"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			m, st := pruneConfirmDialog(100, 30, model.PruneDialogReady)
			tc.edit(m, st)
			if out := stripANSI(m.renderPruneConfirmModal()); !strings.Contains(pruneConfirmWithoutLayout(out), pruneConfirmWithoutLayout(tc.want)) {
				t.Errorf("%q is missing:\n%s", tc.want, out)
			}
		})
	}
}

func TestPruneConfirmModal_TheFocusedButtonHasTheAccentColour(t *testing.T) {
	v11PinTheme(t)
	accent := func(label string) string {
		return newConfirmButtonStyles(outOfSyncColor).active.Padding(0, 1).Render(label)
	}
	m, st := pruneConfirmDialog(100, 30, model.PruneDialogReady)
	for focused, labels := range map[bool][2]string{false: {"Cancel", "Delete 3"}, true: {"Delete 3", "Cancel"}} {
		st.DeleteFocused = focused
		out := m.renderPruneConfirmModal()
		if !strings.Contains(out, accent(labels[0])) || strings.Contains(out, accent(labels[1])) {
			t.Errorf("delete focused %t: want only %s in the accent colour", focused, labels[0])
		}
	}
}

func TestPruneConfirmModal_IsNeverHiddenBehindAnotherOverlay(t *testing.T) {
	m, _ := pruneConfirmDialog(100, 30, model.PruneDialogReady)
	m.state.Navigation.View = model.ViewTree
	m.treeLoading = true
	m.state.Modals.ConfirmSyncLoading = true
	m.state.Modals.ChangelogLoading = true

	if screen := pruneConfirmScreen(m); !strings.Contains(screen, "Confirm prune in argocd/shop?") {
		t.Errorf("the dialog takes the keys but is not on the screen:\n%s", screen)
	}
}

func TestPruneConfirmModal_TinyTerminalsDoNotPanic(t *testing.T) {
	steps := []model.PruneDialogStep{model.PruneDialogLoading, model.PruneDialogReady, model.PruneDialogConfirming, model.PruneDialogStopped}
	for _, size := range [][2]int{{40, 8}, {16, 24}, {16, 12}, {8, 6}, {4, 3}, {1, 1}, {0, 0}} {
		for _, step := range steps {
			for _, count := range []int{0, 1, 8} {
				t.Run(fmt.Sprintf("%dx%d %s %d", size[0], size[1], step, count), func(t *testing.T) {
					m, st := pruneConfirmDialog(size[0], size[1], step)
					st.Failure = pruneConfirmForbidden()
					st.Review.Resources = pruneConfirmLongNames(8)[:count]
					_ = m.View()
					pruneConfirmPress(m, "j", "j", "k")
					_ = m.View()
				})
			}
		}
	}
}

func TestPruneConfirmModal_ConfirmsNothingThatDoesNotFitOnTheScreen(t *testing.T) {
	for size, wantRequest := range map[[2]int]bool{{40, 8}: false, {16, 24}: false, {40, 20}: true} {
		m, st := pruneConfirmDialog(size[0], size[1], model.PruneDialogReady)

		cmd := pruneConfirmPress(m, "h", "enter")

		if (cmd != nil) != wantRequest {
			t.Errorf("%v: request sent = %t, want %t", size, cmd != nil, wantRequest)
		}
		if !wantRequest && (st.Step != model.PruneDialogReady || st.Failure != pruneWindowTooSmall) {
			t.Errorf("%v: dialog = %+v, want it to ask for a larger window", size, st)
		}
	}
}

func TestPruneConfirmModal_WithoutStateShowsNothing(t *testing.T) {
	m := buildBaseModel(100, 30)
	if out := m.renderPruneConfirmModal(); out != "" {
		t.Errorf("got %q", out)
	}
}
