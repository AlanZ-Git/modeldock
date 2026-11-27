# ModelDock portable package builds · r4-portable2

This revision rebuilds the manager from the public source baseline. The selected extraction root is
the formal runtime root, with config/modeldock.yaml and default state/logs inside.
Package users start at LOCAL-AGENT.zh-CN.md; no second app/version/verify root.

## Current r4 candidate

r4 rebuilds the manager and embedded UI, adding named file-authoritative LOAD profiles, one-request PIN deletion, fixed Windows foreground launcher/config, software GPU UUID selection and short-run sampling completeness. See [Chinese r4 operations](../../docs/load-profiles-r4.zh-CN.md). The safe CLI, dual-engine typed validation, recipe/evaluation history and ownership guards are retained. No engine is bundled; source build/test tools are not normal runtime prerequisites.

Uncommitted builds are intermediate only. Review and commit the public tree before
final builds. Cross-compilation and offline checks do not establish Windows/GPU
runtime acceptance. Consult release notes for the exact validation boundary.

## Source rebuild

These sources produce a new ModelDock manager with rebuilt embedded Web UI and
CGO SQLite. They do **not** reuse an old manager binary, bundle llama.cpp/Strata,
include CUDA/VC runtimes/models, install anything or claim Windows/GPU runtime
acceptance. The inherited `cmd/portable` helper remains source for compatibility;
it is not the launcher or prerequisite contract for this engine-free candidate.

From the source repository:

```sh
tools/build-candidates.sh NEW_OUTPUT_DIRECTORY
# Preferred r4 delivery: Windows only, using an existing trusted MinGW compiler:
MODELDOCK_VERSION=0.1.0-integration-r4-portable2 \
WINDOWS_CC=/absolute/toolchain/bin/x86_64-w64-mingw32-gcc-posix \
  tools/build-candidates.sh ANOTHER_NEW_OUTPUT_DIRECTORY --platform windows-amd64
```

A relocated compiler may require its own `GCC_EXEC_PREFIX` and a wrapper adding
`--sysroot`/`-B` for its target include/library/bin directories. Configure those
only in the local build command/environment. Do not install a system toolchain,
change a profile, or embed personal toolchain paths in public source. Prefer a
local CC wrapper over CGO_CFLAGS containing personal paths because Go build info
can retain those flags. `go version -m` / target `objdump -p` can inspect builds;
neither substitutes for target Windows runtime tests.

`--platform windows-amd64` requires `WINDOWS_CC` and produces no Linux binary.
`--platform linux-amd64` is available for local development. Omission (or `all`)
preserves the original Linux plus optional Windows behavior; r4 delivery selects
Windows only. `MODELDOCK_VERSION` defaults to `0.1.0-integration-r4-portable2`. `BUILD_TIME` can be supplied
for a repeatable timestamp; otherwise it uses actual UTC build time. The commit
linker field uses actual Git HEAD or `unknown` if no commit exists, never a fake
commit. Release candidates use `-trimpath -s -w` to omit build-machine debug
paths; keep any debugging builds private and scan binaries before distribution.
The inherited Go module and configuration environment names stay intact.

Assemble either prebuilt candidate into an explicit **new** output directory:

```sh
python3 packaging/windows/build_release.py --platform windows-amd64 \
  --manager NEW_OUTPUT_DIRECTORY/modeldock-windows-amd64.exe \
  --output NEW_PACKAGE_DIRECTORY --manager-source-commit EXACT_40_HEX_SOURCE_COMMIT
```

Use platform `linux-amd64` for the Linux executable. Assembly is offline, uses an
explicit source/doc allowlist, rejects runtime/model/engine directories, includes
MIT notices and a per-file SHA256 manifest, and verifies ZIP contents. Checksums
are integrity evidence, not signatures. No remote publication happens.

Both normal entry points run the lightweight public-content guard before building
or assembling, and scan final binaries/ZIP members including embedded content.
Keep personal deployment/field notes and literal exclusion terms in root `private/`
(Git-ignored); a local index may reference existing private operational records.
No secrets belong in these notes. The default local term file is
`private/public-exclusions.txt` when present; `MODELDOCK_PRIVATE_TERMS` overrides it.
Git ignore alone does not exclude compiler inputs or package members. Public
source paths and package members are explicitly constrained; the heuristic guard
is not an exhaustive privacy proof. Do not publish local test outputs or records.

Normal manager/UI/Windows Agent operation requires no Go, Node, C compiler,
CUDA Toolkit or Python. Those toolchains are source-build/test prerequisites;
Python additionally supports the optional external tuning client. Preferred
Windows b12359/CUDA13.5 exact asset URLs/digests, separate engine/DLL directory,
quoted absolute command, version/observation boundaries and safe first recovery
are in the [package quickstart / source entry](../../README.md) and
[engine guide](../../docs/modeldock-engines.md). No CLAUDE.md is generated or modified.

For a documentation/template-only revision of an unchanged executable, append
`--reuse-package VERIFIED_PRIOR_ZIP --base-sha256 INDEPENDENT_PRIOR_ZIP_SHA256`.
The assembler verifies every prior member and manifest hash, platform and identical
manager bytes before reusing dependency notices only. It reads current allowlisted
docs/templates from clean committed source and records separate package/manager
source commits and the base archive digest. It does not rebuild or relabel the
executable as being compiled from the package revision.

Daily use: independently provision approved local executables, correct matching
runtime libraries/drivers where needed, private configuration/authentication and
model files. Windows uses Start-ModelDock.cmd/.ps1, the selected root's fixed
config/modeldock.yaml and default state/. It does not depend
on Linux. It may require the applicable Windows system/engine runtimes; no claim
of a zero-dependency or universal GPU-compatible package is made.

Never extract over an existing installation, copy candidate state onto daily
SQLite, modify a system service/startup/firewall/driver, or kill by process name.
Existing installations require separate authorized backup/migration/rollback
validation. Read the root README and `docs/modeldock-engines.md`. Real Strata,
GPU/performance/business quality and Windows nested Job acceptance remain separate
from a successful cross-build or synthetic test.
