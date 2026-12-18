package acp

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestInitializeAdvertisesAndValidatesNegotiationCapabilities(t *testing.T) {
	client, _ := startServer(t, &fakeFactory{})
	res := client.call(t, "initialize", map[string]any{
		"protocolVersion": 1,
		"clientCapabilities": map[string]any{
			"_meta": map[string]any{
				"deepzora.com": map[string]any{
					"applicationConfig": map[string]any{"supported": true, "schemaVersion": 1, "required": true},
					"presets":           map[string]any{"supported": true, "schemaVersion": 1, "required": true},
					"modules":           map[string]any{"supported": true, "schemaVersion": 1, "required": true},
					"ui":                map[string]any{"supported": true, "schemaVersion": 1, "required": true, "surfaces": []string{"text", "tool_cards"}},
				},
			},
		},
	})
	if res.Error != nil {
		t.Fatalf("initialize error: %+v", res.Error)
	}
	var out struct {
		AgentCapabilities struct {
			Meta map[string]json.RawMessage `json:"_meta"`
		} `json:"agentCapabilities"`
	}
	if err := json.Unmarshal(res.Result, &out); err != nil {
		t.Fatal(err)
	}
	var vendor DeepzoraExtensionCapabilities
	if err := json.Unmarshal(out.AgentCapabilities.Meta["deepzora.com"], &vendor); err != nil {
		t.Fatal(err)
	}
	if vendor.ApplicationConfig == nil || !vendor.ApplicationConfig.Supported || vendor.ApplicationConfig.SchemaVersion != 1 {
		t.Fatalf("applicationConfig capability = %+v", vendor.ApplicationConfig)
	}
	if vendor.Presets == nil || !vendor.Presets.Supported || vendor.Modules == nil || !vendor.Modules.Supported || vendor.UI == nil || !vendor.UI.Supported {
		t.Fatalf("missing advertised capabilities: %+v", vendor)
	}
	if len(vendor.UI.Surfaces) == 0 || len(vendor.Modules.Known) == 0 {
		t.Fatalf("missing advertised surfaces/modules: %+v", vendor)
	}

	bad, _ := startServer(t, &fakeFactory{})
	res = bad.call(t, "initialize", map[string]any{
		"protocolVersion": 1,
		"clientCapabilities": map[string]any{
			"_meta": map[string]any{
				"deepzora.com": map[string]any{
					"applicationConfig": map[string]any{"supported": true, "schemaVersion": 2, "required": true},
				},
			},
		},
	})
	if res.Error == nil || !strings.Contains(res.Error.Message, "unsupported") {
		t.Fatalf("unsupported required capability was accepted: %+v", res)
	}
}

func TestSessionNewNegotiatesRestrictionsAndNeverDowngrades(t *testing.T) {
	dir := t.TempDir()
	factory := &configurableFactory{dir: dir}
	client, _ := startServer(t, factory)
	if res := client.call(t, "initialize", map[string]any{"protocolVersion": 1}); res.Error != nil {
		t.Fatalf("initialize: %+v", res.Error)
	}

	for _, tc := range []struct {
		name string
		meta map[string]any
	}{
		{"malformed", map[string]any{"deepzora.com": "not-an-object"}},
		{"unknown-module", map[string]any{"deepzora.com": map[string]any{"applicationConfig": map[string]any{"modules": map[string]any{"mystery": false}}}}},
		{"bad-schema", map[string]any{"deepzora.com": map[string]any{"applicationConfig": map[string]any{"schemaVersion": 9}}}},
		{"unsupported-ui", map[string]any{"deepzora.com": map[string]any{"ui": map[string]any{"surfaces": []string{"native-canvas"}}}}},
		{"bad-permission", map[string]any{"deepzora.com": map[string]any{"applicationConfig": map[string]any{"permissionMode": "root"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := factory.buildCount()
			res := client.call(t, "session/new", map[string]any{"cwd": dir, "_meta": tc.meta})
			if res.Error == nil || res.Error.Code != ErrInvalidParams {
				t.Fatalf("invalid negotiation was accepted: %+v", res)
			}
			if factory.buildCount() != before {
				t.Fatal("factory ran for rejected negotiation")
			}
		})
	}

	ceiling := []string{"read_file", "write_file"}
	builtins := []string{"read_file", "write_file"}
	res := client.call(t, "session/new", map[string]any{
		"cwd": dir,
		"_meta": map[string]any{
			"deepzora.com": map[string]any{
				"applicationConfig": map[string]any{
					"schemaVersion":  1,
					"preset":         "docs-assistant",
					"toolCeiling":    ceiling,
					"builtinTools":   builtins,
					"modules":        map[string]bool{"browser": false, "team": false},
					"permissionMode": "read-only",
				},
				"ui": map[string]any{"surfaces": []string{"text", "tool_cards"}},
			},
		},
	})
	if res.Error != nil {
		t.Fatalf("session/new: %+v", res.Error)
	}
	var created SessionNewResult
	if err := json.Unmarshal(res.Result, &created); err != nil {
		t.Fatal(err)
	}
	if created.Meta == nil || created.SessionID == "" {
		t.Fatalf("session/new result = %+v", created)
	}
	build := factory.buildAt(t, factory.buildCount()-1)
	if build.Application == nil || build.Application.Preset != "docs-assistant" || build.Application.PermissionMode != "read-only" {
		t.Fatalf("factory session params application = %+v", build.Application)
	}
	if build.UI == nil || len(build.UI.Surfaces) != 2 {
		t.Fatalf("factory session params ui = %+v", build.UI)
	}
	// The advertised permission selector must not offer modes beyond the cap.
	for _, option := range created.ConfigOptions {
		if option.Category != "tool_approval" && option.ID != "tool_approval" {
			continue
		}
		if len(option.Options) != 1 || option.Options[0].Value != "read-only" || option.CurrentValue != "read-only" {
			t.Fatalf("tool approval options were not capped: %+v", option)
		}
	}

	// A client cannot widen the restricted session through set_config_option.
	widen := client.call(t, "session/set_config_option", map[string]any{
		"sessionId": created.SessionID, "configId": "tool_approval", "value": "workspace-write",
	})
	if widen.Error == nil {
		t.Fatalf("client widened restricted session: %+v", widen)
	}
	// Narrow/current selection stays allowed.
	keep := client.call(t, "session/set_config_option", map[string]any{
		"sessionId": created.SessionID, "configId": "tool_approval", "value": "read-only",
	})
	if keep.Error != nil {
		t.Fatalf("within-limit selection rejected: %+v", keep.Error)
	}
	_ = client.call(t, "session/close", map[string]any{"sessionId": created.SessionID})

	// Old editors that send no new fields continue to work unchanged.
	legacy := client.call(t, "session/new", map[string]any{"cwd": dir})
	if legacy.Error != nil {
		t.Fatalf("legacy session/new: %+v", legacy.Error)
	}
	var legacyOut SessionNewResult
	if err := json.Unmarshal(legacy.Result, &legacyOut); err != nil {
		t.Fatal(err)
	}
	if legacyOut.Meta != nil || legacyOut.SessionID == "" {
		t.Fatalf("legacy session result = %+v", legacyOut)
	}
	legacyBuild := factory.buildAt(t, factory.buildCount()-1)
	if legacyBuild.Application != nil {
		t.Fatalf("legacy session gained restrictions: %+v", legacyBuild.Application)
	}
}
