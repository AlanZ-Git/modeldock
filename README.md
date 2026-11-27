# ModelDock

A single-node local-model workbench, selectively derived from MIT-licensed
llamactl. Inventory approved model directories, keep content/artifact identity
separate from names, save multiple named use-case recipes for the same model,
and operate llama.cpp or Strata through one controlled lifecycle and Web UI.
The inherited Go module and `LLAMACTL_*` compatibility environment names remain.

## r4 reusable load configurations

Named file-authoritative LOAD profiles explicitly bind `llama_cpp` or `strata` typed loading settings; ordinary prompts/generation remain caller-owned per request. Names are globally unique across the same manager service's instances and engines, with no engine-prefix requirement. CREATE or submitted loading fields explicitly require engine; a rename-only PUT `{name,expected_version}` preserves loading fields and appends a version without it. A saved engine cannot convert. Service-level `/api/v1/load-profiles?name=...`, `/{id}` and `/use` resolve the global name/exact ID to its owning instance, then enforce its existing capabilities; scoped routes remain. Manual duplicate names anywhere return409 (including scoped name operations), while exact ID stays deterministic. Query/use/delete/rename accept an optional matching engine assertion and reject a mismatch. Update/restore versions, use/release, and one-request PIN deletion are available in the product UI/API. Old recipe/evaluation publication and evidence rules remain unchanged. Windows candidates include a foreground fixed-config launcher; GPU UUID selection and short-run sampling expose resolved/unknown truth, not performance guarantees. See [r4 中文操作说明](docs/load-profiles-r4.zh-CN.md).

Runtime discovery: `GET /api` is a short versioned index with auth summary, exact **software-supported** engine IDs and direct URLs; it does not claim engines are installed/available in a deployment (authenticated dynamic target capabilities, otherwise unknown). `/api/engines/llama_cpp/parameters` and `/api/engines/strata/parameters` provide actual validator limits plus native INI/Strata mappings, meaning/unit/default/omission/null/0. `GET /api/guide` returns Chinese titles, purposes, applicable engines, stable topic URLs and a recommended entry; fetch individual complete topics as needed, starting with [discovery/save](docs/guide/discovery-save.md). Full current machine-readable OpenAPI is `/api/openapi.json`, composed from the existing control YAML and adapted legacy Swagger, not a third schema. Original demand-read `/api/openapi/control.yaml` and `/api/openapi/legacy.json` plus Swagger routes remain. Natural-language goals belong **only to the calling Agent**; server calls use typed structured fields, with no server NLP endpoint.

## Safety and scope

- One owned foreground engine tree at a time per manager, across daily use,
  evaluation and finite fit/estimator subprocesses. No adoption or killing of
  foreign processes. This is **not an OS-wide lock against unrelated programs or
  a second independently launched manager**; run one manager per node.
- Boot/revision/idempotency checks, owner pause, admission reservations, exact
  ready identities, bounded requests, cancellation and SQLite evidence use the
  existing controller/N1 mechanisms. Health 200 is not model readiness.
- Strata stop/unload closes admission and terminates its owned foreground tree;
  merely unloading is insufficient because Strata can lazily reload on inference.
- Automatic tuning returns **DRAFT recommendations**, not automatic daily apply.
  The external Agent can select bounded typed candidates or stop, never shell,
  arbitrary arguments or paths. Publication and saved-recipe apply are separate,
  explicitly confirmed actions. Restore changes configuration only; it never
  resumes an owner, starts an engine or loads a model.
- Available file ≠ verified artifact/configuration ≠ loaded model. llmfit estimates
  ≠ actual measurements. Unknown/stale required capacity fails closed.
- This is not a chat, model-store, training or agent platform. Inherited download
  features are not used by tuning or llmfit. No engines, models, installers,
  credentials, runtime state or private evidence are distributed here.

## Requirements

Source build only: Go 1.26+, C compiler for CGO/SQLite, Node 22.12+ and npm.
Tests additionally need Python 3 (standard library only). Normal prebuilt manager,
API/UI and Windows Agent operation require **none of Go, Node, a C compiler,
CUDA Toolkit or Python**. The optional external tuning client needs Python. A Python-based Strata installation
may itself require Python and its upstream dependencies locally.

Linux and Windows amd64 builds embed the rebuilt React UI. Windows operation
uses local Windows engine installations and local SQLite/state; Linux need not
be online. Cross-building is not Windows runtime, nested Job, driver or GPU
validation. Install compatible engines and prerequisites separately under local
administration. No service, startup, firewall, driver or installer changes are
performed by this candidate.

## Build and check

```sh
npm --prefix webui ci
npm --prefix webui run type-check
npm --prefix webui run build      # MUST precede Go embed/import tests
npm --prefix webui run test:run
go test ./...
go test -race ./pkg/config ./pkg/instance ./pkg/manager ./pkg/server
go vet ./...
python3 -m unittest discover -s tools/evaluator/tests
python3 -m unittest discover -s packaging/windows
```

Use `tools/build-candidates.sh NEW_OUTPUT_DIRECTORY` for Linux and, when
`WINDOWS_CC` is supplied, Windows CGO candidates. It rebuilds the UI first and sets
`main.version`, `main.commitHash` (actual HEAD or `unknown`), and `main.buildTime`.
For Windows-only builds, supply `WINDOWS_CC` and append
`--platform windows-amd64`; the one-argument invocation retains its prior behavior.
`MODELDOCK_VERSION` defaults to `0.1.0-integration-r4-portable2`. It does not download an engine
or install anything. See [build/package notes](packaging/windows/README.md).

For actual operation set `LLAMACTL_CONFIG_PATH` to a privately maintained config
and run the built `modeldock` / `modeldock.exe` in the foreground. Read
[configuration](docs/configuration.md), [authentication](docs/authentication.md),
[controlled admission](docs/controlled-admission.md), and
[dual-engine integration](docs/modeldock-engines.md) before enabling model work.
Do not point a candidate at an existing daily database or configuration.

## Runnable synthetic acceptance server

From the repository root after building the UI:

```sh
go run ./cmd/synthetic --state "$TMPDIR/modeldock-synthetic-new" \
  --engine-script tools/synthetic/engine.py
```

Use an absolute **new, nonexistent** state directory (`TMPDIR` must be set).
The command explicitly starts the actual product server, controller, SQLite and
embedded UI with process-backed fake engines, a tiny synthetic GGUF, and labeled
synthetic resources. It prints the loopback URL and the private `acceptance.json`
location, **not the management key**. The manifest points to a mode-0600
`management-key` file; inject that key into the ordinary login dialog/session,
never a URL or public report. Select instance `router` in the ModelDock panel.
Test engine switches, stop, owner pause/resume, estimator recommendations,
reconnect query and evidence. Ctrl-C stops only this harness and its owned trees.
No server is left running by an ordinary build or test.

```sh
go test ./pkg/server -run '^TestModelDock' -count=1 -v
```

The external mock-Agent HTTP test covers native Strata rules → two serialized
actual N1 synthetic measurements → external trial/stop decisions → persisted
DRAFT exact readback → original configuration restore. These tests are
**SYNTHETIC/no GPU**, not real AI, engine performance, model accuracy or business
quality evidence. Quality before speed; authentic classification/subtitle/OCR
samples are not included and no business-quality claim is made.

## Provenance and limits

See [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) and [LICENSE](LICENSE).
Preferred Windows engine: **llama.cpp b12359 / CUDA13.5**; the exact two official
asset URLs/digests, matching DLL layout, quoted absolute command, recovery GET →
independent verification → administrator PUT, and Agent continuation are in the
[integration guide](docs/modeldock-engines.md#windows-x64--preferred-b12359--cuda-135).
b12359/CUDA13.5 is a recommendation, not an admission allowlist: different builds/
runtimes or unknown versions only warn of unverified compatibility; they do not
block start/inference or require an extra override confirmation. Actual interface,
resource, owner, ownership and artifact checks remain; Strata constraints remain.
Record actual observed identities (or unknown) for measurements, never substitute
the recommended baseline. Manager version, adaptation baseline, observed executable build, engine runtime
and driver-supported CUDA are separate facts. Native compatibility remains
llama.cpp v1.0.0 / b12359. Strata is pinned to
v0.2.16 and llmfit to workspace 1.1.20; exact commits and actual adapter limits
are in the integration guide. Administrator executable hashes are local pins,
not remote attestation of a complete interpreter/module/library installation.
Real Strata runtime/GPU and target Windows acceptance must be verified separately.

## Public-source and release hygiene

Keep personal deployment notes and local exclusion terms in root `private/`
(Git-ignored), not in public docs or tests. Existing private operational records
can be referenced by a local index instead of copied. Never store secret values
in notes. `.gitignore` is not a compiler or package exclusion mechanism.

The normal build and package entry points run `tools/check-public-content.py`
against the source and resulting binary/ZIP (including embedded document bytes).
Supply a local UTF-8 literal list with `MODELDOCK_PRIVATE_TERMS` or `--deny-file`;
when present, `private/public-exclusions.txt` is used by those entry points.
The guard rejects private/runtime paths and common secret patterns; it is a
lightweight safeguard, not an exhaustive privacy or security proof. Review the
allowlisted public tree and release payload before publishing. The package
assembler requires clean committed source and records actual source identities.
