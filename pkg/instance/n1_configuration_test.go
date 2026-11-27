package instance

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestN1ConfigurationRestoreMappingAndDetachedSnapshot(t *testing.T) {
	inst, _ := protocolFixture(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	original := inst.N1Configuration()
	if len(original.Mappings) == 0 {
		t.Fatal("missing fixture mappings")
	}
	var id string
	for key := range original.Mappings {
		id = key
		break
	}
	if original.Parameters[id] == nil {
		original.Parameters[id] = map[string]json.RawMessage{}
	}
	original.Parameters[id]["context"] = json.RawMessage(`2048`)
	if string(inst.N1Configuration().Parameters[id]["context"]) == "2048" {
		t.Fatal("snapshot aliases live options")
	}
	next, err := inst.RestoreN1Configuration(original)
	if err != nil {
		t.Fatal(err)
	}
	if string(next.Control.Models[id].Parameters["context"]) != "2048" {
		t.Fatal("parameter not restored")
	}
	if inst.IsRunning() {
		t.Fatal("configuration restore started process")
	}
	original.Mappings[id] = "changed"
	if _, err := inst.RestoreN1Configuration(original); err == nil {
		t.Fatal("changed mapping accepted")
	}
	delete(original.Mappings, id)
	if _, err := inst.RestoreN1Configuration(original); err == nil {
		t.Fatal("missing mapping accepted")
	}
}
