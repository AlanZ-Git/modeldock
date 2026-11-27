package manager

import (
	"context"
	"sync"
	"time"
)

// Metadata only: no request body, prompt, output, configuration or environment.
func (im *instanceManager) beginServiceSampling(ctx context.Context, n *n1Coordinator, l *n1Live) func() {
	start := time.Now()
	baseline, ok := im.stageSnapshot(l.inst)
	a := newDeploymentResources(baseline, ok, l.inst.Name, start)
	observe := func() {
		if im.resources != nil {
			bounded, cancel := context.WithTimeout(ctx, 2*time.Second)
			_, _ = im.resources.Fresh(bounded)
			cancel()
		}
		s, ok := im.stageSnapshot(l.inst)
		a.observe(s, ok, l.inst.Name)
	}
	observe()
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(200 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				observe()
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			close(done)
			<-stopped
			observe()
			_, err := n.store.Append(context.Background(), l.run.ID, "resources", "", n1JSON(map[string]any{"phase": "inference", "start": start, "end": time.Now(), "coverage": a.result(), "conclusion": "observed_only", "request_source": "caller_per_request"}))
			if err != nil {
				im.n1Block(n, l)
			}
		})
	}
}
