package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/darksworm/argonaut/pkg/config"
	"github.com/darksworm/argonaut/pkg/model"
)

func (target loginTarget) serverIn(cfg *config.ArgoCLIConfig) (*model.Server, error) {
	server, err := cfg.ToServerConfigForContext(target.contextName)
	if err != nil {
		return nil, err
	}
	if isPortForward, _ := cfg.IsContextPortForward(target.contextName); !isPortForward {
		return server, nil
	}
	if !target.tunnelled {
		return nil, fmt.Errorf("context %q uses port-forward mode now, restart Argonaut to use it", target.contextName)
	}
	if target.kubeContext == "" {
		return nil, errors.New("the Kubernetes context of the tunnel is unknown, so argocd could log in to another cluster")
	}
	return tunnelWithToken(*target.running, server.Token), nil
}

func tunnelWithToken(tunnel model.Server, token string) *model.Server {
	tunnel.Token = token
	return &tunnel
}

func withoutToken(server *model.Server) model.Server {
	return *tunnelWithToken(*server, "")
}

func sameConnection(a, b *model.Server) bool {
	return withoutToken(a) == withoutToken(b)
}

func sameArgoCD(a, b model.Server) bool {
	return addressWithoutScheme(a) == addressWithoutScheme(b)
}

func addressWithoutScheme(server model.Server) string {
	address := addressOf(server)
	if _, rest, hasScheme := strings.Cut(address, "://"); hasScheme {
		return rest
	}
	return address
}

func addressOf(server model.Server) string {
	rootPath := strings.Trim(server.GrpcWebRootPath, "/")
	if rootPath == "" {
		return server.BaseURL
	}
	return server.BaseURL + "/" + rootPath
}
