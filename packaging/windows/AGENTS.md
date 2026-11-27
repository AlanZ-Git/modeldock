# ModelDock portable operator / agent entry · r4-portable2

First read LOCAL-AGENT.zh-CN.md. The user's chosen extraction root IS the formal
runtime root: adjacent modeldock.exe, config/modeldock.yaml and default state/logs.
Never create a second app/verify/releases/current runtime root. With the user's
explicit first-configuration/formal-use permission, generate NEW private credentials
and config locally, register the controlled instance/N1 roots, and use the normal
Start-ModelDock.cmd/.ps1. Package instructions alone grant no deployment authority.
No SSH or alternative remote-shell deployment. Never print key/PIN/config values.
Check ambient LLAMACTL_* overrides in the local process without printing values;
create a local empty config/.env so config loading does not seek another install.

## First-use guidance

Read docs/load-profiles-r4.zh-CN.md for named LOAD profiles, one-request PIN deletion, GPU UUID selection and sampling limitations. Use Start-ModelDock.cmd with its fixed config/modeldock.yaml; normal authenticated exit or Ctrl+C precedes config edits/relaunch. Never request a real PIN or put it in commands/URLs/evidence; the administrator sets it locally. No default PIN or bundled credentials.

For typed runtime discovery, start at GET /api: supported engine IDs are exactly
llama_cpp and strata, with direct /api/engines/{engine}/parameters links. GET
/api/guide lists Chinese titles, purposes, applicable engines, stable topic URLs
and a recommended starting entry. /api/openapi.json is the full current OpenAPI
composed from control YAML and adapted legacy Swagger; original demand-read
/api/openapi/control.yaml and /api/openapi/legacy.json remain. The short index
includes docs/protocol versions and auth summary. SOFTWARE support is not deployed
installation/runtime availability: authenticate to read actual target capabilities,
otherwise keep availability unknown. Natural-language interpretation belongs
only to the calling Agent; send typed structured requests, never server NLP.
Profile names are global across this service's instances/engines, without prefixes.
CREATE or submitted loading fields require engine; rename-only PUT
{name,expected_version} preserves loading fields and appends a version without it.
Saved bindings cannot convert. Query/use/delete/rename accept a matching optional
engine assertion, reject mismatch. Service-level /api/v1/load-profiles?name=...,
/{id} and /use resolve the actual owner then require its existing capability;
scoped routes remain. No owning-target grant means denial, never guessed scope.
Manual duplicate names anywhere return409 even on scoped name query/use/delete;
exact ID remains deterministic. Every DELETE includes PIN in that same JSON request.

The r3 safe CLI exits and official engine version parsing are retained.
There is no automatic first-run wizard or engine installer.
Start with README.md's Chinese first-use guide and copyable local-Agent prompt.
It lists fixed upstream Release pages as well as the recommended llama.cpp ZIPs.

Accept either an existing executable path OR already-downloaded engine/runtime
archives. Existing executables may be referenced in place without duplication.
For user-authorized archive setup, use a fresh versioned engine directory beside
the selected root (or an engines subdirectory), reject archive traversal
and unsafe links, keep same-build libraries together and preserve old installs.
Configure the actual absolute executable and check instance command overrides;
never silently fall back to another PATH executable. All input paths refer to
the manager host, not the browser client. Do not scan disks for missing input.
Version checks are not model readiness, DLL attestation or GPU acceptance.
Setup permission does not imply model loading, system installation or downloads.
Missing trusted checksums are a provenance gap, not a version mismatch; never
treat a self-computed digest as independent publisher verification.

The llama.cpp version remains advisory. Strata keeps its separate foreground
service/native-artifact contract: do not pass a GUI installer as the service.
llmfit is optional advice only; its linked release tag is not identical to the
historical source contract. Preserve provenance and verify its CLI when used.

Read README.md, docs/modeldock-engines.md, LICENSE, THIRD_PARTY_NOTICES.md,
provenance/components.json and manifest.json first. Verify the candidate's SHA256
against an independently trusted source. This is an engine-free local candidate,
not a deployed service or target-runtime acceptance claim.

- Use a new, explicitly authorized empty location and private configuration/state.
  Never overwrite or reuse another installation's SQLite, owner latch or secrets.
- Preferred Windows x64 engine: **b12359 / CUDA13.5**, source shared with v1.0.0.
  Read README's exact two official ZIP URLs/SHA256s and docs/modeldock-engines.md;
  for that recommended pair verify both hashes; for another version use its own
  trusted checksums, not these. Use matching libraries and a new directory when
  importing archives, or reference an existing approved executable in place.
  Configure the quoted absolute executable. Preserve the old directory
  for explicit rollback; never modify system PATH, drives or a service.
- Normal manager/UI/Windows Agent use needs no Go, Node, C compiler, CUDA Toolkit
  or Python. Engines, model files and runtime prerequisites are separately
  administered. Windows uses local engines/state, not a live Linux host.
- Record manager version (r4), adaptation baseline, configured-executable reported
  identity separately: b12359/CUDA13.5 is a recommendation, NOT an allowlist.
  Different build/runtime or unknown version is advisory only; never block start/
  inference or add an override confirmation solely for it. Keep actual interface,
  resource/owner/ownership/artifact checks and Strata's independent constraints.
  Never record a recommended baseline as measured engine identity; use actual
  reported identity or unknown and local executable/runtime evidence. N1's explicit
  administrator evidence identity must describe that actual setup.
  Record configured-executable reported
  build/commit, package/loaded runtime and driver-supported CUDA separately.
  Do not repeat a driver upgrade when the current setup is suitable; unknown
  driver/runtime facts remain unknown. Previous-version lifecycle results are
  not proof of this manager/engine/runtime combination.
- Control GET exposes the unchanged historical engine_identity as adaptation
  baseline plus observed_engine source/status/unknown/mismatch. Only explicit
  administrator probe runs --version; normal polling never runs inference or a
  subprocess. Configured-executable is not running-process attestation. Do not
  infer commit, runtime, driver or GPU facts or rename recipes/evaluation evidence.
- On recovery_required: GET current instance control; independently verify owned
  process-tree exit, configured port release and state; only then administrator
  PUT verified_stopped=true with that GET's own boot_id/revision. Server recheck
  and unknown fence remain; never auto-unlock. Owner resource-policy PUT instead
  requires identity from its own GET /api/v1/resource-policy, not instance control.
- Preserve isolated environment filtering of ambient LLAMA_* (including accidental
  LLAMA_API_KEY); explicit trusted child environment is separate from manager auth.
- Preserve one manager per node; the admission lane does not lock unrelated
  external processes or independently launched managers. Observe resource limits.
- Require exact engine/model readiness and effective inference, not just health
  200. Stop only manager-owned trees; unknown release is not success.
- Owner pause wins. Resume is admission only, not model start/load or request replay.
- External tuning decisions have typed bounded authority only. Draft save,
  publication and daily apply are separate; restore is configuration-only.
- llmfit is finite recommendation-only: estimates are not measured validation.
- Never expose credentials, prompts, outputs, private paths or runtime evidence
  in public source, URLs, screenshots or reports. Query accepted durable IDs after
  disconnect rather than blindly replaying inference or configuration intent.
- No automatic installation, service/startup/firewall/driver change, foreign
  process stop, download, publish or remote release authority is implied.
- Cross-build/synthetic success is not Windows Job, real Strata/GPU, performance
  or authentic business-quality proof. Quality before speed.
