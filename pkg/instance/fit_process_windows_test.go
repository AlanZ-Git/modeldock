//go:build windows

package instance

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
	"llamactl/pkg/resourcepolicy"
)

func TestFitWindowsProcessHelper(t *testing.T) {
	if os.Getenv("N1_WINDOWS_FIT_HELPER") != "1" {
		return
	}
	for _, file := range []*os.File{os.Stdin, os.Stdout, os.Stderr} {
		kind, err := windows.GetFileType(windows.Handle(file.Fd()))
		if err != nil || kind != windows.FILE_TYPE_PIPE {
			os.Exit(15)
		}
	}
	var b [1]byte
	if n, err := os.Stdin.Read(b[:]); n != 0 || err != io.EOF {
		os.Exit(16)
	}
	if os.Getenv("LLAMA_ARG_MODEL") != "" {
		os.Exit(12)
	}
	switch os.Args[len(os.Args)-1] {
	case "success":
		fmt.Fprint(os.Stdout, "-c 4096 -ngl -1\r\n")
	case "overflow":
		fmt.Fprint(os.Stdout, strings.Repeat("x", 70000))
		time.Sleep(time.Minute)
	default:
		os.Exit(17)
	}
	os.Exit(0)
}

// Run the real Windows console-helper/Job path, not an exec or spawn mock.
func TestRunFitWindowsPipes(t *testing.T) {
	for _, mode := range []string{"success", "overflow"} {
		t.Run(mode, func(t *testing.T) {
			inst, _ := protocolFixture(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
			inst.GetOptions().Environment = map[string]string{"N1_WINDOWS_FIT_HELPER": "1", "LLAMA_ARG_MODEL": "must-not-reach-fit"}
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
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			out, cleanup, err := m.RunFit(ctx, os.Args[0], []string{"-test.run=^TestFitWindowsProcessHelper$", "--", mode})
			if cleanup != "released" {
				t.Fatalf("cleanup=%s output=%q error=%v", cleanup, out, err)
			}
			if mode == "success" {
				if err != nil || string(out) != "-c 4096 -ngl -1\r\n" {
					t.Fatalf("fit did not start and drain stdout: %q %v", out, err)
				}
				patch, err := ParseFitOutput(out)
				if err != nil || string(patch["context"]) != "4096" || string(patch["gpu_layers"]) != "999" {
					t.Fatal("context/sentinel changed", patch, err)
				}
			} else {
				var admission *AdmissionError
				if !errors.As(err, &admission) || admission.Code != "fit_output_limit" || len(out) != 0 {
					t.Fatalf("overflow not bounded: %q %v", out, err)
				}
			}
			if inst.IsRunning() {
				t.Fatal("fit published server running")
			}
			inst.process.mu.RLock()
			tree := inst.process.tree
			inst.process.mu.RUnlock()
			if tree == nil {
				t.Fatal("fit never launched an owned tree")
			}
			select {
			case <-tree.done:
			default:
				t.Fatal("fit owned tree cleanup not confirmed")
			}
		})
	}
}
