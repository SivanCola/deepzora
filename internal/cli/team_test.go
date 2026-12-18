package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/teamroster"
)

func runTeamCLI(t *testing.T, wantCode int, args ...string) string {
	t.Helper()
	var code int
	out, diagnostic := captureCLIOutput(t, func() {
		code = Run(append([]string{"team"}, args...), "test")
	})
	if code != wantCode || (code == 0 && diagnostic != "") || (code != 0 && (out != "" || diagnostic == "")) {
		t.Fatalf("team %v: exit %d (want %d), stdout %q, stderr %q", args, code, wantCode, out, diagnostic)
	}
	return out
}

func TestTeamListEmptyAndUsage(t *testing.T) {
	isolateCLIConfigHome(t)
	root := t.TempDir()
	t.Setenv("DEEPZORA_STATE_HOME", root)
	out := runTeamCLI(t, 0, "list", "--json")
	if strings.TrimSpace(out) != `{"members":[],"groups":[]}` {
		t.Fatalf("empty roster: %s", out)
	}
	for _, args := range [][]string{{"--help"}, {"list", "-h"}} {
		help := runTeamCLI(t, 0, args...)
		if !strings.Contains(help, "deepzora team list [--json]") {
			t.Fatalf("help: %s", help)
		}
	}
	for _, args := range [][]string{nil, {"delete"}, {"list", "extra"}, {"list", "--unknown"}} {
		runTeamCLI(t, 2, args...)
	}
	if _, err := os.Stat(filepath.Join(root, "team")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected team directory after read: %v", err)
	}
}

func TestTeamListWhileDesktopOwnsRoster(t *testing.T) {
	isolateCLIConfigHome(t)
	root := t.TempDir()
	t.Setenv("DEEPZORA_STATE_HOME", root)
	store := teamroster.Store{Dir: filepath.Join(root, "team")}
	release, err := store.AcquireLease()
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	r, err := store.Update(t.Context(), func(r *teamroster.Roster) error {
		a := r.AddAgent(teamroster.Agent{Name: "协调员", Main: true, Instructions: "private", Folder: root})
		b := r.AddAgent(teamroster.Agent{Name: "Reviewer", SessionPath: "private-session", Hidden: true})
		g := r.AddGroup(teamroster.Group{
			Name: "Review", Members: []string{a.ID, b.ID}, Admin: a.ID, Mode: teamroster.ModeAdmin,
			Notice: "private-notice", MemberSessions: map[string]string{b.ID: "private-group-session"},
		})
		g.Name, g.Archived = "Archive", true
		r.AddGroup(g)
		r.RetiredAgents = []teamroster.Agent{{ID: "a-0000000000000000", Name: "Former", Archived: true}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	a, b, g := r.Agents[0].ID, r.Agents[1].ID, r.Groups[0].ID
	out := runTeamCLI(t, 0, "list", "--json")
	want := map[string]any{
		"members": []any{
			map[string]any{"id": a, "name": "协调员", "main": true},
			map[string]any{"id": b, "name": "Reviewer", "main": false},
		},
		"groups": []any{
			map[string]any{"id": g, "name": "Review", "members": []any{a, b}, "admin": a, "mode": "admin"},
		},
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected public roster: %s, err %v", out, err)
	}
	plain := runTeamCLI(t, 0, "list")
	for _, value := range []string{a, b, g, "协调员", "Reviewer", "Review"} {
		if !strings.Contains(plain, value) {
			t.Errorf("text missing %q: %s", value, plain)
		}
	}
	if strings.Contains(plain, "private") || strings.Contains(plain, "Archive") {
		t.Fatalf("unexpected private data: %s", plain)
	}
	if after, err := store.Load(); err != nil || after.Revision != r.Revision {
		t.Fatalf("roster changed after list: revision %d, err %v", after.Revision, err)
	}
}

func TestTeamListRejectsUnreadableRosters(t *testing.T) {
	isolateCLIConfigHome(t)
	root := t.TempDir()
	t.Setenv("DEEPZORA_STATE_HOME", root)
	dir := filepath.Join(root, "team")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, teamroster.FileName)
	for _, data := range []string{"{", `{"schemaVersion":999}`} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		runTeamCLI(t, 1, "list", "--json")
		if got, err := os.ReadFile(path); err != nil || string(got) != data {
			t.Fatalf("roster modified: %s, %v", got, err)
		}
	}
}
