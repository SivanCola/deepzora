package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/SivanCola/deepzora/internal/provider"
)

func TestModelCapabilityResolverAtIsolatesCacheAndCredentialRevision(t *testing.T) {
	globalHome := t.TempDir()
	t.Setenv("DEEPZORA_HOME", globalHome)
	t.Setenv("DEEPZORA_CACHE_HOME", filepath.Join(globalHome, "cache"))
	entry := ProviderEntry{
		Name: "scope", Kind: "openai", Model: "scope-model",
		Models: []string{"scope-model"}, BaseURL: "http://127.0.0.1:9/v1",
	}
	global := NewModelCapabilityResolver()
	global.PutCatalog(entry, []provider.ModelInfo{{
		ID: "scope-model", Name: "GlobalCachedModel",
		InputModalities: []provider.ModelModality{provider.ModalityText, provider.ModalityImage},
	}})
	if got := global.Resolve(&entry); got.ModelInfo.Name != "GlobalCachedModel" || got.State != CapabilitySupported {
		t.Fatalf("global seeded capability = %+v, want supported GlobalCachedModel", got)
	}

	instanceCache := filepath.Join(t.TempDir(), "cache")
	instanceCredentials := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(instanceCredentials, []byte("INSTANCE_SCOPE_KEY=instance-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	revision := CredentialsRevisionAt(instanceCredentials)
	if revision == "missing" || revision == CredentialStoreRevision() {
		t.Fatalf("instance revision %q unexpectedly matched global revision %q", revision, CredentialStoreRevision())
	}
	instance := NewModelCapabilityResolverAt(instanceCache, revision)
	resolved := instance.Resolve(&entry)
	if resolved.ModelInfo.Name == "GlobalCachedModel" || resolved.State != CapabilityUnknown {
		t.Fatalf("instance resolver read global capability cache: %+v", resolved)
	}
	if EffectiveVisionWithResolver(&entry, instance) {
		t.Fatal("instance vision resolution used global image-capable cache")
	}
	if !EffectiveVision(&entry) {
		t.Fatal("legacy vision resolution did not use global cache")
	}

	instance.PutCatalog(entry, []provider.ModelInfo{{
		ID: "scope-model", Name: "InstanceCachedModel",
		InputModalities: []provider.ModelModality{provider.ModalityText},
	}})
	reloaded := NewModelCapabilityResolverAt(instanceCache, revision)
	if got := reloaded.Resolve(&entry); got.ModelInfo.Name != "InstanceCachedModel" || got.State != CapabilityUnsupported {
		t.Fatalf("instance cache reload = %+v, want unsupported InstanceCachedModel", got)
	}
	if got := NewModelCapabilityResolver().Resolve(&entry); got.ModelInfo.Name != "GlobalCachedModel" || got.State != CapabilitySupported {
		t.Fatalf("global cache was modified by instance resolver: %+v", got)
	}
	if got := NewModelCapabilityResolverAt("", "").credentialRevision(); got != "missing" {
		t.Fatalf("empty explicit revision fell back to global credential store: %q", got)
	}
}
