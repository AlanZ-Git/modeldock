//go:build windows

package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func run() error {
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	root := filepath.Dir(exe)
	if len(os.Args) < 2 {
		return fmt.Errorf("use init, verify, start, stop, status or key")
	}
	switch os.Args[1] {
	case "verify":
		_, e := verifyBundle(root)
		if e == nil {
			fmt.Println("All manifest files verified.")
		}
		return e
	case "init":
		f := flag.NewFlagSet("init", flag.ContinueOnError)
		host := f.String("host", "127.0.0.1", "explicit authorized private IPv4 or loopback")
		port := f.Int("port", 8080, "loopback manager port")
		first := f.Int("backend-first", 8100, "backend range start")
		last := f.Int("backend-last", 8200, "backend range end")
		if e = f.Parse(os.Args[2:]); e != nil {
			return e
		}
		if f.NArg() != 0 {
			return fmt.Errorf("unexpected arguments")
		}
		if e = initializeHost(root, *host, *port, *first, *last, func(plain []byte) ([]byte, error) {
			if err := privateDirectory(root); err != nil {
				return nil, err
			}
			return protectSecret(plain)
		}); e != nil {
			return e
		}
		fmt.Println("Initialized independent state; owner is paused. No model or server started.")
		return nil
	case "start":
		return start(root)
	case "supervise":
		return supervise(root)
	case "stop":
		return stop(root)
	case "status":
		return status(root)
	case "key":
		// A physical-console-only output; no stdout, pipe, SSH or URL credentials.
		var session uint32
		if e = windows.ProcessIdToSessionId(uint32(os.Getpid()), &session); e != nil {
			return e
		}
		active := windows.WTSGetActiveConsoleSessionId()
		if session == 0 || session != active || os.Getenv("SSH_CONNECTION") != "" {
			return fmt.Errorf("key display requires the physical Windows console")
		}
		var mode uint32
		if e = windows.GetConsoleMode(windows.Handle(os.Stdin.Fd()), &mode); e != nil {
			return fmt.Errorf("interactive console required")
		}
		fmt.Print("Type SHOW to display the management key only on this console: ")
		var word string
		fmt.Scanln(&word)
		if strings.TrimSpace(word) != "SHOW" {
			return fmt.Errorf("cancelled")
		}
		key, e := installationKey(root)
		if e != nil {
			return e
		}
		out, e := os.OpenFile("CONOUT$", os.O_WRONLY, 0)
		if e != nil {
			return e
		}
		defer out.Close()
		fmt.Fprintln(out, key)
		return nil
	default:
		return fmt.Errorf("unknown command")
	}
}
func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, "ERROR:", e)
		os.Exit(1)
	}
}
