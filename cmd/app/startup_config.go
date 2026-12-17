package main

import (
	"fmt"
	"time"

	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
)

// startupConfig is the Argonaut config a session starts with.
type startupConfig struct {
	cfg         *config.ArgonautConfig
	existed     bool  // the config file was there before this launch
	loadErr     error // the file could not be read or parsed; cfg holds defaults
	pinClusters bool  // cfg.DefaultView was pinned to "clusters" for an upgrading user
}

// loadStartupConfig loads the config file. When the file cannot be read, it
// falls back to defaults and decides nothing that would need saving.
func loadStartupConfig() startupConfig {
	s := startupConfig{existed: config.ConfigFileExists()}
	cfg, err := config.LoadArgonautConfig()
	if err != nil {
		cblog.With("component", "app").Warn("Could not load config, using defaults", "err", err)
		s.cfg, s.loadErr = config.GetDefaultConfig(), err
		return s
	}
	s.cfg = cfg
	// Pin the old clusters default for users upgrading from a version where
	// clusters was the built-in default view, so the upgrade doesn't change
	// their startup view.
	s.pinClusters = shouldPinClustersView(cfg, s.existed)
	if s.pinClusters {
		cfg.DefaultView = "clusters"
	}
	return s
}

// applyStartupConfig runs the what's-new check for version and saves what
// startup changed. With an unreadable config file it saves nothing and
// warns the user instead.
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
	// Saved after the version save above so the explanatory comment isn't
	// clobbered by its full-file rewrite.
	if s.pinClusters {
		if err := config.SaveArgonautConfigWithDefaultViewComment(s.cfg); err != nil {
			cblog.With("component", "app").Warn("Could not pin default_view", "err", err)
		}
	}
}

// noteVersionSeen records version as last seen and reports whether it
// changed. An existing user who had not seen version gets the what's-new
// notice; a fresh install does not.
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

// modeAfterAppsLoad is the mode the first apps load leads to: the startup
// warning modal when one is pending, otherwise normal mode.
func (m *Model) modeAfterAppsLoad() model.Mode {
	if m.state.Modals.DefaultViewWarning != nil || m.state.Modals.ConfigLoadWarning != nil {
		return model.ModeDefaultViewWarning
	}
	return model.ModeNormal
}
