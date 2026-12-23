package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/services"
)

type l8UpdateService struct {
	services.UpdateService
	checkedAt time.Time
}

func (s *l8UpdateService) CheckForUpdates(string) (*model.UpdateInfo, error) {
	s.checkedAt = time.Now()
	return &model.UpdateInfo{}, nil
}

func TestL8_FirstUpdateCheckLetsStartupLoadForFiveSeconds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		service := &l8UpdateService{}
		m := &Model{config: config.GetDefaultConfig(), updateService: service}
		started := time.Now()

		m.scheduleInitialUpdateCheck()()

		if waited := service.checkedAt.Sub(started); waited != 5*time.Second {
			t.Errorf("the first check ran after %s, want 5s", waited)
		}
	})
}

func TestL8_UpdateServiceHasTheDefaultClientAndAnHourlyInterval(t *testing.T) {
	github := &m4Transport{status: http.StatusOK, body: &m4Body{data: strings.NewReader(`{"tag_name":"v0.0.0"}`)}}
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = github
	m := &Model{}
	m.initializeUpdateService()

	info, err := m.updateService.CheckForUpdates("v1.0.0")

	if err != nil {
		t.Fatal(err)
	}
	if info.CheckIntervalMin != 60 {
		t.Errorf("CheckIntervalMin = %d, want 60", info.CheckIntervalMin)
	}
	want := []string{"GET https://api.github.com/repos/darksworm/argonaut/releases/latest deadline=30s"}
	if !slices.Equal(github.requests, want) {
		t.Errorf("requests = %q, want %q", github.requests, want)
	}
}
