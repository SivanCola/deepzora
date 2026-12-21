//go:build windows

package service

import (
	"github.com/SivanCola/deepzora/desktop/internal/instanceidentity"
	"github.com/SivanCola/deepzora/internal/config"
	"os"
)

func startUpdateEndpoint() (func(), error) {
	if !hostRPCRequested(os.Args[1:]) {
		return func() {}, nil
	}
	return instanceidentity.ListenEndpoint(instanceidentity.ForHome(config.DeepzoraHomeDir()))
}
