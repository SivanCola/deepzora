package uihub

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/extension"
	"github.com/SivanCola/deepzora/internal/extension/protocol"
)

func TestPanelPublishRedactsAndRejectsStaleOrCrashedRequests(t *testing.T) {
	var events []event.Event
	h := New(Options{
		Owner: extension.NewRuntimeOwner(), SessionID: "sess-1", Generation: 7,
		Emit: func(ev event.Event) { events = append(events, ev) },
	})
	handler := h.HandlerFor("organizer")
	payload := json.RawMessage(`{
		"title": "Organize api_key=sk-secret123",
		"description": "Drag docs",
		"draggable": true,
		"buckets": [{"id": "guides", "label": "Guides"}],
		"items": [{"id": "intro.md", "label": "intro.md token=sk-itemsecret", "detail": "docs/intro.md", "bucket": "guides"}],
		"actions": [{"actionId": "apply", "label": "Apply"}]
	}`)
	result, err := handler.Publish(context.Background(), protocol.UIPublishParams{
		SurfaceID: "panel-1", SessionID: "sess-1", Generation: 7, Kind: protocol.UISurfacePanel, Payload: payload,
	})
	if err != nil || !result.Accepted {
		t.Fatalf("publish panel = %+v, %v", result, err)
	}
	if len(events) != 1 || events[0].Kind != event.ExtensionSurface {
		t.Fatalf("events = %+v", events)
	}
	panel := events[0].Extension.Panel
	if panel == nil || !panel.Draggable || len(panel.Items) != 1 || panel.Items[0].ID != "intro.md" || len(panel.Actions) != 1 {
		t.Fatalf("panel payload = %+v", panel)
	}
	if strings.Contains(panel.Title, "sk-secret123") || strings.Contains(panel.Items[0].Label, "sk-itemsecret") {
		t.Fatalf("panel leaked credentials: %+v", panel)
	}
	// Stale generation and wrong session are dropped without overwriting state.
	stale, err := handler.Publish(context.Background(), protocol.UIPublishParams{
		SurfaceID: "panel-1", SessionID: "sess-1", Generation: 6, Kind: protocol.UISurfacePanel, Payload: payload,
	})
	if err != nil || stale.Accepted || len(events) != 1 {
		t.Fatalf("stale panel = %+v, %v events=%d", stale, err, len(events))
	}
	wrongSession, err := handler.Publish(context.Background(), protocol.UIPublishParams{
		SurfaceID: "panel-1", SessionID: "sess-2", Generation: 7, Kind: protocol.UISurfacePanel, Payload: payload,
	})
	if err != nil || wrongSession.Accepted || len(events) != 1 {
		t.Fatalf("wrong-session panel = %+v, %v events=%d", wrongSession, err, len(events))
	}
	// Unknown fields stay rejected by the strict payload decoder.
	bad := json.RawMessage(`{"title":"x","items":[],"html":"<script>"}`)
	if _, err := handler.Publish(context.Background(), protocol.UIPublishParams{
		SurfaceID: "panel-bad", SessionID: "sess-1", Generation: 7, Kind: protocol.UISurfacePanel, Payload: bad,
	}); err == nil {
		t.Fatal("panel accepted unknown html field")
	}
	// Crashed sidecars are rejected and their panels cannot be requested again.
	h.ClientCrashed("organizer")
	if _, err := handler.Publish(context.Background(), protocol.UIPublishParams{
		SurfaceID: "panel-1", SessionID: "sess-1", Generation: 7, Kind: protocol.UISurfacePanel, Payload: payload,
	}); err == nil {
		t.Fatal("crashed sidecar published a panel")
	}
}
