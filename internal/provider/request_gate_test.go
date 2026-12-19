package provider

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/SivanCola/deepzora/internal/secrets"
)

type requestGateFixture struct {
	blocked bool
	ref     string
	err     error
}

func (g *requestGateFixture) BeforeModelRequest(ref string) error {
	g.ref = ref
	if g.blocked {
		return errors.New("blocked")
	}
	return nil
}
func (g *requestGateFixture) ModelRequestFailed(ref string, err error) {
	g.ref = ref
	g.err = err
	g.blocked = true
}

type gatedProviderFixture struct {
	calls       int
	request     Request
	streamError bool
}

func (*gatedProviderFixture) Name() string         { return "connection" }
func (*gatedProviderFixture) ModelInfo() ModelInfo { return ModelInfo{ID: "model"} }
func (p *gatedProviderFixture) Stream(_ context.Context, req Request) (<-chan Chunk, error) {
	p.calls++
	p.request = req
	err := &AuthError{Provider: "connection", Status: 403}
	if !p.streamError {
		return nil, err
	}
	ch := make(chan Chunk, 1)
	ch <- Chunk{Type: ChunkError, Err: err}
	close(ch)
	return ch, nil
}

func TestStreamForModelBoundaryUsesInstanceSecretPolicy(t *testing.T) {
	root := t.TempDir()
	dirA := filepath.Join(root, "instance-a", "bot-channels")
	dirB := filepath.Join(root, "instance-b", "bot-channels")
	for _, p := range []string{dirA, dirB} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	keyA := "bot-channels:" + dirA
	t.Cleanup(func() { secrets.UnwatchValues(keyA) })
	secrets.WatchValuesChecked(keyA, func() ([]secrets.Labeled, error) {
		return nil, errors.New("unavailable")
	})
	_ = secrets.Masker()

	policyA := secrets.NewPolicy(false, false, nil)
	policyA.AddHostSecretPaths(dirA)
	policyB := secrets.NewPolicy(false, false, nil)
	policyB.AddHostSecretPaths(dirB)

	p := &gatedProviderFixture{}
	if _, err := StreamForModel(secrets.WithPolicy(context.Background(), policyA), p, Request{}, "connection/model"); err == nil {
		t.Fatal("policy A was not blocked by its own failed secret source")
	}
	if p.calls != 0 {
		t.Fatal("blocked boundary still reached the provider")
	}
	_, err := StreamForModel(secrets.WithPolicy(context.Background(), policyB), p, Request{}, "connection/model")
	var auth *AuthError
	if !errors.As(err, &auth) || p.calls != 1 {
		t.Fatalf("policy B was blocked by another instance's failed source: err=%v calls=%d", err, p.calls)
	}
}

func TestRequestGateObservesHTTPAndStreamRejectionsWithoutChangingRequest(t *testing.T) {
	for _, streamError := range []bool{false, true} {
		p := &gatedProviderFixture{streamError: streamError}
		gate := &requestGateFixture{}
		ctx, cancel := context.WithCancel(WithRequestGate(context.Background(), gate))
		req := Request{Messages: []Message{{Role: RoleUser, Content: "unchanged"}}, MaxTokens: 7}
		ch, err := Stream(ctx, p, req)
		if err == nil {
			for chunk := range ch {
				err = chunk.Err
			}
		}
		var auth *AuthError
		if !errors.As(err, &auth) || auth.ModelRef != "connection/model" || gate.ref != auth.ModelRef {
			t.Fatalf("lost actual request identity: %v", err)
		}
		if _, err := Stream(ctx, p, req); err == nil || p.calls != 1 {
			t.Fatal("rejection allowed automatic retry")
		}
		if !reflect.DeepEqual(req, p.request) {
			t.Fatal("gate changed provider request")
		}
		cancel()
	}
}
