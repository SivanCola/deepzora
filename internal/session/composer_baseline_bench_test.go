package session

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SivanCola/deepzora/internal/provider"
)

func benchmarkComposerBaselineFixture(b *testing.B, messages int) (*Service, SessionRef, *Session) {
	b.Helper()
	service, err := NewService("local", NewFilesystemPersistence(filepath.Join(b.TempDir(), "sessions")))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = service.CloseAll(context.Background()) })
	runtime, err := service.Create(context.Background(), CreateOptions{SessionID: "composer-bench"})
	if err != nil {
		b.Fatal(err)
	}
	body := strings.Repeat("discussion context ", 8)
	const batchSize = 100
	for start := 0; start < messages; start += batchSize {
		events := make([]Event, 0, batchSize)
		end := min(messages, start+batchSize)
		for i := start; i < end; i++ {
			payload, err := json.Marshal(map[string]any{"message": provider.Message{
				ID: fmt.Sprintf("user-%05d", i), Role: provider.RoleUser, Content: fmt.Sprintf("%05d %s", i, body),
			}})
			if err != nil {
				b.Fatal(err)
			}
			events = append(events, Event{Kind: "message/complete", Payload: payload})
		}
		if _, err := runtime.Session().Append(context.Background(), Batch{
			OperationID: fmt.Sprintf("batch-%05d", start), Events: events,
		}); err != nil {
			b.Fatal(err)
		}
	}
	if _, err := runtime.Session().Flush(context.Background()); err != nil {
		b.Fatal(err)
	}
	return service, runtime.Ref(), runtime.Session()
}

func BenchmarkComposerBaselineWarm(b *testing.B) {
	service, ref, _ := benchmarkComposerBaselineFixture(b, 5000)
	if _, err := service.Query().ComposerBaseline(context.Background(), ref); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := service.Query().ComposerBaseline(context.Background(), ref); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkComposerBaselineMaterialize(b *testing.B) {
	service, ref, target := benchmarkComposerBaselineFixture(b, 5000)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		target.mu.Lock()
		target.composerBaselineCache.memo.valid = false
		target.mu.Unlock()
		if _, err := service.Query().ComposerBaseline(context.Background(), ref); err != nil {
			b.Fatal(err)
		}
	}
}
