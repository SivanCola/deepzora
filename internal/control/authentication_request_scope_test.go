package control

import (
	"context"
	"github.com/SivanCola/deepzora/internal/event"
	"github.com/SivanCola/deepzora/internal/provider"
	"github.com/SivanCola/deepzora/internal/secrets"
	"github.com/SivanCola/deepzora/internal/skill"
	"testing"
)

func TestMissingCredentialBlocksSiblingModel(t *testing.T) {
	prov := &sessionTitleProviderStub{out: "title"}
	c := newOwnedTestController(t, Options{
		ModelRef: "relay/chat", Sink: event.Discard,
		Authentication:   AuthenticationState{Status: AuthenticationMissingCredential, ProviderName: "relay", ModelRef: "relay/chat"},
		ProviderResolver: &provider.StaticResolver{Descriptors: []provider.Descriptor{{Ref: "relay/title"}}, Providers: map[string]provider.Provider{"relay/title": prov}},
	})
	_, _ = c.GenerateSessionTitleForModel(context.Background(), "relay/title", "draft")
	if len(prov.requests) != 0 {
		t.Fatalf("same connection is missing a credential but title issued %d request(s)", len(prov.requests))
	}
}

func TestSubagentRejectionMustNotBlockPrimary(t *testing.T) {
	c := newOwnedTestController(t, Options{
		ModelRef: "main/chat",
		Skills:   []skill.Skill{{Name: "helper", Body: "help", RunAs: skill.RunSubagent, Scope: skill.ScopeGlobal}},
		SkillRunner: func(context.Context, skill.Skill, string, skill.SubagentRunOptions) (string, error) {
			return "", &provider.AuthError{Provider: "other", Status: 403, KeyEnv: "OTHER_KEY", HasKey: true}
		},
	})
	_, err := c.RunSubagentProfile(context.Background(), "helper", "task", false)
	if err == nil {
		t.Fatal("expected subagent rejection")
	}
	if !c.AuthenticationState().Ready() {
		t.Fatalf("other model's rejection blocked main/chat: %+v", c.AuthenticationState())
	}
}

func TestRunSubagentProfileAttachesSecretPolicy(t *testing.T) {
	policy := secrets.NewPolicy(true, false, nil)
	var got *secrets.Policy
	c := newOwnedTestController(t, Options{
		SecretPolicy: policy,
		Skills:       []skill.Skill{{Name: "helper", Body: "help", RunAs: skill.RunSubagent, Scope: skill.ScopeGlobal}},
		SkillRunner: func(ctx context.Context, _ skill.Skill, _ string, _ skill.SubagentRunOptions) (string, error) {
			got = secrets.PolicyFromContext(ctx)
			return "done", nil
		},
	})
	defer c.Close()
	if _, err := c.RunSubagentProfile(context.Background(), "helper", "task", false); err != nil {
		t.Fatalf("RunSubagentProfile: %v", err)
	}
	if got != policy {
		t.Fatalf("subagent runner context policy = %p, want %p", got, policy)
	}
}
