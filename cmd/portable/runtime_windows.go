//go:build windows

package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

type runtimeRecord struct {
	PID        int    `json:"pid"`
	Executable string `json:"executable"`
	Created    uint64 `json:"created"`
	ManagerPID int    `json:"manager_pid"`
	Event      string `json:"event"`
	State      string `json:"state"`
	Exit       string `json:"exit"`
}

func processIdentity(h windows.Handle) (string, uint64, error) {
	buf := make([]uint16, 32768)
	size := uint32(len(buf))
	if e := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); e != nil {
		return "", 0, e
	}
	var created, exit, kernel, user windows.Filetime
	if e := windows.GetProcessTimes(h, &created, &exit, &kernel, &user); e != nil {
		return "", 0, e
	}
	return windows.UTF16ToString(buf[:size]), uint64(created.HighDateTime)<<32 | uint64(created.LowDateTime), nil
}

type processHandle struct{ windows.Handle }

func (h processHandle) Close() { windows.CloseHandle(h.Handle) }
func openExactProcess(r runtimeRecord) (processHandle, error) {
	h, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, uint32(r.PID))
	if e != nil {
		return processHandle{}, e
	}
	p, c, e := processIdentity(h)
	if e != nil || !strings.EqualFold(p, r.Executable) || c != r.Created {
		windows.CloseHandle(h)
		return processHandle{}, fmt.Errorf("process identity mismatch; no signal sent")
	}
	state, e := windows.WaitForSingleObject(h, 0)
	if e != nil || state != uint32(windows.WAIT_TIMEOUT) {
		windows.CloseHandle(h)
		return processHandle{}, fmt.Errorf("process exited")
	}
	return processHandle{h}, nil
}
func recordPath(root string) string { return filepath.Join(root, "daily", "runtime.json") }
func writeRecord(root string, r runtimeRecord) error {
	return os.WriteFile(recordPath(root), jsonBytes(r), 0600)
}
func readRecord(root string) (runtimeRecord, error) {
	var r runtimeRecord
	e := readJSON(recordPath(root), &r)
	return r, e
}
func exclusiveLock(root string) (windows.Handle, error) {
	p, e := windows.UTF16PtrFromString(filepath.Join(root, "daily", "manager.lock"))
	if e != nil {
		return 0, e
	}
	return windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL, 0)
}
func checkPorts(i installation) error {
	for _, p := range []int{i.Port, i.BackendFirst, i.BackendLast} {
		host := "127.0.0.1"
		if p == i.Port {
			host = i.Host
		}
		l, e := net.Listen("tcp4", fmt.Sprintf("%s:%d", host, p))
		if e != nil {
			return fmt.Errorf("port %d unavailable", p)
		}
		l.Close()
	}
	return nil
}
func request(root, method, path string, body io.Reader) ([]byte, int, error) {
	var i installation
	if e := readJSON(filepath.Join(root, "installation.json"), &i); e != nil {
		return nil, 0, e
	}
	key, e := installationKey(root)
	if e != nil {
		return nil, 0, e
	}
	req, e := http.NewRequest(method, fmt.Sprintf("http://%s:%d%s", i.Host, i.Port, path), body)
	if e != nil {
		return nil, 0, e
	}
	req.Header.Set("X-API-Key", key)
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil}}
	res, e := client.Do(req)
	if e != nil {
		return nil, 0, e
	}
	defer res.Body.Close()
	b, e := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	return b, res.StatusCode, e
}
func start(root string) error {
	i, _, e := loadInstallation(root)
	if e != nil {
		return e
	}
	lock, e := exclusiveLock(root)
	if e != nil {
		return fmt.Errorf("manager already supervised; use Status.cmd")
	}
	windows.CloseHandle(lock)
	if e = checkPorts(i); e != nil {
		return e
	}
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	cmd := exec.Command(exe, "supervise")
	cmd.Dir = root
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE | windows.CREATE_BREAKAWAY_FROM_JOB, HideWindow: true}
	if e = cmd.Start(); e != nil {
		return e
	}
	pid := cmd.Process.Pid
	defer cmd.Process.Release()
	deadline := time.Now().Add(35 * time.Second)
	for time.Now().Before(deadline) {
		r, err := readRecord(root)
		if err == nil && r.PID == pid {
			if r.State == "exited" {
				return fmt.Errorf("manager startup failed: %s", r.Exit)
			}
			if r.State == "running" {
				_, code, err := request(root, "GET", "/api/v1/version", nil)
				if err == nil && code == 200 {
					fmt.Printf("Manager ready at http://%s:%d; models not loaded.\n", i.Host, i.Port)
					return nil
				}
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("startup not confirmed; use Status.cmd and Stop.cmd; do not start another copy")
}
func supervise(root string) error {
	i, m, e := loadInstallation(root)
	if e != nil {
		return e
	}
	lock, e := exclusiveLock(root)
	if e != nil {
		return e
	}
	defer windows.CloseHandle(lock)
	if e = checkPorts(i); e != nil {
		return e
	}
	// The manager and supervisor share a new private console. Neither uses IGNORE,
	// which would be inherited by the child. Only the manager consumes the signal.
	signals := make(chan os.Signal, 4)
	signal.Notify(signals, os.Interrupt)
	defer signal.Stop(signals)
	// SSH/CMD may pass an inherited Ctrl-C-ignore bit. Installing a handler
	// does not clear it; explicitly enable delivery before creating the manager.
	if ok, _, err := windows.NewLazySystemDLL("kernel32.dll").NewProc("SetConsoleCtrlHandler").Call(0, 0); ok == 0 {
		return fmt.Errorf("enable private console Ctrl-C: %w", err)
	}
	random := make([]byte, 24)
	if _, e = rand.Read(random); e != nil {
		return e
	}
	eventName := "Local\\LlamactlPortable-" + hex.EncodeToString(random)
	name, _ := windows.UTF16PtrFromString(eventName)
	event, e := windows.CreateEvent(nil, 1, 0, name)
	if e != nil {
		return e
	}
	defer windows.CloseHandle(event)
	key, e := installationKey(root)
	if e != nil {
		return e
	}
	// Refuse dotenv overrides at every config search location used by this launcher.
	for _, p := range []string{filepath.Join(root, "daily", ".env"), filepath.Join(root, "state", "daily", "home", "llamactl", ".env")} {
		if _, e = os.Lstat(p); !os.IsNotExist(e) {
			return fmt.Errorf("dotenv refused")
		}
	}
	logPath := filepath.Join(root, "logs", "daily", time.Now().UTC().Format("20060102T150405.000000000")+"-manager.log")
	log, e := os.OpenFile(logPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer log.Close()
	cmd := exec.Command(filepath.Join(root, m.Manager))
	cmd.Dir = filepath.Join(root, "daily")
	cmd.Env = childEnvironment(os.Environ(), root, key)
	cmd.Stdout = log
	cmd.Stderr = log
	ownPath, created, e := processIdentity(windows.CurrentProcess())
	if e != nil {
		return e
	}
	r := runtimeRecord{PID: os.Getpid(), Executable: ownPath, Created: created, Event: eventName, State: "starting"}
	if e = cmd.Start(); e != nil {
		return e
	}
	r.ManagerPID = cmd.Process.Pid
	r.State = "running"
	if e = writeRecord(root, r); e != nil {
		return e
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	for {
		select {
		case e = <-done:
			r.State = "exited"
			r.Exit = "success"
			if e != nil {
				r.Exit = e.Error()
			}
			writeRecord(root, r)
			return e
		default:
		}
		state, err := windows.WaitForSingleObject(event, 200)
		if err != nil {
			return err
		}
		if state == windows.WAIT_OBJECT_0 {
			r.State = "stopping"
			writeRecord(root, r)
			if e = windows.GenerateConsoleCtrlEvent(windows.CTRL_C_EVENT, 0); e != nil {
				return e
			}
			// Keep the retained process handle and ownership on timeout; never kill an unknown tree.
			select {
			case e = <-done:
				r.State = "exited"
				r.Exit = "success"
				if e != nil {
					r.Exit = e.Error()
				}
				writeRecord(root, r)
				return e
			case <-time.After(45 * time.Second):
				r.State = "stop_timeout"
				writeRecord(root, r)
				e = <-done
				r.State = "exited"
				r.Exit = "success"
				if e != nil {
					r.Exit = e.Error()
				}
				writeRecord(root, r)
				return e
			}
		}
	}
}
func stop(root string) error {
	r, e := readRecord(root)
	if e != nil {
		return e
	}
	if r.State == "exited" {
		fmt.Println("Already stopped.")
		return nil
	}
	h, e := openExactProcess(r)
	if e != nil {
		return e
	}
	defer h.Close()
	self, _ := os.Executable()
	if !strings.EqualFold(self, r.Executable) || !strings.HasPrefix(r.Event, "Local\\LlamactlPortable-") {
		return fmt.Errorf("foreign supervisor refused")
	}
	name, e := windows.UTF16PtrFromString(r.Event)
	if e != nil {
		return e
	}
	event, e := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, name)
	if e != nil {
		return e
	}
	defer windows.CloseHandle(event)
	if e = windows.SetEvent(event); e != nil {
		return e
	}
	state, e := windows.WaitForSingleObject(h.Handle, 50000)
	if e != nil || state != windows.WAIT_OBJECT_0 {
		return fmt.Errorf("graceful stop not confirmed; no forced termination")
	}
	final, e := readRecord(root)
	if e != nil || final.PID != r.PID || final.State != "exited" || final.Exit != "success" {
		return fmt.Errorf("non-success shutdown; inspect retained logs")
	}
	fmt.Println("Manager exited gracefully; no forced termination.")
	return nil
}
func status(root string) error {
	r, e := readRecord(root)
	if os.IsNotExist(e) {
		fmt.Println("Not started.")
		return nil
	}
	if e != nil {
		return e
	}
	fmt.Printf("Supervisor state: %s; manager PID: %d\n", r.State, r.ManagerPID)
	if r.State == "exited" {
		return nil
	}
	h, e := openExactProcess(r)
	if e != nil {
		return e
	}
	h.Close()
	for _, path := range []string{"/api/v1/version", "/api/v1/resource-policy", "/api/v1/instances"} {
		b, code, e := request(root, "GET", path, nil)
		if e != nil {
			return e
		}
		if code != 200 {
			return fmt.Errorf("status HTTP %d", code)
		}
		fmt.Printf("%s: %s\n", path, b)
	}
	return nil
}
