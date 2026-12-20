package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/SivanCola/deepzora/internal/teamroster"
)

// Template inputs can describe new members, never an existing identity,
// runtime, preset, secret grant or schedule. The service assigns every ID.
type TeamTemplateMember struct {
	Name         string `json:"name"`
	Role         string `json:"role"`
	Instructions string `json:"instructions"`
	InitialModel string `json:"initialModel"`
	Permission   string `json:"permission"`
	Folder       string `json:"folder"`
}

type ApplyTeamTemplateRequest struct {
	ExpectedRevision uint64               `json:"expectedRevision"`
	RequestID        string               `json:"requestId"`
	Template         string               `json:"template"`
	Name             string               `json:"name"`
	Notice           string               `json:"notice"`
	Members          []TeamTemplateMember `json:"members"`
	Folder           string               `json:"folder"`
	Mode             teamroster.Mode      `json:"mode"`
	AdminIndex       int                  `json:"adminIndex"`
	ConfirmManager   bool                 `json:"confirmManager"`
}

// ApplyTeamTemplate creates the group and all its members in one roster
// mutation. No session is opened and no message is submitted by this action.
func (a *App) ApplyTeamTemplate(req ApplyTeamTemplateRequest) (TeamMutationResult, error) {
	return a.mutateTeam(req.ExpectedRevision, req.RequestID, req, func(_ context.Context, r *teamroster.Roster) (string, error) {
		if err := validateTeamTemplate(req, r); err != nil {
			return "", err
		}
		first := len(r.Agents) == 0
		now := time.Now().UTC()
		ids := make([]string, 0, len(req.Members))
		for i, m := range req.Members {
			member := r.AddAgent(teamroster.Agent{
				Name: strings.TrimSpace(m.Name), Role: strings.TrimSpace(m.Role), Instructions: strings.TrimSpace(m.Instructions),
				InitialModel: m.InitialModel, Permission: m.Permission, Folder: m.Folder,
				Main: first && i == req.AdminIndex, CreatedBy: teamroster.ByUser, CreatedAt: now,
			})
			ids = append(ids, member.ID)
		}
		group := r.AddGroup(teamroster.Group{
			Name: strings.TrimSpace(req.Name), Notice: strings.TrimSpace(req.Notice), Members: ids, Admin: ids[req.AdminIndex],
			Folder: req.Folder, Mode: req.Mode, CreatedBy: teamroster.ByUser, CreatedAt: now,
		})
		if err := r.Validate(); err != nil {
			return "", err
		}
		return group.ID, nil
	})
}

func validateTeamTemplate(req ApplyTeamTemplateRequest, r *teamroster.Roster) error {
	size := 3
	switch req.Template {
	case "review":
		size = 2
	case "software", "design", "research":
	default:
		return teamroster.ErrInvalid
	}
	if len(req.Members) != size || req.AdminIndex < 0 || req.AdminIndex >= size || strings.TrimSpace(req.Name) == "" || req.ConfirmManager != (len(r.Agents) == 0) {
		return teamroster.ErrInvalid
	}
	if len(r.Agents)+size > teamroster.MaxAgents {
		return teamroster.ErrAgentCapacity
	}
	if len(r.Groups) >= teamroster.MaxGroups {
		return teamroster.ErrGroupCapacity
	}
	if !existingTeamDirectory(req.Folder) {
		return teamroster.ErrInvalid
	}
	for _, member := range req.Members {
		// Higher privileges still require the existing individual confirmation.
		if member.Permission != "read-only" && member.Permission != "workspace-write" {
			return teamroster.ErrInvalid
		}
		if !existingTeamDirectory(member.Folder) || strings.TrimSpace(member.Role) == "" || len(member.InitialModel) > 512 || strings.IndexFunc(member.InitialModel, unicode.IsControl) >= 0 {
			return teamroster.ErrInvalid
		}
	}
	return nil
}

// Validate new user input without making previously stored rosters unreadable.
func validTeamDirectory(path string) bool {
	return path == "" || (filepath.IsAbs(path) && filepath.Clean(path) == path && !strings.ContainsRune(path, 0))
}

func existingTeamDirectory(path string) bool {
	if path == "" {
		return true
	}
	if !validTeamDirectory(path) {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// PickTeamDirectory only edits a pending setting. PickWorkspace would also
// switch the active conversation before the user has confirmed the change.
func (a *App) PickTeamDirectory(current string) (string, error) {
	if err := a.requireTeamModule(); err != nil {
		return "", err
	}
	if a.ctx == nil {
		return "", nil
	}
	return a.nativeHost().OpenDirectoryDialog(a.ctx, nativeDialogOptions{
		Title: "Choose team working folder", DefaultDirectory: dialogDefaultDirectory(current),
	})
}
