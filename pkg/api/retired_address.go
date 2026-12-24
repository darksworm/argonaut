package api

import (
	"sync"

	apperrors "github.com/darksworm/argonaut/pkg/errors"
)

var retiredAddresses sync.Map

func MoveTunnel(from, to string) {
	if from == to {
		return
	}
	retiredAddresses.Store(from, true)
	retiredAddresses.Delete(to)
}

func refuseRetiredAddress(baseURL string) error {
	if _, retired := retiredAddresses.Load(baseURL); !retired {
		return nil
	}
	return apperrors.New(apperrors.ErrorInternal, "TUNNEL_MOVED", "The tunnel to Argo CD moved to another port").
		WithContext("url", baseURL)
}
