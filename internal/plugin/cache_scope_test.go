package plugin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SivanCola/deepzora/internal/config"
)

func TestSchemaCacheAndStartupStatsUseInjectedCacheDir(t *testing.T) {
	globalCache := redirectCache(t)
	dirA := filepath.Join(t.TempDir(), "instance-a-cache")
	dirB := filepath.Join(t.TempDir(), "instance-b-cache")
	spec := Spec{Name: "scoped-docs", Type: "stdio", Command: "/usr/bin/scoped-mcp"}
	if err := SaveCachedSchemaForProfileAt(dirA, HostProfileCore, spec.Name, CachedSchema{
		CacheKey: SchemaCacheKey(spec),
		Tools: []CachedTool{{
			Name: "ping", Description: "scoped ping", Schema: json.RawMessage(`{"type":"object"}`),
		}},
	}); err != nil {
		t.Fatal(err)
	}
	if cached, ok := LoadCachedSchemaForSpecProfileAt(dirA, spec, HostProfileCore); !ok || len(cached.Tools) != 1 || cached.Tools[0].Name != "ping" {
		t.Fatalf("cache under instance A = (%+v, %v), want ping tool", cached, ok)
	}
	if cached, ok := LoadCachedSchemaForSpecProfileAt(dirB, spec, HostProfileCore); ok || cached != nil {
		t.Fatalf("cache under instance B = (%+v, %v), want miss", cached, ok)
	}
	if cached, ok := LoadCachedSchemaForSpecProfile(spec, HostProfileCore); ok || cached != nil {
		t.Fatalf("legacy wrapper unexpectedly saw instance A cache: %+v", cached)
	}
	if _, err := os.Stat(filepath.Join(globalCache, "mcp")); !os.IsNotExist(err) {
		t.Fatalf("explicit instance cache wrote global cache dir: %v", err)
	}
	if err := RecordStartupAt(dirA, spec.Name, 120*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if rec := RecommendAt(dirA, spec.Name, 50*time.Millisecond, 1); !rec.Demote || rec.P99 <= 0 {
		t.Fatalf("instance A startup recommendation = %+v, want demote", rec)
	}
	if rec := RecommendAt(dirB, spec.Name, 50*time.Millisecond, 1); rec.Demote || rec.P99 != 0 {
		t.Fatalf("instance B startup recommendation = %+v, want empty", rec)
	}
	hostA := NewHostWithProfileAndCacheDir(HostProfileCore, dirA)
	if hostA.CacheDir() != dirA {
		t.Fatalf("host cache dir = %q, want %q", hostA.CacheDir(), dirA)
	}
	if hostDefault := NewHostWithProfile(HostProfileCore); hostDefault.CacheDir() != config.CacheDir() {
		t.Fatalf("legacy host cache dir = %q, want global %q", hostDefault.CacheDir(), config.CacheDir())
	}
	if hostEmpty := NewHostWithProfileAndCacheDir(HostProfileCore, ""); hostEmpty.CacheDir() != "" {
		t.Fatalf("scoped host with empty cache dir = %q, want empty", hostEmpty.CacheDir())
	}
	statsFiles, err := filepath.Glob(filepath.Join(dirA, "mcp", "*.stats.json"))
	if err != nil || len(statsFiles) != 1 {
		t.Fatalf("instance A stats files = %v err=%v, want one", statsFiles, err)
	}
	if other, _ := filepath.Glob(filepath.Join(dirB, "mcp", "*.stats.json")); len(other) != 0 {
		t.Fatalf("instance B stats files = %v, want none", other)
	}
}
