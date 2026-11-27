//go:build linux

package instance

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"llamactl/pkg/resourcepolicy"
)

func TestFiniteCommandBoundsOutputHandleLifetime(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, _, cleanup, err := runFiniteCommand(ctx, exec.Command("/bin/true"), "probe", func(cmd *exec.Cmd) (*ownedTree, error) {
		// Simulate an inherited writer outliving the owned tree, without spawning
		// an unowned/escaped process. The runner must bound its pipe drain too.
		fd, err := unix.Dup(int(cmd.Stdout.(*os.File).Fd()))
		if err != nil {
			t.Fatal(err)
		}
		writer := os.NewFile(uintptr(fd), "synthetic-retained-output")
		t.Cleanup(func() { _ = writer.Close() })
		return startOwnedTree(cmd)
	})
	if !errors.Is(err, context.DeadlineExceeded) || cleanup != "released" || time.Since(start) > time.Second {
		t.Fatalf("unbounded pipe drain: cleanup=%s err=%v duration=%s", cleanup, err, time.Since(start))
	}
}

func TestFiniteCommandPreservesSafeAdmissionError(t *testing.T) {
	_, _, cleanup, err := runFiniteCommand(context.Background(), exec.Command("synthetic-never-executed"), "probe", func(*exec.Cmd) (*ownedTree, error) {
		return nil, resourcepolicy.ErrPaused
	})
	if !errors.Is(err, resourcepolicy.ErrPaused) || cleanup != "released" {
		t.Fatalf("safe admission error lost: %s %v", cleanup, err)
	}
}
