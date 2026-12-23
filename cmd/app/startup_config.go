package main

import (
	"fmt"
	"time"

	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
)

type startupConfig struct {
	cfg         *config.ArgonautConfig
	existed     bool
	loadErr     error
	pinClusters bool
}

func loadStartupConfig() startupConfig {
	s := startupConfig{existed: config.ConfigFileExists()}
	cfg, err := config.LoadArgonautConfig()
	if err != nil {
		cblog.With("component", "app").Warn("Could not load config, using defaults", "err", err)
		s.cfg, s.loadErr = config.GetDefaultConfig(), err
		return s
	}
	s.cfg = cfg
	s.pinClusters = shouldPinClustersView(cfg, s.existed)
	if s.pinClusters {
		cfg.DefaultView = "clusters"
	}
	return s
}

func (m *Model) applyStartupConfig(s startupConfig, version string) {
	if s.loadErr != nil {
		warning := fmt.Sprintf("%q\n%v\nFalling back to defaults. Argonaut saves nothing to this file until you fix it.",
			config.GetArgonautConfigPath(), s.loadErr)
		m.state.Modals.ConfigLoadWarning = &warning
		return
	}
	if version != "dev" && m.noteVersionSeen(s, version) {
		if err := config.SaveArgonautConfig(s.cfg); err != nil {
			cblog.With("component", "app").Warn("Could not save last seen version", "err", err)
		}
	}
	if s.pinClusters {
		if err := config.SaveArgonautConfigWithDefaultViewComment(s.cfg); err != nil {
			cblog.With("component", "app").Warn("Could not pin default_view", "err", err)
		}
	}
}

func (m *Model) noteVersionSeen(s startupConfig, version string) bool {
	if s.cfg.LastSeenVersion == version {
		return false
	}
	if s.existed {
		m.state.UI.ShowWhatsNew = true
		now := time.Now()
		m.state.UI.WhatsNewShownAt = &now
	}
	s.cfg.LastSeenVersion = version
	return true
}

func (m *Model) modeAfterAppsLoad() model.Mode {
	if m.state.Modals.DefaultViewWarning != nil || m.state.Modals.ConfigLoadWarning != nil {
		return model.ModeDefaultViewWarning
	}
	return model.ModeNormal
}
