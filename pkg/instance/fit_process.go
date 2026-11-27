package instance

import (
	"bytes"
	"context"
	"os/exec"
	"runtime"
	"sync"
)

type fitCapture struct {
	mu       sync.Mutex
	data     bytes.Buffer
	limit    int
	cancel   context.CancelFunc
	overflow bool
}

func (b *fitCapture) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := len(p)
	if n > b.limit-b.data.Len() {
		b.overflow = true
		b.cancel()
		p = p[:max(0, b.limit-b.data.Len())]
	}
	_, _ = b.data.Write(p)
	return n, nil
}

// RunFit uses the Router's owner permit and held owned-tree machinery. The
// executable is local administration; argv is constructed by the coordinator.
// Only this finite scratch tree is terminated on cancellation/output overflow.
func (m *Maintenance) RunFit(ctx context.Context, command string, args []string) ([]byte, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.CheckControl(ctx, true); err != nil {
		return nil, "released", err
	}
	ctx, unbind := m.BindControlContext(ctx)
	defer unbind()
	i := m.instance
	p := i.process
	p.mu.Lock()
	var unlock sync.Once
	defer unlock.Do(p.mu.Unlock)
	if i.IsRunning() || p.monitorDone != nil {
		return nil, "released", BusyError()
	}
	if p.tree != nil {
		select {
		case <-p.tree.done:
		default:
			return nil, "unknown", controlError("owned_tree_not_exited")
		}
	}
	bindEngine, claimed := i.lane.ClaimEngine()
	if !claimed {
		return nil, "released", controlError("engine_owner_conflict")
	}
	defer bindEngine(nil)
	cmd := exec.Command(command, args...)
	// Fit is not an HTTP server: even trusted LLAMA_* host/auth overrides are gone.
	cmd.Env = mergeChildEnvironment(i.childEnvironment(), true, runtime.GOOS)
	out, _, cleanup, err := runFiniteCommand(ctx, cmd, "fit", func(cmd *exec.Cmd) (*ownedTree, error) {
		defer unlock.Do(p.mu.Unlock)
		var tree *ownedTree
		err := m.permit.Spawn(func() error {
			if err := ctx.Err(); err != nil {
				return err
			}
			var e error
			tree, e = startOwnedTree(cmd)
			if tree != nil {
				bindEngine(tree.done)
				tree.bindReleasePolicy(i.policy)
				p.tree = tree
				p.treeHost = ""
				p.treePort = 0
				p.treeDocker = false
				p.resourceGeneration++
			}
			return e
		})
		return tree, err
	})
	return out, cleanup, err
}
