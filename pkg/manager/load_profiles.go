package manager

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"llamactl/pkg/instance"
)

// Load profiles deliberately have no request contract, publication or evidence
// level. Files are authoritative; SQLite execution history is never a fallback.
type LoadSettings struct {
	Engine         string                     `json:"engine"`
	ArtifactID     string                     `json:"artifact_id"`
	ArtifactDigest string                     `json:"artifact_manifest_digest"`
	Parameters     map[string]json.RawMessage `json:"parameters"`
}
type LoadVersion struct {
	Version int       `json:"version"`
	SavedAt time.Time `json:"saved_at"`
	LoadSettings
}
type LoadProfile struct {
	ID       string        `json:"profile_id"`
	Name     string        `json:"name"`
	Instance string        `json:"instance"`
	Version  int           `json:"version"`
	Versions []LoadVersion `json:"versions"`
}

func (p LoadProfile) current() LoadVersion { return p.Versions[len(p.Versions)-1] }

type loadProfileStore struct {
	mu  sync.Mutex
	dir string
}

func validProfileID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for _, c := range id {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
func (s *loadProfileStore) path(id string) string { return filepath.Join(s.dir, id+".json") }
func profileFileError(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return protocolError("n1_not_found")
	}
	return protocolError("load_profile_file_unavailable")
}
func (s *loadProfileStore) read(id, inst string) (LoadProfile, error) {
	p, err := s.readFile(id)
	if err == nil && inst != "" && p.Instance != inst {
		return LoadProfile{}, protocolError("n1_not_found")
	}
	return p, err
}

// Resolution and name reservation share the authoritative files and store lock.
func (s *loadProfileStore) readFile(id string) (LoadProfile, error) {
	var p LoadProfile
	if !validProfileID(id) {
		return p, protocolError("n1_not_found")
	}
	info, err := os.Lstat(s.path(id))
	if err != nil {
		return p, profileFileError(err)
	}
	if !info.Mode().IsRegular() {
		return p, protocolError("load_profile_file_invalid")
	}
	f, err := os.Open(s.path(id))
	if err != nil {
		return p, profileFileError(err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 1<<20+1))
	if err != nil || len(b) > 1<<20 || instance.StrictJSON(b, &p) != nil || p.ID != id || p.Instance == "" || p.Name == "" || len(p.Name) > 128 || len(p.Versions) == 0 || p.Version != len(p.Versions) {
		return p, protocolError("load_profile_file_invalid")
	}
	engine := p.Versions[0].Engine
	for idx, v := range p.Versions {
		if v.Version != idx+1 || v.Engine != engine || engine != "llama_cpp" && engine != "strata" {
			return p, protocolError("load_profile_file_invalid")
		}
	}
	return p, nil
}
func (s *loadProfileStore) list(inst string) ([]LoadProfile, error) {
	out := []LoadProfile{}
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, profileFileError(err)
	}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".json")
		if !validProfileID(id) {
			continue
		}
		p, err := s.readFile(id)
		if err != nil || inst != "" && p.Instance != inst {
			continue
		}
		out = append(out, p)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Name < out[b].Name })
	return out, nil
}
func (s *loadProfileStore) find(inst, id, name string) (LoadProfile, error) {
	if id != "" && name == "" {
		return s.read(id, inst)
	}
	if name != "" && id == "" {
		// Even scoped name lookups must detect manual cross-instance duplicates.
		ps, err := s.list("")
		if err != nil {
			return LoadProfile{}, err
		}
		var found *LoadProfile
		for _, p := range ps {
			if p.Name == name {
				if found != nil {
					return LoadProfile{}, protocolError("load_profile_name_conflict")
				}
				cp := p
				found = &cp
			}
		}
		if found != nil && (inst == "" || found.Instance == inst) {
			return *found, nil
		}
	}
	return LoadProfile{}, protocolError("n1_not_found")
}

// Updating the existing inode (never rename/recreate) is intentional: concurrent
// manual unlink wins, even if it occurs while this descriptor is being written.
// A crash/partial manual edit can leave invalid JSON, which fails closed. Back up
// that one file administratively if desired; no automatic resurrection exists.
func (s *loadProfileStore) save(p LoadProfile, create bool) error {
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil || len(b) > 1<<20 {
		return protocolError("load_profile_capacity")
	}
	flags := os.O_WRONLY
	if create {
		if err = os.MkdirAll(s.dir, 0700); err != nil {
			return profileFileError(err)
		}
		flags |= os.O_CREATE | os.O_EXCL
	}
	f, err := os.OpenFile(s.path(p.ID), flags, 0600)
	if err != nil {
		return profileFileError(err)
	}
	defer f.Close()
	return s.writeOpened(f, p.ID, b)
}

func (s *loadProfileStore) writeOpened(f *os.File, id string, b []byte) error {
	_, err := f.WriteAt(b, 0)
	if err == nil {
		err = f.Truncate(int64(len(b)))
	}
	if err == nil {
		err = f.Sync()
	}
	if err != nil {
		return profileFileError(err)
	}
	written, e := f.Stat()
	current, e2 := os.Stat(s.path(id))
	if e != nil || e2 != nil || !os.SameFile(written, current) {
		return protocolError("n1_not_found")
	}
	return nil
}
func (im *instanceManager) validateLoad(ctx context.Context, n *n1Coordinator, inst *instance.Instance, v LoadSettings) (LoadSettings, error) {
	if v.Engine != "llama_cpp" && v.Engine != "strata" {
		return v, protocolError("unsupported_engine")
	}
	patch, err := instance.NormalizeControlPatch(n1JSON(v.Parameters))
	if err != nil {
		return v, protocolError("unsupported_parameter")
	}
	v.Parameters = patch
	// Reject even null cross-engine keys; a profile is a complete typed snapshot,
	// not a patch that inherits parameters from the previous engine.
	for k := range patch {
		if _, ok := instance.EngineParameters(v.Engine)[k]; !ok {
			return v, protocolError("unsupported_parameter")
		}
	}
	_, err = im.n1Candidate(ctx, n, inst, N1Candidate{Engine: v.Engine, ArtifactID: v.ArtifactID, ArtifactDigest: v.ArtifactDigest, Deployment: v.Parameters}, nil)
	return v, err
}

// ResolveLoadProfile only identifies the owner. The HTTP caller must authorize
// that actual instance before dispatch; dispatch rechecks the selector under this
// same lock so a concurrent rename/manual move cannot change the authorized target.
func (im *instanceManager) ResolveLoadProfile(id, name string) (p LoadProfile, err error) {
	defer func() { err = n1Error(err) }()
	n := im.initN1()
	if n.err != nil {
		return p, n.err
	}
	n.profiles.mu.Lock()
	defer n.profiles.mu.Unlock()
	return n.profiles.find("", id, name)
}

func profileEngine(engine string, p LoadProfile) error {
	if engine != "" && engine != p.current().Engine {
		return protocolError("load_profile_engine_mismatch")
	}
	return nil
}

func (im *instanceManager) n1LoadProfiles(ctx context.Context, n *n1Coordinator, inst *instance.Instance, scope, method string, parts []string, body []byte, query map[string][]string) (int, any, error) {
	s := &n.profiles
	s.mu.Lock()
	defer s.mu.Unlock()
	var supplied map[string]json.RawMessage
	if json.Unmarshal(body, &supplied) == nil {
		if raw, present := supplied["engine"]; present {
			var engine string
			if json.Unmarshal(raw, &engine) != nil || engine == "" {
				return 0, nil, protocolError("invalid_config")
			}
		}
	}
	for key, values := range query {
		if len(values) != 1 || values[0] == "" || !(key == "name" && len(parts) == 1 && (method == "GET" || method == "DELETE") || key == "engine" && method == "GET" && len(parts) <= 2) {
			return 0, nil, protocolError("invalid_config")
		}
	}
	if method == "GET" && len(parts) <= 2 {
		id, name := "", ""
		if len(parts) == 2 {
			id = parts[1]
		} else if len(query["name"]) == 1 {
			name = query["name"][0]
		} else {
			if len(query) != 0 {
				return 0, nil, protocolError("invalid_config")
			}
			ps, e := s.list(inst.Name)
			return 200, map[string]any{"profiles": ps}, e
		}
		p, e := s.find(inst.Name, id, name)
		if e == nil && len(query["engine"]) == 1 {
			e = profileEngine(query["engine"][0], p)
		}
		return 200, p, e
	}
	deleteByName := len(parts) == 1 && method == "DELETE" && len(query["name"]) == 1
	if len(parts) == 2 && method == "DELETE" || deleteByName {
		var req struct {
			PIN    string `json:"admin_pin"`
			Engine string `json:"engine,omitempty"`
		}
		if n1Decode(body, &req) != nil || !im.globalConfig.CheckLoadProfilePIN(req.PIN) {
			return 0, nil, protocolError("load_profile_delete_denied")
		}
		id, name := "", ""
		if deleteByName {
			name = query["name"][0]
		} else {
			id = parts[1]
		}
		p, e := s.find(inst.Name, id, name)
		if e != nil {
			return 0, nil, e
		}
		if e = profileEngine(req.Engine, p); e != nil {
			return 0, nil, e
		}
		if e = os.Remove(s.path(p.ID)); e != nil {
			return 0, nil, profileFileError(e)
		}
		return 200, map[string]any{"deleted": true, "profile_id": p.ID}, nil
	}
	if method == "POST" && (len(parts) == 3 && parts[2] == "use" || len(parts) == 2 && parts[1] == "use") {
		var req struct {
			n1Envelope
			ProfileID   string `json:"profile_id,omitempty"`
			ProfileName string `json:"profile_name,omitempty"`
			Version     int    `json:"version,omitempty"`
			IdleSeconds int    `json:"idle_seconds,omitempty"`
			Engine      string `json:"engine,omitempty"`
		}
		if e := n1Decode(body, &req); e != nil {
			return 0, nil, e
		}
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(body, &fields)
		_, hasID := fields["profile_id"]
		_, hasName := fields["profile_name"]
		if len(parts) == 3 {
			if hasID || hasName {
				return 0, nil, protocolError("invalid_config")
			}
			req.ProfileID = parts[1]
		} else if hasID == hasName || hasID && req.ProfileID == "" || hasName && req.ProfileName == "" {
			return 0, nil, protocolError("invalid_config")
		}
		p, e := s.find(inst.Name, req.ProfileID, req.ProfileName)
		if e != nil {
			return 0, nil, e
		}
		if e = profileEngine(req.Engine, p); e != nil {
			return 0, nil, e
		}
		if req.Version != 0 && req.Version != p.Version {
			return 0, nil, protocolError("revision_conflict")
		}
		req.Version = p.Version
		use := n1Use{n1Envelope: req.n1Envelope, ProfileID: req.ProfileID, ProfileName: req.ProfileName, Version: req.Version, IdleSeconds: req.IdleSeconds}
		return im.n1Accept(ctx, n, inst, scope, "switch", n1JSON(use), &p)
	}
	var req struct {
		Name     string `json:"name"`
		Expected int    `json:"expected_version"`
		Restore  int    `json:"restore_version"`
		LoadSettings
	}
	if e := n1Decode(body, &req); e != nil {
		return 0, nil, e
	}
	create := len(parts) == 1 && method == "POST"
	update := len(parts) == 2 && method == "PUT"
	restore := len(parts) == 3 && parts[2] == "restore" && method == "POST"
	if !create && !update && !restore {
		return 0, nil, protocolError("n1_not_found")
	}
	var p LoadProfile
	if create {
		p = LoadProfile{ID: newControlID(), Instance: inst.Name}
		if req.Expected != 0 || req.Restore != 0 {
			return 0, nil, protocolError("invalid_config")
		}
	} else {
		var e error
		p, e = s.read(parts[1], inst.Name)
		if e != nil {
			return 0, nil, e
		}
		if req.Expected != p.Version {
			return 0, nil, protocolError("revision_conflict")
		}
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil {
		return 0, nil, protocolError("invalid_config")
	}
	_, artifact := fields["artifact_id"]
	_, digest := fields["artifact_manifest_digest"]
	_, parameters := fields["parameters"]
	renameOnly := update && !artifact && !digest && !parameters
	v := req.LoadSettings
	if restore {
		if req.Restore < 1 || req.Restore > len(p.Versions) || req.Engine != "" || req.ArtifactID != "" || req.ArtifactDigest != "" || req.Parameters != nil || req.Name != "" {
			return 0, nil, protocolError("invalid_config")
		}
		v = p.Versions[req.Restore-1].LoadSettings
	} else {
		if req.Restore != 0 || !renameOnly && req.Engine == "" {
			return 0, nil, protocolError("invalid_config")
		}
		if !create {
			if e := profileEngine(req.Engine, p); e != nil {
				return 0, nil, e
			}
		}
		if renameOnly {
			v = p.current().LoadSettings
		}
		p.Name = strings.TrimSpace(req.Name)
	}
	if p.Name == "" || len(p.Name) > 128 || strings.ContainsAny(p.Name, "\r\n\x00") {
		return 0, nil, protocolError("invalid_config")
	}
	// One directory and the same lock reserve names across the entire manager,
	// including other instances/engines, without exposing their profiles.
	ps, e := s.list("")
	if e != nil {
		return 0, nil, e
	}
	for _, other := range ps {
		if other.ID != p.ID && other.Name == p.Name {
			return 0, nil, protocolError("load_profile_name_conflict")
		}
	}
	if !renameOnly {
		v, e = im.validateLoad(ctx, n, inst, v)
		if e != nil {
			return 0, nil, e
		}
	}
	if len(p.Versions) >= 128 {
		return 0, nil, protocolError("load_profile_capacity")
	}
	p.Version++
	p.Versions = append(p.Versions, LoadVersion{Version: p.Version, SavedAt: time.Now().UTC(), LoadSettings: v})
	if e = s.save(p, create); e != nil {
		return 0, nil, e
	}
	status := 200
	if create {
		status = 201
	}
	return status, p, nil
}
