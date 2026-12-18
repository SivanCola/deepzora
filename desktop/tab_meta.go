package service

import (
	"github.com/SivanCola/deepzora/internal/agentpreset"
	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/gitcmd"
	goaldomain "github.com/SivanCola/deepzora/internal/goal"
	"github.com/SivanCola/deepzora/internal/session"
)

// TabMeta is the frontend-facing shape of one tab.
type TabMeta struct {
	TeamAgentID      string `json:"teamAgentId,omitempty"`
	TeamGroupID      string `json:"teamGroupId,omitempty"`
	ID               string `json:"id"`
	Scope            string `json:"scope"`
	WorkspaceRoot    string `json:"workspaceRoot"`
	WorkspaceID      string `json:"workspaceId,omitempty"`
	WorkspaceName    string `json:"workspaceName"`
	WorkspacePath    string `json:"workspacePath,omitempty"`
	GitBranch        string `json:"gitBranch,omitempty"`
	IsolatedWorktree bool   `json:"isolatedWorktree,omitempty"`
	// ForkTargetsSupported reports whether this tab can fork a turn into an
	// independent child session. Always emitted, so absence never means
	// "unsupported".
	ForkTargetsSupported           bool                         `json:"forkTargetsSupported"`
	InteractionTargetSupported     bool                         `json:"interactionTargetSupported"`
	ExtensionFormInstanceSupported bool                         `json:"extensionFormInstanceSupported"`
	TopicID                        string                       `json:"topicId"`
	TopicTitle                     string                       `json:"topicTitle"`
	SessionPath                    string                       `json:"sessionPath,omitempty"`
	SessionID                      string                       `json:"sessionId,omitempty"`
	Session                        *session.SessionRef          `json:"session,omitempty"`
	SessionRevision                int64                        `json:"sessionRevision,omitempty"`
	SessionDigest                  string                       `json:"sessionDigest,omitempty"`
	SessionGeneration              uint64                       `json:"sessionGeneration,omitempty"`
	ReadOnly                       bool                         `json:"readOnly,omitempty"`
	ProjectColor                   string                       `json:"projectColor,omitempty"`
	Label                          string                       `json:"label"`
	Ready                          bool                         `json:"ready"`
	Runtime                        SessionRuntimeView           `json:"runtime"`
	Running                        bool                         `json:"running"`
	TurnStartedAt                  int64                        `json:"turnStartedAt,omitempty"`
	PendingPrompt                  bool                         `json:"pendingPrompt,omitempty"`
	BackgroundJobs                 int                          `json:"backgroundJobs,omitempty"`
	CancelRequested                bool                         `json:"cancelRequested,omitempty"`
	Cancellable                    bool                         `json:"cancellable"`
	TurnID                         string                       `json:"turnId,omitempty"`
	TurnStatus                     string                       `json:"turnStatus,omitempty"`
	TurnEventSeq                   uint64                       `json:"turnEventSeq,omitempty"`
	Mode                           string                       `json:"mode"`
	CollaborationMode              string                       `json:"collaborationMode"`
	ToolApprovalMode               string                       `json:"toolApprovalMode"`
	AgentPreset                    string                       `json:"agentPreset"`
	AgentPresetLocked              bool                         `json:"agentPresetLocked"`
	Goal                           string                       `json:"goal,omitempty"`
	GoalStatus                     string                       `json:"goalStatus,omitempty"`
	GoalView                       *goaldomain.View             `json:"goalView,omitempty"`
	StartupErr                     string                       `json:"startupErr,omitempty"`
	Authentication                 *control.AuthenticationState `json:"authentication,omitempty"`
	ModelSettingsPending           bool                         `json:"modelSettingsPending,omitempty"`
	Active                         bool                         `json:"active"`
	Cwd                            string                       `json:"cwd"`
	// repo is the tab session's git identity for WorkspaceRoot; never serialized.
	repo gitcmd.Repo
}

func (m *TabMeta) setAgentPresetMeta(ctrl control.SessionAPI) {
	m.AgentPreset = agentpreset.DefaultID
	if presets, ok := ctrl.(control.AgentPresets); ok {
		m.AgentPreset = agentpreset.NormalizeID(presets.AgentPreset())
		m.AgentPresetLocked = presets.AgentPresetLocked()
	}
}

// setAuthenticationMeta only exposes pending settings belonging to this runtime.
// A replacement controller must never inherit an older generation's hint.
func (m *TabMeta) setAuthenticationMeta(tab *WorkspaceTab) {
	if auth, ok := tab.Ctrl.(interface {
		AuthenticationState() control.AuthenticationState
	}); ok {
		state := auth.AuthenticationState()
		m.Authentication = &state
	}
	if extras := tab.metaExtras.Load(); extras != nil && extras.controller == tab.Ctrl {
		m.ModelSettingsPending = extras.modelSettingsPending
	}
}
