package resources

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestFreshSamplesStaySerializedAndStop(t *testing.T) {
	var active, maxActive, calls atomic.Int32
	s := NewSampler(func(ctx context.Context) Reading {
		n := active.Add(1)
		defer active.Add(-1)
		maxActive.Store(max(maxActive.Load(), n))
		calls.Add(1)
		select {
		case <-time.After(time.Millisecond):
		case <-ctx.Done():
		}
		return Reading{System: SystemReading{At: time.Now(), MemoryValid: true, MemoryTotal: 100, MemoryAvailable: 50}}
	}, nil)
	s.Start()
	defer s.Stop()
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			after := time.Now()
			snap, ok := s.Fresh(ctx)
			if !ok || snap.SampledAt == nil || snap.SampledAt.Before(after) {
				t.Error("fresh boundary missing")
			}
		}()
	}
	wg.Wait()
	if maxActive.Load() != 1 || calls.Load() > 25 {
		t.Fatal("fresh requests bypassed shared collector", maxActive.Load(), calls.Load())
	}
	before := calls.Load()
	for range 100 {
		_ = s.Snapshot()
	}
	if calls.Load() != before {
		t.Fatal("HTTP cache reads collect")
	}
	s.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, ok := s.Fresh(ctx); ok {
		t.Fatal("stopped sampler claimed fresh")
	}
}

func TestFreshCancellationWithoutStartedSampler(t *testing.T) {
	s := NewSampler(func(context.Context) Reading { t.Fatal("unexpected collector"); return Reading{} }, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok := s.Fresh(ctx); ok {
		t.Fatal("cancelled observation marked available")
	}
	s.Stop()
}

func TestGPUExplicitPublicIdentityFixture(t *testing.T) {
	c := NewCollector(nil)
	c.system = func(context.Context) SystemReading { return SystemReading{} }
	c.command = func(context.Context) ([]byte, error) {
		return []byte("2, 10, 8192, 1024, 7168, GPU-00000000-0000-0000-0000-000000000002, SYNTHETIC Device, 00000000:02:00.0\n"), nil
	}
	r := c.Collect(context.Background())
	if !r.GPU.Available || len(r.GPU.Devices) != 1 {
		t.Fatal(r.GPU)
	}
	d := r.GPU.Devices[0]
	if d.Index != 2 || d.UUID != "GPU-00000000-0000-0000-0000-000000000002" || d.Name != "SYNTHETIC Device" || d.PCIBusID != "00000000:02:00.0" {
		t.Fatal(d)
	}
	c.command = func(context.Context) ([]byte, error) { return []byte("2, N/A, N/A, N/A, N/A, N/A, N/A, N/A\n"), nil }
	r = c.Collect(context.Background())
	if r.GPU.Available {
		t.Fatal("identity without metrics is not fresh capacity")
	}
}
