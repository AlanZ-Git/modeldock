package instance

import (
	"context"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

// runFiniteCommand shares fit's bounded capture, EOF stdin and owned-tree
// cleanup with executable diagnostics. spawn retains the caller's admission and
// ownership checks. Neither OS errors nor failed-process output leave this seam.
func runFiniteCommand(ctx context.Context, cmd *exec.Cmd, prefix string, spawn func(*exec.Cmd) (*ownedTree, error)) ([]byte, []byte, string, error) {
	work, cancel := context.WithCancel(ctx)
	defer cancel()
	var files []*os.File
	defer func() {
		for _, f := range files {
			_ = f.Close()
		}
	}()
	pipe := func() (*os.File, *os.File, error) {
		r, w, err := os.Pipe()
		if err == nil {
			files = append(files, r, w)
		}
		return r, w, err
	}
	stdin, inWriter, err := pipe()
	if err != nil {
		return nil, nil, "released", controlError(prefix + "_start_failed")
	}
	// Windows' console helper requires FILE_TYPE_PIPE for all standard streams.
	if err = inWriter.Close(); err != nil {
		return nil, nil, "released", controlError(prefix + "_start_failed")
	}
	stdout, outWriter, err := pipe()
	if err != nil {
		return nil, nil, "released", controlError(prefix + "_start_failed")
	}
	stderr, errWriter, err := pipe()
	if err != nil {
		return nil, nil, "released", controlError(prefix + "_start_failed")
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, outWriter, errWriter
	if err = work.Err(); err != nil {
		return nil, nil, "released", err
	}
	tree, treeErr := spawn(cmd)
	_ = outWriter.Close()
	_ = errWriter.Close()
	_ = stdin.Close()
	if tree == nil {
		if ctx.Err() != nil {
			return nil, nil, "released", ctx.Err()
		}
		if _, _, safe := AdmissionHTTPError(treeErr); safe {
			return nil, nil, "released", treeErr
		}
		return nil, nil, "released", controlError(prefix + "_start_failed")
	}
	out := &fitCapture{limit: 65536, cancel: cancel}
	logs := &fitCapture{limit: 65536, cancel: cancel}
	var readers sync.WaitGroup
	readers.Add(2)
	go func() { defer readers.Done(); _, _ = io.Copy(out, stdout) }()
	go func() { defer readers.Done(); _, _ = io.Copy(logs, stderr) }()
	select {
	case <-tree.done:
	case <-work.Done():
		_ = tree.signal(true)
		select {
		case <-tree.done:
		case <-time.After(5 * time.Second):
			_ = stdout.Close()
			_ = stderr.Close()
			readers.Wait()
			return nil, nil, "unknown", controlError(prefix + "_cleanup_unconfirmed")
		}
	}
	readDone := make(chan struct{})
	go func() { readers.Wait(); close(readDone) }()
	select {
	case <-readDone:
	case <-work.Done():
		// A non-owned process must not keep a copied output handle open forever.
		// Close only our pipes; process authority remains with the owned tree.
		_ = stdout.Close()
		_ = stderr.Close()
		<-readDone
	}
	if treeErr != nil {
		return nil, nil, "released", controlError(prefix + "_start_failed")
	}
	if ctx.Err() != nil {
		return nil, nil, "released", ctx.Err()
	}
	if out.overflow || logs.overflow {
		return nil, nil, "released", controlError(prefix + "_output_limit")
	}
	if tree.result() != nil {
		return nil, nil, "released", controlError(prefix + "_failed")
	}
	return append([]byte(nil), out.data.Bytes()...), append([]byte(nil), logs.data.Bytes()...), "released", nil
}
