package historycatalog

import (
	"context"
	"testing"

	"github.com/SivanCola/deepzora/internal/testutil"
)

func TestCloseCanBeAwaitedAfterCanceledCaller(t *testing.T) {
	catalog, err := Open(context.Background(), Options{InMemory: true})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	testutil.AssertCloseAwaitedAfterCanceledCaller(t, catalog.Close, func() bool { return catalog.db.Ping() != nil })
}
