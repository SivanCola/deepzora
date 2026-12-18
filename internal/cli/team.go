package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/SivanCola/deepzora/internal/config"
	_ "github.com/SivanCola/deepzora/internal/teamctl"
	"github.com/SivanCola/deepzora/internal/teamroster"
)

const teamUsageText = `usage: deepzora team list [--json]

List active members and groups in the local Desktop roster (read-only).
`

// Keep the public list independent of private roster fields such as instructions,
// workspace paths, session bindings and mutation receipts.
type teamList struct {
	Members []teamListMember `json:"members"`
	Groups  []teamListGroup  `json:"groups"`
}

type teamListMember struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Main bool   `json:"main"`
}

type teamListGroup struct {
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Members []string        `json:"members"`
	Admin   string          `json:"admin"`
	Mode    teamroster.Mode `json:"mode"`
}

func teamCommand(args []string) int {
	if commandHelpRequested(args, 1) || (len(args) == 1 && args[0] == "help") {
		fmt.Print(teamUsageText)
		return 0
	}
	if len(args) == 0 || args[0] != "list" {
		fmt.Fprint(os.Stderr, teamUsageText)
		return 2
	}
	fs := flag.NewFlagSet("team list", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprint(fs.Output(), teamUsageText) }
	asJSON := fs.Bool("json", false, "print JSON")
	if code, ok := parseCommandFlags(fs, args[1:]); !ok {
		return code
	}
	if fs.NArg() != 0 {
		fmt.Fprint(os.Stderr, teamUsageText)
		return 2
	}

	root := config.MemoryUserDir()
	if root == "" {
		fmt.Fprintln(os.Stderr, "team list: cannot resolve the user state directory")
		return 1
	}
	store := teamroster.Store{Dir: filepath.Join(root, "team")}
	roster, err := store.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "team list:", err)
		return 1
	}
	list := activeTeamList(roster)
	if *asJSON {
		if err := json.NewEncoder(os.Stdout).Encode(list); err != nil {
			fmt.Fprintln(os.Stderr, "team list:", err)
			return 1
		}
		return 0
	}
	fmt.Printf("Members (%d)\n", len(list.Members))
	for _, m := range list.Members {
		label := m.Name
		if m.Main {
			label += " (main)"
		}
		fmt.Printf("  %s  %s\n", m.ID, label)
	}
	fmt.Printf("Groups (%d)\n", len(list.Groups))
	for _, g := range list.Groups {
		fmt.Printf("  %s  %s  mode=%s admin=%s members=%s\n", g.ID, g.Name, g.Mode, g.Admin, strings.Join(g.Members, ","))
	}
	return 0
}

func activeTeamList(r teamroster.Roster) teamList {
	list := teamList{Members: []teamListMember{}, Groups: []teamListGroup{}}
	for _, a := range r.Agents {
		list.Members = append(list.Members, teamListMember{ID: a.ID, Name: a.Name, Main: a.Main})
	}
	for _, g := range r.Groups {
		if !g.Archived {
			list.Groups = append(list.Groups, teamListGroup{
				ID: g.ID, Name: g.Name, Members: g.Members, Admin: g.Admin, Mode: g.Mode,
			})
		}
	}
	return list
}
