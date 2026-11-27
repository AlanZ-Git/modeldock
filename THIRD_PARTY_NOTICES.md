# Source reuse and third-party notices

## llamactl foundation — MIT

ModelDock selectively inherits llamactl source and product interfaces, retaining
its Go module/import names and compatibility environment/session names. The
original MIT copyright and permission notice is preserved verbatim in LICENSE:
Copyright (c) 2025 Matúš Námešný. This is a new selectively derived product, not a
claim that upstream authored or verified the ModelDock integrations.

## Strata — MIT

Upstream: https://github.com/Niko1221/Strata

Pinned v0.2.16 commit: `64524fb9fc82222ddce554c0643b64f056ec8366`.

Reused source: upstream `terminal/strata_control/tune_knobs.py` and
`terminal/strata_control/user_args.py`, under `tools/evaluator/strata_rules/`.
Only the `user_args` import in tune_knobs.py is made package-relative. The exact
upstream MIT notice is in that directory's LICENSE. ModelDock calls bounded pure
candidate planning; it does not invoke the upstream native tune CLI/WorkerSession
or give it process ownership/auto-save authority. The runtime HTTP adapter follows
the pinned upstream serving protocol. Strata executable/native engines, models,
third-party runtime dependencies and web assets are not bundled.

## llmfit — MIT

Upstream: https://github.com/AlexsJones/llmfit

Pinned commit: `26450cccaf3a3f14b1822875f2473847a744a718`, workspace 1.1.20.

Integration follows the structured CLI contract through a locally approved
administrator-pinned executable. No llmfit source, binary, model database or
runtime is vendored. Estimates are recommendation-only, not measured evidence.
An executable SHA256 must be independently approved locally; the source commit
or `--version` string is not a binary-distribution attestation.

## Other dependencies

Go dependencies and exact module checksums are recorded in go.mod/go.sum. Web
build/runtime dependencies and integrity hashes are recorded in
webui/package.json/package-lock.json. Their upstream licenses continue to apply;
this project's MIT license does not relicense those dependencies. No CUDA/VC
runtime redistribution rights or model licenses are asserted by this repository.

The offline candidate assembler copies available local notices for the Go modules
actually linked into the manager and production npm lock entries, plus Go's
license. `licenses/dependencies.json` in the assembled package records exact
names, versions and notice paths; build-only tooling is not a bundled runtime.
This collection is not an independent legal audit of every development package.

Supplemental upstream notices and remaining metadata-only tooling:

- `react-remove-scroll-bar` **2.3.8**, runtime UI dependency, declares MIT in its
  published `package.json` but includes no standalone LICENSE. The package keeps
  its original metadata and README. Exact published source:
  <https://registry.npmjs.org/react-remove-scroll-bar/-/react-remove-scroll-bar-2.3.8.tgz>;
  upstream <https://github.com/theKashey/react-remove-scroll-bar>. The upstream
  author's complete MIT copyright/permission notice is retained in
  `licenses/react-remove-scroll-bar-MIT.txt` and bundled in the release. It was
  recovered verbatim from upstream commit
  `8ca9ba5ea52de03308fe8ced94f7b159a44d28ff`, file `LICENSE` (Git blob
  `7c08c3990396ecefd90f99ff5d9a34f26f5b5616`). npm metadata identifies the same
  author and MIT license. The npm gitHead is unavailable from the upstream API;
  this supplemental notice is not a claim of exact tagged-source equivalence.
- `@rolldown/binding-linux-x64-gnu` **1.2.19** similarly publishes MIT metadata
  without a separate notice. Its metadata is retained if present in the local
  production lock selection, but the native build-tool binding itself is not
  redistributed. Exact published source:
  <https://registry.npmjs.org/@rolldown/binding-linux-x64-gnu/-/binding-linux-x64-gnu-1.2.19.tgz>;
  upstream <https://github.com/rolldown/rolldown>.
