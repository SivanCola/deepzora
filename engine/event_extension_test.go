package engine

import (
	"testing"

	"github.com/SivanCola/deepzora/internal/event"
)

func TestPublicEventProjectsExtensionPanel(t *testing.T) {
	eng := &Engine{}
	session := &Session{id: "s1"}
	ev := eng.publicEvent(session, "", event.Event{
		Kind: event.ExtensionSurface,
		Extension: &event.ExtensionSurfacePayload{
			PluginID: "organizer", SurfaceID: "p1", SessionID: "s1", Generation: 7, Kind: event.ExtensionSurfacePanel,
			Panel: &event.ExtensionPanelView{
				Title: "Organize docs", Draggable: true,
				Buckets: []event.ExtensionPanelBucket{{ID: "guide", Label: "Guides"}},
				Items:   []event.ExtensionPanelItem{{ID: "intro", Label: "intro.md", Detail: "Overview", Bucket: "guide"}},
				Actions: []event.ExtensionActionRef{{ActionID: "apply", Label: "Apply"}},
			},
		},
	})
	if ev.Kind != EventKind("extension_surface") || ev.Extension == nil || ev.Extension.Panel == nil {
		t.Fatalf("extension event = %+v", ev)
	}
	panel := ev.Extension.Panel
	if !panel.Draggable || len(panel.Items) != 1 || panel.Items[0].ID != "intro" || panel.Items[0].Bucket != "guide" || len(panel.Actions) != 1 {
		t.Fatalf("panel projection = %+v", panel)
	}
}
