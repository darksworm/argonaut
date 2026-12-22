package main

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/theme"
)

func TestS5_SelectedTreeRowUnderAModalKeepsNoStatusHue(t *testing.T) {
	m := buildBaseModel(100, 24)
	m.state.Navigation.View = model.ViewTree
	healthy := "Healthy"
	m.treeView.ApplyTheme(theme.Default())
	m.treeView.UpsertAppTree("demo", &api.ResourceTree{Nodes: []api.ResourceNode{
		{UID: "d1", Kind: "Deployment", Name: "web", Status: "OutOfSync", Health: &api.ResourceHealth{Status: &healthy}},
	}})
	m.treeView.SetSelectedIndex(1)
	m.treeView.ToggleSelection()
	m.treeView.SetDesaturateMode(true)

	dimmed := desaturateANSI(m.renderTreePanel(12, m.state.Terminal.Cols))

	palette := theme.Default()
	want := lipgloss.NewStyle().Foreground(palette.DarkBG).Background(palette.SelectedBG).Render("(Healthy, OutOfSync)")
	if !strings.Contains(dimmed, want) {
		t.Errorf("the selected row does not show its status as %q:\n%s", want, dimmed)
	}
}
