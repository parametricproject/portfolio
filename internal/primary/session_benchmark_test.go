// SPDX-License-Identifier: Apache-2.0
package primary

import (
	"context"
	"runtime"
	"testing"
	"time"

	"portfolio/internal/storage"
)

// Measure warm incremental host heap after admitting real sessions and contexts.
func BenchmarkRetainedSessions(b *testing.B) {
	ctx := context.Background()
	store, profile, err := storage.Open(ctx, b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	defer store.Close()
	const password = "disposable measurement owner"
	if err := store.SetOwnerPassword(ctx, password, false); err != nil {
		b.Fatal(err)
	}
	var heapPerSession float64
	for range b.N {
		host := New(store)
		now := time.Now()
		host.now = func() time.Time { return now }
		admit := func() {
			now = now.Add(time.Minute)
			login, err := host.Login(ctx, password)
			if err != nil {
				b.Fatal(err)
			}
			if _, err := host.OpenContext(ctx, login.Token, login.CSRF, profile); err != nil {
				b.Fatal(err)
			}
		}
		admit()
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		const clients = 24
		for range clients {
			admit()
		}
		runtime.GC()
		runtime.ReadMemStats(&after)
		heapPerSession += float64(int64(after.HeapAlloc)-int64(before.HeapAlloc)) / clients
		runtime.KeepAlive(host)
	}
	b.ReportMetric(heapPerSession/float64(b.N), "retained-B/session")
}
