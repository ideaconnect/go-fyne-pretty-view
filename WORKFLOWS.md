# Development workflows

How to build, run, test, benchmark, and extend `go-fyne-pretty-view`. Everything
routes through the [Makefile](Makefile); run `make help` for the full list.

## Prerequisites

- Go 1.26+
- A C toolchain and the Fyne GUI build dependencies (CGO). On Debian/Ubuntu:
  `sudo apt install gcc pkg-config libgl1-mesa-dev xorg-dev libwayland-dev libxkbcommon-dev`
  (the Wayland/xkbcommon headers became mandatory for an untagged Linux build in Fyne 2.8;
  `-tags x11` builds without them)
- A display for `make run` (X11 or Wayland). Tests and screenshots need **no**
  display — Fyne's software renderer is used.

## Everyday loop

```sh
make build                 # compile the library + both demo binaries into ./bin
make run-viewer            # read-only viewer demo on testdata/openapi.json
make run-viewer FILE=path  # viewer on any file  (make run is an alias of run-viewer)
make run-editor            # editable-input demo (type/paste -> live format)
make run-editor EDITOR_FILE=path  # editor seeded from a file
make test                  # full suite
make test RUN=TestSearch   # filter by test-name regex
make bench                 # all benchmarks
make bench BENCH=BenchmarkParse
make check                 # CI gate: gofmt check + vet + -race
```

`make cover` writes `coverage.out` and prints total coverage. `make clean`
removes `./bin` and coverage artifacts.

```sh
make mutation              # mutation-test the pure logic packages (gremlins); efficacy gate
make mutation MUT_PKGS=internal/geometry MUT_EFFICACY=100
```

`make mutation` runs [gremlins](https://github.com/go-gremlins/gremlins) over
`internal/{geometry,model,parse}` (installing it on first use), mutating the source and
re-running each package's tests — a **surviving** mutant is covered-but-not-actually-tested
code. It gates on test efficacy — *killed ÷ covered* mutants (`MUT_EFFICACY`, default 95 %;
the pure packages are at 100 %). Efficacy **excludes** gremlins' "Not covered" bucket, so a
function reached only by the root rendering tests (which a per-package mutation run never
executes) is invisible to the gate — keep pure-package logic directly unit-tested *in its own
package* so it enters the denominator (the culling/Y math is pinned by
`TestVisibleColumnCulling`/`TestRowAndTriangleMetrics`, #111). It's a manual/periodic check,
not part of `make check` (it runs the suite once per
mutant — minutes, not seconds). The widget (root) package needs a Fyne app per run, so
mutation testing is scoped to the headless logic packages. Many byte-scanner mutations
(`i++`→`i--`) cause infinite loops that gremlins records as "timed out" = killed; that's
expected, not a failure.

## Verifying visually without a display

The widget renders through Fyne's software painter in tests, so you can produce
real PNGs headlessly:

```sh
make shots          # renders the README screenshot set to docs/ (copies under /tmp/pv_*.png)
```

`screenshot_test.go` (gated by `PV_SHOTS=1`) drives JSON/XML/HTML fixtures,
applies a selection and a search, and captures the canvas. Use this to eyeball
layout, colors, and highlight z-order after a rendering change.

## The invariant tests are the safety net

Two test groups guard the project's whole reason for existing — keep them green:

- `renderer_test.go` — live `rowWidget` count stays ~viewport-sized while
  scrolling the 7.5 MB fixture.
- `memory_test.go` — model size ≈ 5× source; loading and scrolling the whole file
  adds at most 128 MB of live heap, measured from a baseline taken right before
  the load; a single 2 MB line emits no over-wide texture; select-all produces
  ≤ viewport-many rectangles.

If a change makes these regress, the change is wrong, not the test. See the
invariants in [AGENTS.md](AGENTS.md).

## Extending the widget

The code is three packages (`internal/model` ← `internal/parse` ← root
`prettyview`); see [STRUCTURE.md](STRUCTURE.md).

### Add or change a format parser
1. In `internal/parse/`, implement the `Parser` interface (`Format`, `Detect`,
   `Parse`) in a new `parse_<fmt>.go` — drive `model.Builder`
   (`Open`/`Leaf`/`Close`/`AppendComma`), keeping data tokens as zero-copy
   `model.SrcSeg` ranges where source offsets exist.
2. Register it in `parsers()` and `parserFor()` in `internal/parse/parse.go`.
3. Give `Detect` a confidence score that doesn't collide with siblings (see how
   XML vs HTML and JSON vs JSONC are disambiguated).
4. Add a fixture under `testdata/` and a dump/assert test in
   `internal/parse/parse_test.go` (fixtures load via `../../testdata/`).

### Add a syntax color role
1. Add the `ColorRole` constant in `internal/model/model.go` (before
   `NumColorRoles`).
2. Map it in the `palette()` method (root `theme.go`) for dark and light, and in
   `SyntaxColors` if it should be user-overridable.
3. Emit it from the relevant parser via `model.LitSeg`/`model.SrcSeg`.

### Touch the rendering / hit-testing math
All pixel↔model mapping lives in `internal/geometry` and obeys **one** coordinate
convention (documented at the top of that file). If you change it, run the
golden round-trip test (`TestHitTestGoldenRoundTrip`) — it catches origin and
offset mistakes that otherwise show up as off-by-one selection drift.

## Milestone discipline

The project was built in testable milestones (M0–M11; see the build plan in
[docs/DESIGN.md](docs/DESIGN.md)). Keep that style: each change should leave
`make check` green and, where it affects behavior, ship a test in the same
commit.

## Releasing

This is a library; consumers pin a tag. A release is cut by pushing a version tag, and
the tag must have a matching section in [CHANGELOG.md](CHANGELOG.md):

```sh
# 1. Move the [Unreleased] entries under a "## [vX.Y.Z] - YYYY-MM-DD - title" heading
#    and add the compare link at the bottom of CHANGELOG.md.
# 2. make check must be green; push and wait for CI on the commit you will tag.
git tag vX.Y.Z && git push origin vX.Y.Z
```

Pushing the tag triggers the **release** workflow
([.github/workflows/release.yml](.github/workflows/release.yml)):

1. **Release notes.** `.github/scripts/release-notes.sh` extracts the tag's CHANGELOG
   section; the job fails before anything is built if the section is missing or empty.
   The section becomes the release body and the heading's title (the text after the
   date) becomes the release name, so the release page says what the version contains.
   GitHub's generated "Full Changelog" link is appended below.
2. **Gate.** gofmt, vet, the `-race` suite with the cross-package coverage threshold,
   the benchmark smoke run and `govulncheck`, all on the exact tagged SHA.
3. **Build.** The demo for Linux, Windows and macOS, each zipped with the `testdata/`
   fixtures, README, LICENSE and the third-party license texts. Zip names embed the tag
   (`prettyview-demo-linux-amd64-v2.7.0.zip`) so v1 and v2 assets never collide.
4. **Publish.** The zips and a `SHA256SUMS` manifest are attached to the GitHub Release.
   A tag with a pre-release suffix (`v2.8.0-rc1`) is marked as a pre-release.

The workflow can also be re-run from the Actions tab (workflow_dispatch) against an
existing tag, for example after fixing a runner-side failure.

### Release checklist

Every release, patch or minor, must satisfy all of these on the commit being tagged:

- [ ] **Green CI on all three OSes** (Linux test + Windows/macOS build and test).
- [ ] **`govulncheck` clean** (the CI gate passes; no unaddressed advisories).
- [ ] **Surface golden committed**: `TestExportedSurfaceGolden` passes and any change to
      `testdata/api_surface.txt` is additive and called out in the CHANGELOG (a removal
      or signature change means a new major, not a release on this line).
- [ ] **`make check` green** and **cross-package coverage > 95 %** (the CI gate).
- [ ] **`make mutation` at or above the efficacy gate** on the pure logic packages when a
      change touched them (the nightly workflow also runs it).
- [ ] **CHANGELOG cut**: the `[Unreleased]` section is moved under the new version
      heading with the date, and the compare link is added at the bottom.
- [ ] **Version choice per semver**: a patch for fixes only, a minor for any addition to
      the exported surface or a platform/support change, a new major module path for a
      breaking change.

Releases up to v2.6.0-alpha carried an `-alpha` suffix that marked pre-production
maturity rather than API churn; the exported surface had been frozen since v2.0.0. The
suffix was dropped at v2.7.0 once the checklist above (then including a maturity soak
decision, issue #67) was met.

### v1 / v2 branch & tag policy

The module is on the **`/v2` major** (`module …/go-fyne-pretty-view/v2`). Features land
on the v2 line (`main`, via the `feature-v2.0.0` branch pre-merge) and tag `v2.x.y`. v1
is frozen: critical/security fixes land on the **`v1-maintenance`** branch and tag
`v1.x.y`. Both branches run the **same CI** (gofmt + vet + `-race` + cross-package
coverage + govulncheck) — they are in `ci.yml`'s `branches:` list, and PRs from any
branch are covered by the `pull_request` trigger. `TestModulePathIsV2` guards the `/v2`
path in CI.

Follow semver; the public API is everything exported from package `prettyview`
(see [README.md](README.md) for the surface), frozen as the `/v2` surface by
`TestExportedSurfaceGolden`.

### Dropping -alpha

Every release so far is tagged `vX.Y.Z-alpha`. The suffix signals **pre-production
maturity**, not API churn — the `/v2` surface is already frozen. The API being frozen and
the release being `-alpha` are independent: the suffix is dropped only when the project is
ready to make a production-readiness promise, gated by this checklist. Until then, docs must
not claim a non-alpha / "1.0" status (issue #67 fixed the contradictory copy).

To cut the first non-alpha release (`v2.Y.0`, no suffix), all of the following must hold and
be verifiable:

- [ ] **Green CI on all three OSes** (Linux test + Windows/macOS build & test — the matrix
      added in #69) on the exact commit being tagged.
- [ ] **`govulncheck` clean** (the CI gate passes; no unaddressed advisories).
- [ ] **Surface golden unchanged** — `TestExportedSurfaceGolden` passes and
      `testdata/api_surface.txt` has no pending diff (the frozen `/v2` contract held).
- [ ] **`make check` green** and **cross-package coverage > 95 %** (the CI gate).
- [ ] **`make mutation` ≥ the efficacy gate** on the pure logic packages (no new surviving
      mutants since the last run).
- [ ] **CHANGELOG cut** — the `[Unreleased]` section is moved under the new version heading,
      dated, with no stale "pre-1.0 / v0.x / v1.0.0-frozen" copy anywhere
      (`grep -rn "pre-1.0\|v0\.x" *.md *.go` returns only intentional history).
- [ ] **This milestone's P0/P1 issues closed** (the "production hardening" gaps resolved).
- [ ] **Maturity soak** — a deliberate decision that the editor + viewer have enough
      real-world mileage to back a stability promise (this is the judgment call the suffix
      exists to defer; it is not something CI can assert).

When dropping the suffix, bump the **minor** (e.g. `v2.2.0`) to mark the production line,
reconcile README / SECURITY.md / package docs / CHANGELOG to the non-alpha story in the same
commit, and tag without `-alpha`.
