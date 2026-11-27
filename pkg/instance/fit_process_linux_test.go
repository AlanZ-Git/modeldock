//go:build linux

package instance

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"llamactl/pkg/resourcepolicy"
)

func TestFitProcessHelper(t *testing.T) {
	if os.Getenv("N1_FIT_HELPER") != "1" {
		return
	}
	mode := os.Args[len(os.Args)-1]
	switch mode {
	case "success":
		info, err := os.Stdin.Stat()
		if err != nil || info.Mode()&os.ModeNamedPipe == 0 {
			os.Exit(15)
		}
		var b [1]byte
		if n, err := os.Stdin.Read(b[:]); n != 0 || err != io.EOF {
			os.Exit(16)
		}
		if os.Getenv("LLAMA_ARG_MODEL") != "" {
			os.Exit(12)
		}
		fmt.Fprintln(os.Stdout, "-c 4096 -ngl 0")
	case "failure":
		fmt.Fprintln(os.Stderr, "private/path must not escape")
		os.Exit(13)
	case "overflow":
		fmt.Fprint(os.Stdout, strings.Repeat("x", 70000))
		time.Sleep(time.Minute)
	case "descendant":
		cmd := exec.Command(os.Args[0], "-test.run=^TestFitProcessHelper$", "--", "sleep")
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if cmd.Start() != nil {
			os.Exit(14)
		}
		time.Sleep(time.Minute)
	case "sleep":
		time.Sleep(time.Minute)
	}
	os.Exit(0)
}
func TestRunFitOwnedTree(t *testing.T) {
	for _, mode := range []string{"success", "failure", "overflow", "descendant", "pause"} {
		t.Run(mode, func(t *testing.T) {
			inst, _ := protocolFixture(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
			inst.GetOptions().Environment = map[string]string{"N1_FIT_HELPER": "1", "LLAMA_ARG_MODEL": "must-not-reach-fit"}
			g, err := resourcepolicy.Open("")
			if err != nil {
				t.Fatal(err)
			}
			inst.policy = g
			inst.InitializeControl("fit-boot")
			m, err := inst.BeginControl("fit-boot", 0, true, true)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			arg := mode
			if mode == "pause" {
				arg = "sleep"
				go func() {
					time.Sleep(100 * time.Millisecond)
					s := g.Snapshot()
					_, _ = g.Update(false, s.BootID, s.Revision)
				}()
			}
			out, cleanup, err := m.RunFit(ctx, os.Args[0], []string{"-test.run=^TestFitProcessHelper$", "--", arg})
			if cleanup != "released" || (err == nil) != (mode == "success") {
				t.Fatalf("%s: %s %q %v", mode, cleanup, out, err)
			}
			if mode == "success" && string(out) != "-c 4096 -ngl 0\n" {
				t.Fatalf("lost pipe bytes: %q", out)
			}
			if inst.IsRunning() {
				t.Fatal("fit published server running")
			}
			inst.process.mu.RLock()
			tree := inst.process.tree
			inst.process.mu.RUnlock()
			if tree == nil {
				t.Fatal("invisible fit tree")
			}
			select {
			case <-tree.done:
			default:
				t.Fatal("fit descendants not reaped")
			}
			if mode == "pause" && g.Snapshot().AllowAI {
				t.Fatal("fit restored owner")
			}
		})
	}
}
