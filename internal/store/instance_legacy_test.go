package store

import (
	"context"
	"testing"
	"time"
)

// A database written before #61 may hold the default origin as last_origin.
// It counts as no home: the first real origin is recorded without a pause.
func TestReconcileLegacyLoopbackLastOriginIsReplaced(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.InstanceState(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.ExecContext(ctx, `UPDATE instance_state SET last_origin = 'http://127.0.0.1:3003' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	inst, newly, err := st.ReconcileOrigin(ctx, "https://book.example.com", time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if newly || inst.OutboundPaused || inst.LastOrigin != "https://book.example.com" {
		t.Fatalf("legacy loopback last_origin: %+v", inst)
	}
}
