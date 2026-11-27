package manager

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"llamactl/pkg/resources"
)

func TestLoadProfileFilesRemainAuthoritative(t *testing.T) {
	s := loadProfileStore{dir: filepath.Join(t.TempDir(), "profiles")}
	p := LoadProfile{ID: strings.Repeat("a", 32), Name: "daily", Instance: "router", Version: 1, Versions: []LoadVersion{{Version: 1, SavedAt: time.Now(), LoadSettings: LoadSettings{Engine: "llama_cpp", Parameters: map[string]json.RawMessage{"context": json.RawMessage(`4096`)}}}}}
	if err := s.save(p, true); err != nil {
		t.Fatal(err)
	}
	snapshot, err := s.read(p.ID, p.Instance)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(s.path(p.ID)); err != nil {
		t.Fatal(err)
	}
	snapshot.Version++
	snapshot.Versions = append(snapshot.Versions, LoadVersion{Version: 2, LoadSettings: p.current().LoadSettings})
	if s.save(snapshot, false) == nil {
		t.Fatal("update recreated manually removed file")
	}
	for range 2 {
		s = loadProfileStore{dir: s.dir}
		ps, err := s.list("router")
		if err != nil || len(ps) != 0 {
			t.Fatal("resurrected", ps, err)
		}
		if _, err = s.find("router", p.ID, ""); err == nil {
			t.Fatal("missing ID found")
		}
		if _, err = s.find("router", "", "daily"); err == nil {
			t.Fatal("missing name found")
		}
	}
	if err = os.WriteFile(s.path(p.ID), []byte(`{"profile_id":"broken"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.read(p.ID, p.Instance); err == nil {
		t.Fatal("invalid file accepted")
	}
	if err = os.WriteFile(s.path(p.ID), []byte(`{"profile_id":"`+p.ID+`","profile_id":"`+p.ID+`"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.read(p.ID, p.Instance); err == nil {
		t.Fatal("duplicate fields accepted")
	}
}

func TestLoadProfileUnlinkAfterOpenCannotResurrect(t *testing.T) {
	s := loadProfileStore{dir: t.TempDir()}
	id := strings.Repeat("b", 32)
	path := s.path(id)
	if err := os.WriteFile(path, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err = s.writeOpened(f, id, []byte(`{"late":"update"}`)); err == nil {
		t.Fatal("late write reported success after unlink")
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("unlinked configuration resurrected", err)
	}
}

func TestConfiguredGPUIdentityUsesOneSnapshot(t *testing.T) {
	const uuid = "GPU-abcdef00-0000-0000-0000-000000000002"
	s := resources.Snapshot{GPU: resources.GPU{Available: true, Devices: []resources.Device{{Index: 0, UUID: "GPU-00000000-0000-0000-0000-000000000000"}, {Index: 2, UUID: strings.ToUpper(uuid)}}}}
	devices, err := configuredGPUDevices(s, []string{uuid})
	if err != nil || len(devices) != 1 || devices[0].Index != 2 {
		t.Fatal("UUID mapping not exact", devices, err)
	}
	for _, missing := range []resources.Snapshot{{}, {GPU: resources.GPU{Available: true, Stale: true, Devices: s.GPU.Devices}}, {GPU: resources.GPU{Available: true, Devices: s.GPU.Devices[:1]}}} {
		if _, err = configuredGPUDevices(missing, []string{uuid}); err == nil {
			t.Fatal("unknown mapping silently selected another device")
		}
	}
}

func TestLoadSamplingMissingNeverClaimsMargin(t *testing.T) {
	start := time.Now().Add(-12 * time.Second)
	a := newDeploymentResources(resources.Snapshot{}, false, "router", start)
	a.observe(resources.Snapshot{}, false, "router")
	r := a.result()
	if r.MissingSnapshots != 1 || r.ReadAttempts != 1 || r.MarginConclusion != "unknown_not_a_capacity_guarantee" || r.SampleClass != "longer_observation_incomplete_not_comparable" {
		t.Fatal(r)
	}
	if r.DistinctSnapshots != 0 || len(r.Limitations) < 4 {
		t.Fatal(r)
	}
	at := time.Now()
	s := resources.Snapshot{SampledAt: &at}
	a.observe(s, true, "router")
	r = a.result()
	if r.Metrics["host.ram_used"].Mean != nil || r.Metrics["host.ram_used"].Missing != 1 {
		t.Fatal("missing memory inferred", r)
	}
	if r.SampleClass == "comparison_candidate_not_stability_proof" {
		t.Fatal("missing measurements comparable")
	}
}
