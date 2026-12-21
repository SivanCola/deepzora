package acp

import (
	"log/slog"

	"github.com/SivanCola/deepzora/internal/agent"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/secrets"
)

func promptStopReasonWithPolicy(runErr error, cancelled bool, sessionID string, policy *secrets.Policy) (StopReason, string, error) {
	if cancelled {
		return StopCancelled, "", nil
	}
	if runErr == nil {
		return StopEndTurn, "", nil
	}

	if pause, ok := agent.InspectRunPause(runErr); ok {
		stop := StopEndTurn
		if pause.Kind == "max_steps" {
			stop = StopMaxTurnRequests
		}
		return stop, clipStatusErrorWithPolicy(runErr, 2_048, policy), nil
	}

	reason := clipStatusErrorWithPolicy(runErr, 2_048, policy)
	slog.Error("acp: session/prompt failed", "session_id", sessionID, "err", reason)
	return "", "", &RPCError{Code: ErrInternal, Message: "session/prompt: " + reason}
}

func promptPauseNotice(runErr error, text string) event.Event {
	notice := event.Event{Kind: event.Notice, Level: event.LevelWarn, Text: text}

	return notice
}
