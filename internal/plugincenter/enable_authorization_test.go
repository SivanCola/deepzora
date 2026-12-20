package plugincenter

import (
	"context"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/pluginpkg"
)

func TestSetEnabledRequiresAuthorizationCoverage(t *testing.T) {
	pub, priv := newTestKeys(t)
	center := newTestCenter(t, pub)
	art := makeArtifact(t, priv, "official/mod", "mod", "1.0.0")
	_, _ = installArtifact(t, center, staticRepo(art), InstallRequest{ID: art.desc.ID})
	if err := center.SetEnabled(context.Background(), art.desc.ID, false); err != nil {
		t.Fatalf("disable: %v", err)
	}
	st, err := pluginpkg.LoadState(center.home)
	if err != nil || len(st.Plugins) != 1 {
		t.Fatalf("plugin state = %+v, %v", st.Plugins, err)
	}
	st.Plugins[0].AuthorizedTier = "basic"
	if err := pluginpkg.SaveState(center.home, st); err != nil {
		t.Fatal(err)
	}
	if err := center.SetEnabled(context.Background(), art.desc.ID, true); err == nil || !strings.Contains(err.Error(), "reinstall to approve") {
		t.Fatalf("enable with insufficient authorization = %v, want reinstall to approve", err)
	}
	st.Plugins[0].AuthorizedTier = "bogus"
	if err := pluginpkg.SaveState(center.home, st); err != nil {
		t.Fatal(err)
	}
	if err := center.SetEnabled(context.Background(), art.desc.ID, true); err == nil || !strings.Contains(err.Error(), "reinstall to approve") {
		t.Fatalf("enable with unknown authorization = %v, want reinstall to approve", err)
	}
	st.Plugins[0].AuthorizedTier = "basic"
	if err := pluginpkg.SaveState(center.home, st); err != nil {
		t.Fatal(err)
	}
	entries, err := center.Installed()
	if err != nil || len(entries) != 1 || entries[0].Enabled {
		t.Fatalf("center lock after rejected enable = %+v, %v", entries, err)
	}

	st.Plugins[0].AuthorizedTier = "full_trust"
	if err := pluginpkg.SaveState(center.home, st); err != nil {
		t.Fatal(err)
	}
	if err := center.SetEnabled(context.Background(), art.desc.ID, true); err != nil {
		t.Fatalf("enable after approval: %v", err)
	}
	entries, err = center.Installed()
	if err != nil || len(entries) != 1 || !entries[0].Enabled {
		t.Fatalf("center lock after approved enable = %+v, %v", entries, err)
	}
}
