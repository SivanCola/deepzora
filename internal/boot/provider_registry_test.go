package boot

import (
	"context"
	"testing"

	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/netclient"
	"github.com/SivanCola/deepzora/internal/provider"
)

type registryStubProvider string

func (p registryStubProvider) Name() string { return string(p) }
func (p registryStubProvider) Stream(context.Context, provider.Request) (<-chan provider.Chunk, error) {
	return nil, nil
}

func TestLocalProviderResolverUsesInstanceFactoryRegistry(t *testing.T) {
	const kind = "boot-instance-registry-test"
	ra := provider.NewRegistry()
	rb := provider.NewRegistry()
	ra.Register(kind, func(provider.Config) (provider.Provider, error) { return registryStubProvider("A"), nil })
	rb.Register(kind, func(provider.Config) (provider.Provider, error) { return registryStubProvider("B"), nil })
	cfg := config.Default()
	cfg.DefaultModel = "m/x"
	cfg.Providers = []config.ProviderEntry{{Name: "m", Kind: kind, Model: "x", Models: []string{"x"}, BaseURL: "http://127.0.0.1:1/v1"}}
	resolve := func(registry *provider.Registry) (provider.Provider, error) {
		return NewLocalProviderResolverWithCapabilitiesAndRegistry(cfg, netclient.ProxySpec{Mode: netclient.ModeOff}, nil, registry).Resolve(provider.Selection{Ref: "m/x"})
	}
	pa, err := resolve(ra)
	if err != nil || pa.Name() != "A" {
		t.Fatalf("registry A provider = %v, %v", pa, err)
	}
	pb, err := resolve(rb)
	if err != nil || pb.Name() != "B" {
		t.Fatalf("registry B provider = %v, %v", pb, err)
	}
	if _, err := resolve(nil); err == nil {
		t.Fatal("default registry unexpectedly contained instance-only kind")
	}
}
