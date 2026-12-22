package main

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/theme"
)

func v11KeepTheme(t *testing.T) {
	t.Helper()
	restoreColorsAndStyles, palette := v2SaveGlobals(), currentPalette
	t.Cleanup(func() {
		restoreColorsAndStyles()
		currentPalette = palette
	})
}

func v11PinTheme(t *testing.T) {
	t.Helper()
	v11KeepTheme(t)
	applyTheme(theme.Default())
}

func v11Model(cols, rows int) *Model {
	m := NewModel(nil)
	m.ready = true
	m.state.Terminal.Cols = cols
	m.state.Terminal.Rows = rows
	m.state.Mode = model.ModeNormal
	m.state.Modals = model.ModalState{}
	m.state.Diff = nil
	m.state.Navigation.View = model.ViewApps
	m.state.UI.Sort = model.DefaultSortConfig()
	m.state.Apps = charApps()
	return m
}

func v11StatusApps() []model.App {
	return []model.App{
		{Name: "a-synced-healthy", Sync: "Synced", Health: "Healthy", AutoSyncEnabled: true},
		{Name: "b-outofsync-degraded", Sync: "OutOfSync", Health: "Degraded"},
		{Name: "c-unknown-progressing", Sync: "Unknown", Health: "Progressing", AutoSyncEnabled: true},
		{Name: "d-other-missing", Sync: "Other", Health: "Missing"},
		{Name: "e-empty-suspended", Sync: "", Health: "Suspended"},
		{Name: "f-synced-unknown", Sync: "Synced", Health: "Unknown"},
		{Name: "g-synced-empty", Sync: "Synced", Health: ""},
		{Name: "h-日本語アプリ", Sync: "Synced", Health: "Healthy"},
		{Name: "i-" + strings.Repeat("long-name-", 7), Sync: "OutOfSync", Health: "Healthy"},
	}
}

func v11Stripped(raw string) string {
	var b strings.Builder
	for _, line := range strings.Split(stripANSI(raw), "\n") {
		fmt.Fprintf(&b, "|%s|\n", line)
	}
	return b.String()
}

func v11StrippedAndRaw(raw string) string {
	var b strings.Builder
	b.WriteString(v11Stripped(raw))
	for _, line := range strings.Split(raw, "\n") {
		fmt.Fprintf(&b, "raw %q\n", line)
	}
	return b.String()
}

type v11State struct {
	name  string
	setup func(m *Model)
}

const (
	v11FirstWebRow  = 1
	v11SecondWebRow = 2
	v11WorkerRow    = 3
)

func v11SingleAppStates() []v11State {
	return []v11State{
		{"cursor", func(m *Model) { m.state.Navigation.SelectedIdx = 1 }},
		{"selected", func(m *Model) { v11Select(m, 1, "api") }},
		{"cursor_on_selected", func(m *Model) { v11Select(m, 0, "api") }},
		{"cursor_and_other_selected", func(m *Model) { v11Select(m, 2, "api") }},
		{"flash", func(m *Model) { v11Flash(m, 0, "worker") }},
		{"flash_on_cursor", func(m *Model) { v11Flash(m, v11WorkerRow, "worker") }},
		{"flash_on_selected", func(m *Model) { v11Select(m, 0, "worker"); v11Flash(m, 0, "worker") }},
		{"flash_on_cursor_on_selected", func(m *Model) { v11Select(m, v11WorkerRow, "worker"); v11Flash(m, v11WorkerRow, "worker") }},
		{"flash_map_without_the_app", func(m *Model) { v11Flash(m, 0, "gone") }},
	}
}

func v11SameNameStates() []v11State {
	return []v11State{
		{"same_name_cursor_on_first", func(m *Model) { m.state.Navigation.SelectedIdx = v11FirstWebRow }},
		{"same_name_cursor_on_second", func(m *Model) { m.state.Navigation.SelectedIdx = v11SecondWebRow }},
		{"same_name_selected", func(m *Model) { v11Select(m, 0, "web") }},
		{"same_name_selected_cursor_on_first", func(m *Model) { v11Select(m, v11FirstWebRow, "web") }},
		{"same_name_flash", func(m *Model) { v11Flash(m, 0, "web") }},
	}
}

func v11ModalStates() []v11State {
	return []v11State{
		{"modal_over_cursor", func(m *Model) { m.state.Navigation.SelectedIdx = 0 }},
		{"modal_over_selected", func(m *Model) { v11Select(m, 1, "api") }},
		{"modal_over_cursor_on_selected", func(m *Model) { v11Select(m, 0, "api") }},
		{"modal_over_flash", func(m *Model) { v11Flash(m, 0, "worker") }},
		{"modal_over_flash_on_selected", func(m *Model) { v11Select(m, 0, "worker"); v11Flash(m, 0, "worker") }},
	}
}

func v11Select(m *Model, cursor int, app string) {
	m.state.Navigation.SelectedIdx = cursor
	m.state.Selections.AddSelectedApp(charCheckKey(app))
}

func v11Flash(m *Model, cursor int, app string) {
	m.state.Navigation.SelectedIdx = cursor
	m.state.UI.RefreshFlashApps = map[string]bool{app: true}
}

func v11OpenConfirmSync(m *Model) {
	m.state.Mode = model.ModeConfirmSync
	m.state.Modals.ConfirmTarget = charStr("api")
}

func v11RequireBright(t *testing.T, m *Model) {
	t.Helper()
	if m.willDesaturateBase() {
		t.Fatal("the scenario needs a list without a dimming modal, but one is open")
	}
}

func v11RequireDimmed(t *testing.T, m *Model) {
	t.Helper()
	if !m.willDesaturateBase() {
		t.Fatal("the scenario needs a list under a dimming modal, but none is open")
	}
}

func TestChar_V11_RowStates(t *testing.T) {
	v11PinTheme(t)
	for _, state := range append(v11SingleAppStates(), v11SameNameStates()...) {
		t.Run(state.name, func(t *testing.T) {
			wide, narrow := v11Model(100, 30), v11Model(40, 24)
			state.setup(wide)
			state.setup(narrow)
			v11RequireBright(t, wide)
			got := "100x30\n" + v11StrippedAndRaw(wide.renderListView(7)) + "40x24\n" + v11Stripped(narrow.renderListView(7))
			compareWithGolden(t, "char_v11_row_"+state.name, got)
		})
	}
}

func TestChar_V11_RowStatesUnderDimmingModal(t *testing.T) {
	v11PinTheme(t)
	for _, state := range v11ModalStates() {
		t.Run(state.name, func(t *testing.T) {
			wide, narrow := v11Model(100, 30), v11Model(40, 24)
			state.setup(wide)
			state.setup(narrow)
			v11OpenConfirmSync(wide)
			v11OpenConfirmSync(narrow)
			v11RequireDimmed(t, wide)
			got := "100x30\n" + v11StrippedAndRaw(wide.renderListView(7)) + "40x24\n" + v11Stripped(narrow.renderListView(7))
			compareWithGolden(t, "char_v11_row_"+state.name, got)
		})
	}
}

func TestChar_V11_Statuses(t *testing.T) {
	v11PinTheme(t)
	wide, narrow := v11Model(100, 30), v11Model(40, 24)
	wide.state.Apps, narrow.state.Apps = v11StatusApps(), v11StatusApps()
	wide.state.Navigation.SelectedIdx = 8
	v11RequireBright(t, wide)
	got := "100x30\n" + v11StrippedAndRaw(wide.renderListView(12)) + "40x24\n" + v11Stripped(narrow.renderListView(12))
	compareWithGolden(t, "char_v11_statuses", got)
}

func TestChar_V11_StatusesOnSelectedRows(t *testing.T) {
	v11PinTheme(t)
	m := v11Model(100, 30)
	m.state.Apps = v11StatusApps()
	for _, app := range m.state.Apps {
		m.state.Selections.AddSelectedApp(app.Name)
	}
	v11RequireBright(t, m)
	compareWithGolden(t, "char_v11_statuses_selected", v11StrippedAndRaw(m.renderListView(12)))
}

func v11HeaderSorts() []model.SortConfig {
	var sorts []model.SortConfig
	for _, field := range []model.SortField{model.SortFieldName, model.SortFieldSync, model.SortFieldHealth, "", "kind"} {
		sorts = append(sorts, model.SortConfig{Field: field, Direction: model.SortAsc}, model.SortConfig{Field: field, Direction: model.SortDesc})
	}
	return sorts
}

func TestChar_V11_HeaderSortMarker(t *testing.T) {
	v11PinTheme(t)
	var b strings.Builder
	for _, sort := range v11HeaderSorts() {
		wide, narrow := v11Model(100, 30), v11Model(40, 24)
		wide.state.UI.Sort, narrow.state.UI.Sort = sort, sort
		fmt.Fprintf(&b, "sort %q %q\n", sort.Field, sort.Direction)
		b.WriteString("100x30\n" + v11StrippedAndRaw(wide.renderListHeader()))
		b.WriteString("40x24\n" + v11Stripped(narrow.renderListHeader()))
	}
	compareWithGolden(t, "char_v11_header_sort", b.String())
}

func TestChar_V11_AppsHeaderAndRowPerTerminalWidth(t *testing.T) {
	v11PinTheme(t)
	var b strings.Builder
	for _, cols := range []int{0, 14, 15, 16, 17, 18, 19, 40, 50, 51, 52, 55, 56, 57, 100} {
		m := v11Model(cols, 24)
		app := model.App{Name: "payments-api", Sync: "OutOfSync", Health: "Progressing", AutoSyncEnabled: true}
		header, row, activeRow := m.renderListHeader(), m.renderAppRow(app, false), m.renderAppRow(app, true)
		fmt.Fprintf(&b, "cols=%d header=%d row=%d active=%d\n", cols, lipgloss.Width(header), lipgloss.Width(row), lipgloss.Width(activeRow))
		fmt.Fprintf(&b, "  header %q\n  row    %q\n  active %q\n", header, row, activeRow)
	}
	compareWithGolden(t, "char_v11_apps_per_width", b.String())
}

func TestChar_V11_SimpleHeaderPerTerminalWidth(t *testing.T) {
	v11PinTheme(t)
	var b strings.Builder
	for _, cols := range []int{0, 6, 7, 9, 10, 11, 40, 100} {
		m := v11Model(cols, 24)
		m.state.Navigation.View = model.ViewClusters
		header := m.renderListHeader()
		fmt.Fprintf(&b, "cols=%d width=%d %q\n", cols, lipgloss.Width(header), header)
	}
	compareWithGolden(t, "char_v11_simple_header_per_width", b.String())
}

func TestChar_V11_ListPerTerminalWidth(t *testing.T) {
	v11PinTheme(t)
	var b strings.Builder
	for _, cols := range []int{0, 2, 6, 10, 14, 15, 16, 17, 50, 51, 56} {
		m := v11Model(cols, 24)
		m.state.Navigation.SelectedIdx = 1
		fmt.Fprintf(&b, "cols=%d\n%s", cols, v11Stripped(m.renderListView(6)))
	}
	compareWithGolden(t, "char_v11_list_per_width", b.String())
}

func v11OddCellApps() []model.App {
	return []model.App{
		{Name: "long-statuses", Sync: "OutOfSyncForAWhile", Health: "ProgressingForAWhile"},
		{Name: "wide-runes-in-statuses", Sync: "日本語日本語日本語", Health: "日本語日本語日本語"},
		{Name: "日本語アプリの名前", Sync: "Synced", Health: "Healthy"},
		{Name: "tab\tin-name", Sync: "Synced", Health: "Healthy"},
		{Name: "tab-in-sync", Sync: "Syn\tced", Health: "Healthy"},
		{Name: "tab-in-health", Sync: "Synced", Health: "Heal\tthy"},
		{Name: "newline-in-health", Sync: "Synced", Health: "Heal\nthy"},
		{Name: "newline-in-long-sync", Sync: "Syn\nced-and-more-text", Health: "Healthy"},
		{Name: "newline-in-long-health", Sync: "Synced", Health: "Heal\nthy-and-more-text"},
		{Name: strings.Repeat("n", 54), Sync: "Synced", Health: "Healthy"},
		{Name: strings.Repeat("n", 55), Sync: "Synced", Health: "Healthy"},
		{Name: "", Sync: "Synced", Health: "Healthy"},
	}
}

func v11OddCellRows(app model.App, cols int) string {
	plain, flashing := v11Model(cols, 24), v11Model(cols, 24)
	flashing.state.UI.RefreshFlashApps = map[string]bool{app.Name: true}
	var b strings.Builder
	fmt.Fprintf(&b, "%q sync=%q health=%q cols=%d\n", app.Name, app.Sync, app.Health, cols)
	fmt.Fprintf(&b, "  plain  %q\n", plain.renderAppRow(app, false))
	fmt.Fprintf(&b, "  cursor %q\n", plain.renderAppRow(app, true))
	fmt.Fprintf(&b, "  flash  %q\n", flashing.renderAppRow(app, false))
	return b.String()
}

func TestChar_V11_OddCells(t *testing.T) {
	v11PinTheme(t)
	var b strings.Builder
	for _, app := range v11OddCellApps() {
		b.WriteString(v11OddCellRows(app, 100))
	}
	for _, cols := range []int{16, 17, 18, 19, 20, 50, 51, 56} {
		b.WriteString(v11OddCellRows(model.App{Name: "日本語アプリの名前", Sync: "Synced", Health: "Healthy"}, cols))
	}
	compareWithGolden(t, "char_v11_odd_cells", b.String())
}

type v11WindowCase struct {
	what                         string
	total, offset, cursor, avail int
	want                         string
}

func v11WindowCases() []v11WindowCase {
	return []v11WindowCase{
		{"no items", 0, 0, 0, 7, "empty box of 8 lines"},
		{"fewer items than rows", 3, 0, 1, 7, "n00 [n01] n02 +2 blank"},
		{"as many items as rows", 5, 0, 4, 7, "n00 n01 n02 n03 [n04]"},
		{"cursor at the top", 12, 0, 0, 7, "[n00] n01 n02 n03 n04"},
		{"cursor in the middle", 12, 4, 6, 7, "n04 n05 [n06] n07 n08"},
		{"cursor at the end", 12, 7, 11, 7, "n07 n08 n09 n10 [n11]"},
		{"cursor above the window", 12, 4, 0, 7, "n04 n05 n06 n07 n08"},
		{"offset 1 past the last page", 12, 8, 11, 7, "n07 n08 n09 n10 [n11]"},
		{"offset far past the last page", 12, 40, 11, 7, "n07 n08 n09 n10 [n11]"},
		{"offset set, all items fit", 5, 3, 4, 7, "n00 n01 n02 n03 [n04]"},
		{"offset set, rows to spare", 3, 2, 0, 7, "[n00] n01 n02 +2 blank"},
		{"cursor below 0", 12, 0, -3, 7, "[n00] n01 n02 n03 n04"},
		{"cursor 1 beyond the end", 12, 7, 12, 7, "n07 n08 n09 n10 [n11]"},
		{"cursor far beyond the end", 3, 0, 99, 7, "n00 n01 [n02] +2 blank"},
		{"1 item", 1, 0, 0, 7, "[n00] +4 blank"},
		{"0 rows available", 12, 0, 0, 0, "[n00] n01"},
		{"1 row available", 12, 0, 0, 1, "[n00] n01"},
		{"4 rows available", 12, 0, 0, 4, "[n00] n01"},
		{"5 rows available", 12, 0, 0, 5, "[n00] n01 n02"},
		{"no items, 0 rows available", 0, 0, 0, 0, "empty box of 3 lines"},
	}
}

func v11ShowApps(m *Model, names []string) {
	m.state.Navigation.View = model.ViewApps
	m.state.Apps = nil
	for _, name := range names {
		m.state.Apps = append(m.state.Apps, model.App{Name: name, Sync: "Synced", Health: "Healthy"})
	}
}

func v11ShowContexts(m *Model, names []string) {
	m.state.Navigation.View = model.ViewContexts
	m.state.ContextNames = names
}

func v11ScrollTo(m *Model, offset int) {
	m.listNav.SetItemCount(100)
	m.listNav.SetViewportHeight(1)
	m.listNav.SetCursor(offset)
}

func v11WindowSummary(list string) string {
	lines := strings.Split(list, "\n")
	if !strings.Contains(list, "NAME") {
		return fmt.Sprintf("empty box of %d lines", len(lines))
	}
	var parts []string
	blank := 0
	for _, line := range lines[2 : len(lines)-1] {
		name := strings.Trim(strings.SplitN(stripANSI(line), " V ", 2)[0], "│ ")
		switch {
		case name == "":
			blank++
		case strings.Contains(line, styleOpening(selectedStyle.Render)):
			parts = append(parts, "["+name+"]")
		default:
			parts = append(parts, name)
		}
	}
	if blank > 0 {
		parts = append(parts, fmt.Sprintf("+%d blank", blank))
	}
	return strings.Join(parts, " ")
}

func v11CheckWindow(t *testing.T, c v11WindowCase, show func(m *Model, names []string)) {
	t.Helper()
	m := v11Model(100, 30)
	var names []string
	for i := range c.total {
		names = append(names, fmt.Sprintf("n%02d", i))
	}
	show(m, names)
	v11ScrollTo(m, c.offset)
	m.state.Navigation.SelectedIdx = c.cursor
	if got := v11WindowSummary(m.renderListView(c.avail)); got != c.want {
		t.Errorf("%s: got %q, want %q", c.what, got, c.want)
	}
}

func TestChar_V11_WindowOfApps(t *testing.T) {
	v11PinTheme(t)
	for _, c := range v11WindowCases() {
		v11CheckWindow(t, c, v11ShowApps)
	}
}

func TestChar_V11_WindowOfSimpleList(t *testing.T) {
	v11PinTheme(t)
	for _, c := range v11WindowCases() {
		v11CheckWindow(t, c, v11ShowContexts)
	}
}

func v11AppsWithAppSets() []model.App {
	apps := charApps()
	apps[0].ApplicationSet = charStr("storefront")
	apps[2].ApplicationSet = charStr("batch-jobs")
	return apps
}

func TestChar_V11_SimpleViews(t *testing.T) {
	v11PinTheme(t)
	views := []model.View{model.ViewClusters, model.ViewNamespaces, model.ViewProjects, model.ViewApplicationSets, model.ViewContexts}
	for _, view := range views {
		t.Run(string(view), func(t *testing.T) {
			var frames []string
			for _, size := range [][2]int{{100, 30}, {40, 24}} {
				m := v11Model(size[0], size[1])
				m.state.Apps = v11AppsWithAppSets()
				m.state.ContextNames = []string{"prod", "staging"}
				m.state.Navigation.View = view
				m.state.Navigation.SelectedIdx = 1
				frames = append(frames, m.renderListView(7))
			}
			got := "100x30\n" + v11StrippedAndRaw(frames[0]) + "40x24\n" + v11Stripped(frames[1])
			compareWithGolden(t, "char_v11_simple_"+string(view), got)
		})
	}
}

func TestChar_V11_EmptyList(t *testing.T) {
	v11PinTheme(t)
	var b strings.Builder
	for _, view := range []model.View{model.ViewApps, model.ViewContexts, model.ViewTree} {
		for _, size := range [][2]int{{100, 30}, {40, 24}, {1, 24}} {
			m := v11Model(size[0], size[1])
			m.state.Navigation.View = view
			m.state.UI.ActiveFilter = "matches-nothing"
			fmt.Fprintf(&b, "%s %dx%d\n%s", view, size[0], size[1], v11StrippedAndRaw(m.renderListView(4)))
		}
	}
	compareWithGolden(t, "char_v11_empty", b.String())
}
