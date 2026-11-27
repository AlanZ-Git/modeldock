# ModelDock controlled engines and bounded recommendations

## Adapter reference contracts (not a llama.cpp version allowlist)

| Component | Contract | Source |
|---|---|---|
| llama.cpp | v1.0.0 / b12359, `b1b770d90d94cad9e9ea5b993bdbc383a522fb28` | https://github.com/ggml-org/llama.cpp |
| Strata | v0.2.16, `64524fb9fc82222ddce554c0643b64f056ec8366` | https://github.com/Niko1221/Strata |
| llmfit | workspace 1.1.20, `26450cccaf3a3f14b1822875f2473847a744a718` | https://github.com/AlexsJones/llmfit |

### Fixed upstream Release pages for this package

- llama.cpp b12359: https://github.com/ggml-org/llama.cpp/releases/tag/b12359
- Strata v0.2.16: https://github.com/Niko1221/Strata/releases/tag/v0.2.16
- Optional llmfit v1.1.20: https://github.com/AlexsJones/llmfit/releases/tag/v1.1.20

These are version-specific references, not moving latest links or automatic
installation instructions. The llmfit Release points to `bb5771394e88e352c266f4bf8bdb7a5295a998a8`,
not the historical source contract above: a shared version number does not prove
identical bytes or tested CLI compatibility. Nothing in this docs-only repack
changes the original adapter, source identities or acceptance boundaries.

For the first Windows run, follow the package README: reference an approved
existing executable in place, or have the local Agent unpack user-provided
archives into a new versioned engine directory. Do not mix engine DLLs into the
manager root. The selected package extraction root is the formal manager root;
config and default state/logs stay inside it. External engines/models are referenced
in place. See LOCAL-AGENT.zh-CN.md in the binary package. All paths are local to the manager host.
Check instance command overrides as well as global backend configuration.
This is document-led setup, not an automatic first-run wizard. Strata requires
the foreground service/native-artifact setup below; a desktop installer/source
archive is not by itself a configured ModelDock backend. llmfit is optional and
not required for llama.cpp inference.

The Strata adapter was checked against `terminal/strata_cli/tune_commands.py`,
`terminal/strata_control/{autotune,tune_session,tune_knobs,user_args}.py`, and
`terminal/serve/server.py` at the exact commit, not an older research note.
The llmfit adapter follows its structured `recommend` CLI and projected JSON
model fields. Nothing auto-installs or fetches these executables.

## Windows x64 · preferred b12359 / CUDA 13.5

The r2 manager version is `0.1.0-integration-r2`, **not** an engine build or CUDA
version. The adaptation baseline is llama.cpp **b12359 / v1.0.0**, source
`b1b770d90d94cad9e9ea5b993bdbc383a522fb28`. The engine ZIP's **CUDA 13.5 runtime**
and the driver's **supported CUDA version** are different facts. A CUDA number in
`nvidia-smi` does not prove an installed Toolkit, selected engine or loaded DLLs.
The user has already upgraded the driver; the new driver number is unknown. Do
not request/repeat that upgrade or invent its number.

For the recommended reference combination, these exact official assets and hashes
are provided below. Other locally runnable llama.cpp builds/CUDA runtimes are
allowed; a different or unobservable version only warns that compatibility is
unverified. It does not block start/inference or require an extra confirmation or
unlock. Actual unsupported parameters/interfaces still report errors, and resource,
owner, process-ownership and artifact-integrity checks remain. Strata retains its
independent interface/artifact constraints. This delivery does not chase latest.

| Official b12359 asset | SHA256 (GitHub asset digest) |
|---|---|
| https://github.com/ggml-org/llama.cpp/releases/download/b12359/llama-b12359-bin-win-cuda-13.5-x64.zip | `1de9ca1ff408d6e348ea0007c6880ad2393311a02e7799bcde26dc16daef03dd` |
| https://github.com/ggml-org/llama.cpp/releases/download/b12359/cudart-llama-bin-win-cuda-13.5-x64.zip | `c2bf4cc202bfbaaa7a0b75f5082457c3811326947bb216059b72839d844e9cba` |

With explicit local permission, verify each downloaded ZIP using PowerShell
`Get-FileHash -Algorithm SHA256`. Extract into a **new, separate versioned engine
directory**, for example `C:\Model Engines\llama-b12359-cuda13.5`. Keep the matching
engine and cudart DLLs from these two archives together with `llama-server.exe`
(as laid out by the archives); do not copy DLLs from b11717/CUDA13.4, another CUDA
build or a system Toolkit. Preserve the previous engine directory/config for
explicit rollback. No system PATH, drive, service, startup or driver change is
needed. If a required Microsoft VC++ x64 runtime is missing, report the exact
missing prerequisite for separate administrator approval; do not silently install.

Private YAML example (synthetic placement; keep model paths/auth private):

```yaml
backends:
  llama-cpp:
    command: '"C:\Model Engines\llama-b12359-cuda13.5\llama-server.exe"'
    args: []
    environment: {}
    docker:
      enabled: false
```

`command` names **one executable**, optionally enclosed in a quote pair; it is
not shell text. Do not append CLI arguments to it. This same path handling is used
by normal launch and the three backend diagnostic endpoints. An instance's
administrator `command` override takes precedence for its control observation;
backend-wide diagnostics describe the global backend configuration, not every
instance. Diagnostics use only `--version`, `--list-devices` or `--help`, not the
server/model args. They use a 10-second deadline, request/owner cancellation,
bounded 64-KiB stdout and stderr, redacted success output and safe error codes.
Nonlocal/Docker configurations are unsupported, never replaced with a host PATH
binary. The manager's single owned-engine lane can reject diagnostics while an
engine/finite task owns it; a diagnostic is not permission to load another model.

Normal manager/UI and Windows Agent operation need **no Go, Node, C compiler,
CUDA Toolkit or Python**. Build dependencies are for source development only.
Python is needed only for the optional external tuning client or a separately
chosen Python-based Strata installation, not llama.cpp management.

### Minimal local Windows Agent continuation (not a runtime acceptance claim)

1. Verify the manager ZIP's independent SHA256 and every manifest file; extract
   to a new manager location with private, new SQLite/config/state. Do not reuse
   a daily DB or overwrite the old manager/engine.
2. Verify the two official engine asset hashes above, matching DLL placement and
   the private absolute command. Run only one manager in the foreground, loopback.
3. Authenticate; read `GET /api/v1/instances/{name}/control`. Baseline identity is
   not observed identity. Explicit admin `GET .../control?probe_engine=true` (or
   **Probe configured executable version** in ModelDock) runs only `--version`.
   Inspect `observed_engine.source/status/reason/build/commit/baseline_match`.
   Unknown/mismatch is an advisory, not a version admission failure, and is not
   baseline compatibility proof. This is
   **configured-executable**, never running-process attestation; runtime/driver/GPU
   remain unestablished. Do not send inference merely to fill display fields.
4. Follow the recovery workflow below. Only after local permission/resource and
   owner checks, use a known approved model for a minimal apply → exact ready →
   effective inference → stop/owned-tree and port release check. Keep any raw
   paths, keys and model/business data private. Resume never starts/loads.
5. Record actual manager version/hash, engine-reported build/commit, observed
   runtime/DLL evidence and driver support separately. Missing/unverified facts
   remain unknown. This Linux development/cross-build cannot prove Windows Job,
   CUDA13.5/GPU operation, throughput or business quality.

The user-provided Windows lifecycle report for **r1 + b11717 / reported CUDA13.4**
provides limited historical lifecycle evidence only. It did not run this r2
manager or the preferred b12359/CUDA13.5 engine, and cannot attest either.

### First-boot recovery and separate identities

A new boot starts **unknown**, intentionally. On `recovery_required`:

1. **GET `/api/v1/instances/{name}/control`** for a current safe snapshot.
2. Independently verify instance state, exit of the **owned** process tree and
   release of the configured port. Do not adopt/kill a foreign process or treat
   `running=false` alone as proof. Unknown ownership/release stays fenced.
3. Only an administrator who has verified stopped may **PUT that same resource**:
   `{"boot_id":"<from current control GET>","expected_revision":0,"verified_stopped":true}`.
   Replace `0` with that GET's actual revision. The server rechecks tree, port and
   preset consistency; failed/ambiguous verification must not be auto-unlocked.
4. Read control again; recovery only establishes stopped, never owner resume,
   engine start, model load or ready. Refresh/re-verify on boot/revision conflict.

**Resource-policy is a different resource/identity.** Before owner-policy PUT,
GET `/api/v1/resource-policy` and use **its own** `boot_id` and `revision` as
`expected_revision`. Never copy those from instance control (or vice versa).
`environment_policy: isolated` continues filtering ambient `LLAMA_*`/`STRATA_*`;
a stray host `LLAMA_API_KEY` is an engine-side contamination risk, not a reason to
reuse it as the manager management key. Explicit trusted backend/instance auth
and runtime environment retain their precedence; inspect them privately.

## Local administrator setup

Keep config, executable, interpreter modules, native libraries and model files
in administrator-controlled read-only placements. Use absolute local paths and
SHA256 of approved bytes, never a downloaded command or an Agent-provided path.
Hashes are checked before use; they do not eliminate local filesystem TOCTOU or
attest every interpreter import/shared library. Do not let untrusted users modify
these files or the approved working directory/environment.

Application YAML shape (placeholders must be replaced privately):

```yaml
backends:
  custom:
    strata:
      command: "<absolute approved foreground Strata executable>"
      sha256: "<64 hex SHA256>"
      args: []
      environment: {}
n1:
  instance: router
  roots:
    approved: "<absolute approved model directory>"
  strata_models:
    "<verified artifact manifest digest>":
      config: "<absolute approved Strata run JSON>"
      config_sha256: "<64 hex SHA256>"
      engine_sha256: "<SHA256 of native exe named in run JSON>"
      model_name: "<original approved config model_name>"
      engine_version: "<exact native engine version from loaded v1/status>"
  llmfit:
    command: "<absolute llmfit 1.1.20 executable>"
    sha256: "<64 hex SHA256>"
```

If a reviewed local Strata launcher needs literal prefix arguments (for example
an absolute Python entry file), administrators may configure those through the
existing custom-command seam. No shell expansion; no placeholder-bearing prefix
arguments or additional option overrides. Pinning the interpreter alone does
not pin that entry file or its modules: the complete installation remains an
administrator read-only-placement responsibility.

The approved Strata run JSON accepts only `exe`, `args`, `cwd`, `tokenizer`,
`model_name`, `arch`, `backend`. It must contain exactly one separate
`--model <exact approved GGUF file>` pair, a pinned native executable, and the
expected original model_name. No projector, component-directory models, tools,
hooks, profile overlays, split/replica serving or hidden draft/MTP model is
supported by this first adapter. Never use an upstream remote URL model reference.
The derived local run config sets offline, one serving request, no idle unload,
no automatic fit and the exact logical ModelDock alias. Local administrator args
are trusted; remote callers cannot edit the config or supply raw args.

Register the inventoried artifact **after** configuring its pin so the original
configuration snapshot already contains the approved mapping. A changed mapping
(including a newly attached/changed pin) deliberately invalidates old restore
snapshots; do not bypass that guard. Existing mapped logical models can also
have an administrator-configured `strata` mapping within `control.models`.

## Lifecycle and identity

Use `POST /api/v1/instances/{name}/operations` with current boot, revision,
idempotency key, action `apply`, logical `model`, optional `engine` (`llama_cpp`
or `strata`) and typed `patch`. The same controller closes old admission, stops
its owned process tree, persists the new configuration, starts, loads and probes.
Query the accepted operation ID after disconnect; do not blindly replay intent.

Strata protocol: process startup `/health`; protected `/v1/load`;
`/v1/status` must report service `strata`, exact model, `loaded=true`, the pinned
native version, serving concurrency 1, and positive actual context matching an
explicit requested context. Lazy/unloaded status may omit the native version,
but never loaded readiness. Wrong service/model/version/context fails closed.
Inference requires the current ready token and exact model; chat JSON and SSE
responses are identity-checked. Wrong data is not forwarded. A late SSE identity
failure terminates an already-started stream and is not a successful completion.

The fixed Strata identity identifies this adapter/source contract. The native
version is a separately pinned reported identity, not a cryptographic runtime
attestation. Likewise native llama.cpp compatibility labels do not independently
attest an administrator's installed binary. `engine_identity_source` explicitly
labels that field `adaptation-baseline`; `observed_engine` is a separate cached
configured-executable report from an explicit administrator probe. Normal control
GET does not execute anything. It starts unknown, preserves the last observation
timestamp and invalidates the report on instance configuration change; replaced
binary/library bytes require a fresh probe and separate local verification.
Unrecognized or failed output stays unknown. Reported abbreviated commits remain
abbreviated, not fabricated full source SHAs. This display does not rename or
re-key recipes, inherit evaluations across engine builds, establish compatibility,
or relax existing recipe provenance, publication or unknown lifecycle-state guards.
An unknown executable version is not an unknown lifecycle state: version alone
never requires recovery/extra confirmation. When recording measurements, preserve
the actual reported identity or unknown plus local executable/runtime evidence;
never use this recommended baseline as the measured engine identity. N1's explicit
administrator-configured evidence identity is separate from this display; it must
describe the actual measured setup, not inherit a recommendation automatically.

Raw lifecycle/config/MCP/tool proxy routes remain denied. Strata permits only
query-free GET health/models/status and POST chat-completions through the existing
protected proxy. Stop/unload closes admission and **stops the foreground owned
tree**, with bounded graceful then forced owned-tree cleanup. No foreign process
is adopted/killed; inability to prove tree/port release remains unknown.

The shared admission domain excludes a second instance/scratch owner within the
same manager. It is not a cross-manager/machine lock. Do not launch two managers
against the same resources/state. Owner pause has priority; resume only reopens
admission and never auto-starts a model.

## Actual Strata rule reuse vs external Agent decisions

`tools/evaluator/strata_rules` contains the two pure MIT upstream modules
`tune_knobs.py` and `user_args.py`; only one import became package-relative.
`strata_adapter.py` calls the actual upstream `Context`/`plan_arms(mode='quick')`,
filters to exact-answer/no-environment typed arms, and projects at most 8 candidate
patches. No native `WorkerSession`, upstream tune CLI owner or auto-save is run.
This is bounded **native deterministic rule search**, not AI search.

First-adapter typed controls: context, pool_workers, kv_resident (32768/49152/65536),
prefill (auto/auto:16384/auto:32768), kv_grow. Unsupported/placement/quality-changing
arms retain skip reasons. Declared facts are explicitly not measured. This first
projection requires positive gpu_count/vram even for a CPU backend label; it does
not yet provide a CPU-only/zero-GPU tuning plan or adaptive log-based replanning.

Use the existing [external tuner](../tools/evaluator/README.md) with spec
`engine: strata` and `strata_context` keys backend, family, gpu_count, vram_mib,
ram_gib, logical_threads, workers, hybrid_experts. Families currently qwen36 or
flash-next. Baseline is actually measured first (no native official-fit claim).
The external Agent receives sanitized returned evidence and can choose one exact
projected candidate or stop. All load/request measurements, budgets, mutex,
owner permission, cancellation, receipts/findings, recommendation comparisons,
DRAFT persistence/exact readback and original config-only restore remain N1.
No independent upstream tuning process may start an engine.

Every evaluation has a **mandatory server-owned observation/availability floor**:
at least 1 MiB of fresh available RAM, plus 1 MiB of fresh free GPU memory on every
conservatively identified target GPU for GPU execution. The server checks each
candidate at acceptance, before applying it, and immediately before engine spawn;
the native automatic-fit subprocess is checked at acceptance and before spawn too.
Missing, unavailable, stale (older than 15 seconds), future-dated, non-finite or
insufficient readings reject. CPU-only execution requires RAM but not a GPU.

Target inference uses the approved execution configuration, not the tuner's
machine facts: native `gpu_layers: 0` is CPU-only unless a CUDA tensor override or
projector also needs an accelerator; omitted/null layers mean automatic placement,
not CPU. Strata requires an explicit approved `backend: cpu` or `backend: cuda`;
CPU configs with GPU placement flags are ambiguous. GPU execution (and native
fit, which probes automatic GPU placement even for a zero-layer candidate)
requires an explicit effective child environment `CUDA_DEVICE_ORDER: PCI_BUS_ID`
and a bounded, comma-separated numeric `CUDA_VISIBLE_DEVICES` mapping (indices
0–15). Every visible GPU is required conservatively, including for tensor splits
and peer tiers; no unrelated free GPU can satisfy the floor. Unknown mappings,
UUID/MIG selectors and unsupported accelerator backends fail closed with
`capacity_target_unknown`, rather than guessing CPU. Administrators must match
these approved fields to the installed engine/build and keep that placement
read-only. This does not add a general accelerator-discovery platform.

`required_capacity` optionally **tightens** that baseline using per-resource maxima
and additional device requirements. Omission, null, `{}`, zero RAM or an empty GPU
map cannot remove it. The Strata tuner's rule-estimated extra RAM and declared
CUDA/VRAM totals are not observed free capacity. Fit suggestions are bounded
estimates, never observation proof; measuring a suggestion passes the same gate.
This small availability floor is **not a whole-model fit certificate or an OOM
prevention guarantee**; it does not estimate model peaks or reserve memory against
other processes. Resource loss before spawn fails/releases the evaluation; the
existing explicit configuration-only restore remains usable with unknown resources
and never starts a process. Stop/cancel/recovery and ordinary owner-controlled
operations are not expanded by this evaluation-only gate. Context-search margin
unknown cannot become success. Measured synthetic quality cannot establish
authentic business quality or losslessness.

## Multiple named use-case configurations for one model

Use the inherited recipe API, not a second model registration per use case.
Recipes independently store `description` (the human-readable use-case name),
`task_tags`, the same `artifact_id`/`artifact_manifest_digest`, an explicit
`engine_identity`, typed `deployment`, and the `request` contract. For example,
classification and subtitles can share one verified artifact while having
separate context sizes, generation parameters and template versions. The stable
configuration identity is `recipe_id` plus immutable `version`; descriptions
are not unique keys and renaming does not change the underlying model identity.

With the existing authenticated recipe-write capability, POST each complete
recipe document separately to `/api/v1/instances/{name}/recipes`. Omit `recipe_id`
and `expected_version` to create an independent version-1 DRAFT. To revise an
existing recipe, provide its ID and current `expected_version`; this appends an
immutable version rather than editing the previous one. List by use case with
`GET .../recipes?task=classification` and read the exact saved configuration with
`GET .../recipes/{recipe_id}/versions/{version}`. The ModelDock recipe table shows
the description, engine, publication state, quality conclusion and exact record.
The external tuner saves through these same routes; see
[the recipe contract](control-api.zh-CN.md#有界执行与输出交付).

Saving or naming a DRAFT does not prove compatibility or quality and never loads
it. Publication requires the existing exact immutable measurement/findings
reference for that artifact, engine and parameter digest. User-confirmed
published-recipe apply uses `POST .../service-uses` with recipe ID/version and the
current boot/revision/idempotency envelope. It fully replaces the saved typed
parameters rather than inheriting overrides from the previous use case. No new
publication or apply bypass is introduced for named configurations.

## llmfit: finite recommendation-only consumer

GET `/api/v1/instances/{name}/llmfit` checks the local pin without running anything.
Missing/changed executable is explicitly unavailable. POST accepts only the
existing boot/revision/idempotency envelope, requires evaluate authority and a
stopped controlled instance, and invokes exactly:

```
--version
recommend --json --limit 5 --runtime llamacpp --min-fit marginal
```

Exact version `llmfit 1.1.20` is required. Total 15-second timeout, bounded
64-KiB stdout/stderr, existing owned scratch process/tree, no shell, raw argv,
hardware overrides, PATH discovery, download, pull, run, start or apply authority.
Only <=5 projected model estimates are persisted/returned; host/system identifiers
and generated commands are dropped. Null is UNKNOWN, not zero. This is a native
llama.cpp estimate, not Strata runtime compatibility or measured performance.
Disconnect cancels owned work; query durable run identity/outcome after reconnect.

## Web UI

The ordinary Instances route includes owner pause/resume/release and the ModelDock
panel: engine/status/identity/capabilities, confirmed typed configuration load,
stop/recovery, evaluation cancellation, saved evidence, original config restore,
exact recipe records, confirmed publication/apply and llmfit estimates. Sticky
headers and scrollable tables keep bounded controls usable. External tuning runs
on the Agent host rather than embedding an agent platform in this server.
