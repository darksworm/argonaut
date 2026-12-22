package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/darksworm/argonaut/pkg/model"
)

func s3LongAppList(size tandemSize, mode string) *Model {
	m := tandemSized(size)
	m.state.Navigation.View = model.ViewApps
	m.state.Apps = nil
	for i := range 2 * size.rows {
		m.state.Apps = append(m.state.Apps, model.App{Name: fmt.Sprintf("s3-app-%03d", i), Sync: "Synced", Health: "Healthy"})
	}
	m.state.Index = model.BuildAppIndex(m.state.Apps)
	tandemEnterMode(m, mode)
	return m
}

func TestS3_ListViewport_AgainstTheRowsThatAreDrawn(t *testing.T) {
	tandemKeepTheme(t)
	for mode, hidden := range map[string]int{"normal": 0, "search": 2, "command": 2} {
		for _, size := range tandemSizes {
			t.Run(mode+"/"+size.String(), func(t *testing.T) {
				m := s3LongAppList(size, mode)

				drawn := strings.Count(strings.Join(tandemPlainView(m), "\n"), "s3-app-")

				if drawn < 10 {
					t.Fatalf("only %d app rows are drawn", drawn)
				}
				if got := m.listViewportHeight() - drawn; got != hidden {
					t.Errorf("the viewport counts %d rows more than the %d drawn, want %d", got, drawn, hidden)
				}
			})
		}
	}
}
