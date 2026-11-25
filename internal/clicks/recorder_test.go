package clicks

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/MSNS-DEV/syncbay-template-go-fiber/internal/store"
)

type fakeWriter struct {
	mu      sync.Mutex
	batches [][]store.Click
	block   chan struct{}
}

func (f *fakeWriter) InsertClicks(_ context.Context, b []store.Click) (int64, error) {
	if f.block != nil {
		<-f.block
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.batches = append(f.batches, append([]store.Click(nil), b...))
	return int64(len(b)), nil
}

func (f *fakeWriter) total() (n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, b := range f.batches {
		n += len(b)
	}
	return n
}

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestRecorderDrainsOnClose(t *testing.T) {
	w := &fakeWriter{block: make(chan struct{})}
	r := New(w, quiet, 100, 10)
	for i := 0; i < 50; i++ {
		if !r.Record(store.Click{LinkID: int64(i)}) {
			t.Fatalf("click %d dropped", i)
		}
	}
	close(w.block)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := r.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if w.total() != 50 || r.Written() != 50 {
		t.Fatalf("wrote %d (counter %d), want 50", w.total(), r.Written())
	}
	for _, b := range w.batches {
		if len(b) > 10 {
			t.Fatalf("batch of %d exceeds max 10", len(b))
		}
	}
	if r.Record(store.Click{}) {
		t.Fatal("record after close must be refused")
	}
}

func TestRecorderDropsWhenFull(t *testing.T) {
	w := &fakeWriter{block: make(chan struct{})}
	r := New(w, quiet, 5, 1)
	accepted := 0
	for i := 0; i < 20; i++ {
		if r.Record(store.Click{LinkID: 1}) {
			accepted++
		}
	}
	// 5 in the buffer plus at most 1 held by the blocked writer.
	if accepted < 5 || accepted > 6 || r.Dropped() != int64(20-accepted) {
		t.Fatalf("accepted %d, dropped %d", accepted, r.Dropped())
	}
	close(w.block)
	if err := r.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if w.total() != accepted {
		t.Fatalf("wrote %d, accepted %d", w.total(), accepted)
	}
}

func TestRecorderConcurrentRecordAndClose(t *testing.T) {
	w := &fakeWriter{}
	r := New(w, quiet, 64, 16)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				r.Record(store.Click{LinkID: 1})
			}
		}()
	}
	time.Sleep(time.Millisecond)
	if err := r.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if int64(w.total())+r.Dropped() != 1600 {
		t.Fatalf("written %d + dropped %d != 1600", w.total(), r.Dropped())
	}
}
