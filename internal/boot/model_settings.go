package boot

import (
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/provider"
	"fmt"
)

func runtimeModelContinuationReader(root, modelName string, old *config.Config, externalResolvers ...provider.Resolver) func() error {
	return func() error {
		for _, resolver := range externalResolvers {
			if resolver != nil {
				return fmt.Errorf("external model routes cannot verify continued credential access; apply the new settings first")
			}
		}
		current, err := config.LoadModelRuntimeSnapshot(root, modelName)
		if err != nil {
			return err
		}
		return config.ValidateModelRuntimeContinuation(old, current)
	}
}

func runtimeModelSettingsReader(root, modelName, modelRef string) func() (string, error) {
	return func() (string, error) {
		current, err := config.LoadModelRuntimeSnapshot(root, modelName)
		if err != nil {
			return "", err
		}
		return current.ModelRuntimeFingerprint(modelRef), nil
	}
}

func runtimeImageCapabilityReader(root, modelName, snapshot string) func() bool {
	return func() bool {
		current, err := config.LoadForRootReadOnly(root)
		if err != nil {
			return false
		}
		return config.ModelCapabilitySnapshot(current, config.NewModelCapabilityResolver()) != snapshot
	}
}
