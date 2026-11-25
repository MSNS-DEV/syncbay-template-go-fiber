// Package clicks records redirect clicks asynchronously: handlers enqueue into a bounded channel
// and a single writer goroutine batches them into the database.
package clicks

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/MSNS-DEV/syncbay-template-go-fiber/internal/store"
)

// Writer persists a batch of clicks (implemented by *store.Store).
type Writer interface {
	InsertClicks(ctx context.Context, batch []store.Click) (int64, error)
}

// Recorder owns the click channel and its writer goroutine.
type Recorder struct {
	w        Writer
	log      *slog.Logger
	ch       chan store.Click
	maxBatch int

	mu     sync.RWMutex // guards closed against concurrent Record/Close
	closed bool
	done   chan struct{}

	dropped atomic.Int64
	written atomic.Int64
}

// New starts a recorder with a channel of the given capacity and its single writer goroutine.
func New(w Writer, log *slog.Logger, capacity, maxBatch int) *Recorder {
	r := &Recorder{w: w, log: log, ch: make(chan store.Click, capacity), maxBatch: maxBatch, done: make(chan struct{})}
	go r.run()
	return r
}

// Record enqueues a click without blocking. It returns false when the click was dropped because
// the queue is full or the recorder is shutting down.
func (r *Recorder) Record(c store.Click) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.closed {
		r.dropped.Add(1)
		return false
	}
	select {
	case r.ch <- c:
		return true
	default:
		if r.dropped.Add(1)%100 == 1 {
			r.log.Warn("click queue full, dropping clicks", "dropped_total", r.dropped.Load())
		}
		return false
	}
}

// Close stops accepting clicks and waits (up to ctx) for the queue to drain into the database.
func (r *Recorder) Close(ctx context.Context) error {
	r.mu.Lock()
	if !r.closed {
		r.closed = true
		close(r.ch)
	}
	r.mu.Unlock()
	select {
	case <-r.done:
		r.log.Info("click recorder drained", "written", r.written.Load(), "dropped", r.dropped.Load())
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Written and Dropped expose counters for tests and logs.
func (r *Recorder) Written() int64 { return r.written.Load() }

// Dropped returns the number of clicks that could not be queued.
func (r *Recorder) Dropped() int64 { return r.dropped.Load() }

func (r *Recorder) run() {
	defer close(r.done)
	batch := make([]store.Click, 0, r.maxBatch)
	for c := range r.ch {
		batch = append(batch[:0], c)
		// Take whatever else is already queued, up to maxBatch, without waiting.
	fill:
		for len(batch) < r.maxBatch {
			select {
			case next, ok := <-r.ch:
				if !ok {
					break fill
				}
				batch = append(batch, next)
			default:
				break fill
			}
		}
		r.flush(batch)
	}
}

func (r *Recorder) flush(batch []store.Click) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	n, err := r.w.InsertClicks(ctx, batch)
	if err != nil {
		r.log.Error("writing clicks failed", "error", err.Error(), "batch", len(batch))
		return
	}
	r.written.Add(n)
}
