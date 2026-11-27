package config

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestEngineLaneOwnsTreeUntilConfirmedExit(t *testing.T) {
	d := &AdmissionDomain{}
	bind, ok := d.ClaimEngine()
	if !ok {
		t.Fatal("first owner rejected")
	}
	if _, ok := d.ClaimEngine(); ok {
		t.Fatal("second prelaunch owner admitted")
	}
	done := make(chan struct{})
	bind(done)
	bind(nil) // A deferred prelaunch release cannot undo the bound live tree.
	if _, ok := d.ClaimEngine(); ok {
		t.Fatal("second live owner admitted")
	}
	close(done)
	bind2, ok := d.ClaimEngine()
	if !ok {
		t.Fatal("confirmed exit did not release lane")
	}
	bind2(nil)
	bind3, ok := d.ClaimEngine()
	if !ok {
		t.Fatal("failed prelaunch claim did not release lane")
	}
	bind3(nil)
}

func TestEngineLaneConcurrentOwners(t *testing.T) {
	d := &AdmissionDomain{}
	var owners atomic.Int32
	var wg sync.WaitGroup
	done := make(chan struct{})
	for range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if bind, ok := d.ClaimEngine(); ok {
				owners.Add(1)
				bind(done)
			}
		}()
	}
	wg.Wait()
	if owners.Load() != 1 {
		t.Fatalf("independent owners: %d", owners.Load())
	}
	close(done)
}
