package main

import (
	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/services"
)

const lastClustersDefaultVersion = "2.17.2"

func shouldPinClustersView(cfg *config.ArgonautConfig, configExisted bool) bool {
	if !configExisted || cfg.DefaultView != "" {
		return false
	}
	return cfg.LastSeenVersion == "" ||
		!services.IsVersionNewer(cfg.LastSeenVersion, lastClustersDefaultVersion)
}
