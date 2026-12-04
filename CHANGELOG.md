# Changelog

All notable changes to this project are documented here. The format is based on
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project follows
[Semantic Versioning](https://semver.org/spec/v2.0.0.html). The module is on the **`/v2`**
major; the exported surface of `prettyview`/`fonttheme` is **frozen** (pinned by
`TestExportedSurfaceGolden`): additions ship as a minor, and any breaking change ships only
under a new major module path (`.../v3`), called out under **Changed**/**Removed**. Releases
before v2.7.0 carried a `-alpha` suffix that marked pre-production maturity, not API churn
(see [SECURITY.md](SECURITY.md) for the support model and [WORKFLOWS.md](WORKFLOWS.md) for
the release checklist). Each release's section here is also its GitHub release body.

## [Unreleased]

### Added
- **Localization seam: `Strings`, `DefaultStrings()`, `WithLocalizer`, `SetLocalizer`.**
  `Strings` is a struct with one field per key of `docs/I18N.md`'s chrome and summary
  tables (20 keys): 15 text fields for the tooltips, placeholder, context menu and the
  bad-regex counter, and func fields for the keys that take numbers (`FileTooLarge`,
  `FileTooLargeDefault`, `MatchCount`, `ItemsSummary`, `ChildrenSummary`), so a host applies
  its own plural rules. `DefaultStrings()` returns the current English texts. A zero field
  falls back to English, and `WithLocalizer`/`SetLocalizer` replace the active set rather
  than merging with the previous one, so `SetLocalizer(Strings{})` returns to English. The
  host owns the language this way: Fyne's `lang` package keeps its bundle and localizer in
  package globals, so translations a library added there would change the host's catalog.
  The bundled controls do not read the seam yet.
- **Localized fold summaries.** The collapsed-fold summaries (`{ 2 items }`,
  `<a> 1 child </a>`) now come from the active `Strings` set: `ItemsSummary` for JSON/JSONC
  objects and arrays, `ChildrenSummary` for XML/HTML elements, so the plural rule is the
  host's. `New(WithLocalizer(s))` followed by `SetData` builds them with `s`; `SetLocalizer`
  on a viewer whose document has folds builds the document again from its source (one parse
  per call, the cost of a `SetData`) and keeps every fold's state, the selection, the search
  and the line at the top of the view; it does not fire `SetOnDataChanged`. On an editable
  widget, raw text or a document without folds it rebuilds nothing. Without a localizer the
  built document is byte-identical to before. The summary funcs run during the build and
  must not panic: `SetData` would show the source as raw text, and `SetLocalizer` leaves
  the document as it was, with the previous summaries.
- **Translatable-string inventory** (`docs/I18N.md`): every user-facing string the
  widget renders, with a stable message key and a class (chrome, pluralized summary,
  keep-literal, or explicitly not ours), plus the decisions that keep i18n out of the
  content. `i18n_inventory_test.go` fails if a UI string literal is added to
  `controls.go`, `widget_input.go`, `row.go`, `localizer.go` or
  `internal/model/summary.go` without a matching row, or if a row stops matching a literal
  in the file it names. No behavior change; this is docs and a guard test only.
- **`SetEditable(bool)` and `SetOnEditModeChanged(func(editable bool))`: a host-only runtime
  switch between viewer and editor** (#54). A host can now turn one widget into an editor and
  back from its own UI (an "Edit" button or menu item it owns) instead of building a second
  widget and moving the content, scroll position and format across. The widget itself still
  renders no toggle: no control, menu item, key or shortcut of the widget changes the mode.
  A switch reloads the current bytes under the current format through the `SetData` path:
  entering copies them into a fresh edit buffer (never an alias of the viewer's bytes), and
  leaving keeps the edits, so `Source()` returns what the user typed (call `SetData` with
  your own copy to discard them). `WithMaxInputBytes` does not truncate that reload. Leaving
  cancels a debounced settle that is still pending, so `SetOnChanged` does not fire for it;
  read the final text with `Source()`. Every switch clears the undo history, the selection,
  the search and the fold state, and puts the caret at the start; the format and the scroll
  offset stay. `SetOnDataChanged` fires, then `SetOnEditModeChanged` with the new mode.
  Setting the current mode is a no-op. DECISION V2-3 in `docs/DESIGN.md` §12.3 now reads
  "construction-time by default, host-only runtime flip", and ADR-0001 point 3 is marked
  superseded in part. `Editable()` reports the current mode. Without a `SetEditable` call
  the widget behaves exactly as before.

### Fixed
- **`Reparse` cut an editor's buffer at `WithMaxInputBytes`.** It reloaded the current source
  through `SetData`, which applies the input cap, so an editor whose buffer had grown past
  the cap lost the bytes beyond it when the host called `Reparse` or the user picked a
  format in the bundled `NewFormatSelect`: with `WithMaxInputBytes(8)`, `{"a":1}` loaded and
  `abcdef` typed, `Reparse(FormatRaw)` left `abcdef{"`. `Reparse` now reloads `Source()`
  without the cap, as `SetEditable` does. The cap bounds loaded input, not the user's edits;
  a viewer's `Source()` was already capped when it was loaded, so a viewer is unchanged.

## [v2.8.0] - 2026-12-02 - host colorizers for raw text, editor indent guides, word-wise caret moves

### Added
- **Indent guides in the editor.** An editable widget (`WithEditable()`) now draws the same
  subtle vertical indent guides the read-only viewer does, one per indent level. The editor
  keeps indentation as literal whitespace (display runes map 1:1 to buffer runes), so the
  guides come from each line's leading whitespace and sit on the indentation columns, under
  the first character of the enclosing line, instead of shifting any text. The indent unit
  (columns per level) is detected from the buffer on every reproject: the most frequent
  1-8 column step between consecutive non-blank lines, so two-space, four-space and
  tab-indented buffers all get one guide per level. Blank lines continue the guides of the
  block they sit in. Capped at 32 guides per row like the viewer; a soft-wrapped line's
  continuation rows show none. No API change; folding in the editor is not part of this.
- **`WithColorizer`: color your own line-oriented formats.** A host passes a `Colorizer`,
  `func(dst []ColorSpan, src []byte) []ColorSpan`, that appends byte-range
  `ColorSpan{Start, End, Role}`s for the text. The widget uses it whenever the effective
  format is `FormatRaw`, in the read-only viewer (tabs still expand to `WithTabWidth`) and in
  the editor's live projection (on every keystroke, display runes still 1:1 with buffer runes,
  within the existing 2 MiB live-color budget and 16 KiB per-line limit). JSON, XML and HTML
  keep their built-in parsers, and a structured document that fails to parse still falls back
  to plain raw. Spans are sanitized: sorted, de-overlapped first-wins, clamped, unknown roles
  mapped to plain, and color changes only at a rune start. A panicking colorizer leaves the
  text uncolored. The append signature lets the pooled editor reuse the span slice, so the
  keystroke reproject stays allocation-free in steady state (#80). The color slots are now
  public as `ColorRole` with `RolePlain`, `RoleKey`, `RoleString`, `RoleNumber`, `RoleBool`,
  `RoleNull`, `RolePunct`, `RoleTag`, `RoleAttr`, `RoleComment` and `RoleMuted`, each tied to
  its `Theme` field. Additive: the exported-surface golden gains `WithColorizer`, `Colorizer`,
  `ColorSpan`, `ColorRole` and the role constants. See `ExampleWithColorizer`.

### Fixed
- **`Shift+Left`/`Shift+Right` did not extend the selection, and there was no word-wise
  caret movement** (#129). `Shift+Left/Right` now grow or shrink the selection one rune at a
  time from the caret, in the viewer and the editor alike, crossing a line end into the
  adjacent visible line (past a collapsed node's hidden lines and past every sub-row of a
  soft-wrapped line). `Ctrl+Left/Right` (Linux, Windows) and `Option+Left/Right` (macOS),
  the same mapping `widget.Entry` uses, move the caret to the previous/next word boundary
  with the classes a double-click selects; with `Shift` they extend the selection to it. At
  a line end a word step goes to the next line's start, and back symmetrically. In the
  editor a plain `Left`/`Right` with a selection now collapses it onto its left/right end,
  as `widget.Entry` does, instead of stepping one rune from the focus, and a word step ends
  the current undo typing run like every other caret move. No exported API changed.

### Security
- **Pinned toolchain moves go1.26.8 -> go1.26.11.** govulncheck reported 11 reachable
  standard-library advisories against go1.26.8 (`net/http`, `net/textproto`, `crypto/tls`,
  `crypto/x509`: GO-2026-6603, -6605, -6607, -6608, -6610, -6611, -6612, -6613, -6617,
  -6809, -6859), fixed across go1.26.9 to go1.26.11, so the CI vulncheck gate failed. The
  module's `go 1.26.0` floor is unchanged; this only affects the repo's own CI and release
  builds (consumers build with their own toolchain).

## [v2.7.0] - 2026-09-12 - first release without the alpha suffix: readable toolbar icons, Go 1.26, nightly fuzz fix

This is the first tag on the `/v2` line without an `-alpha` suffix. Nothing about the API
changed to make that happen: the exported surface has been frozen since v2.0.0 and every
gate in the release checklist ([WORKFLOWS.md](WORKFLOWS.md#release-checklist)) is green.
The suffix only ever marked pre-production maturity, and the widget has now had enough
real-world mileage (it is the response viewer in a shipping desktop client) to stand
behind the stability promise. Releases also now take their notes from this file.

### Added
- **`ToolbarConfig.IconColor` and `ToolbarConfig.ActiveIconColor`.** `IconColor` sets the
  glyph color of every icon button `NewToolbar` builds; `ActiveIconColor` sets the wrap
  toggle's glyph while wrapping is on, when it sits on the theme's primary fill. Both are
  nil by default, which means "follow the theme". To style a single control, build a
  toolbar with only that control enabled. Additive: the exported-surface golden gains the two
  fields and nothing else changes.

### Changed
- **README rewritten in plain English** with the sponsorship section moved above the
  table of contents, every exported capability covered (scroll offset, `ResetTheme`,
  `AcceptsTab`, host shortcuts, the new icon colors, the `fonttheme` resource variables)
  and a new screenshot set: `docs/hero.png`, `xml.png`, `html.png`, `light.png`,
  `editor.png` and `editor-live.png`, all rendered at 2x with the bundled JetBrains Mono
  and Inter faces by `make shots`. `docs/sample-two.png`, `fold-search.png` and the stray
  `shot-json.png` are gone.
- **Release workflow takes its notes from this file.** A new `notes` job runs first and
  extracts the tag's `## [vX.Y.Z]` section with `.github/scripts/release-notes.sh`; a tag
  with no section, or an empty one, fails before a build minute is spent. The section is
  the release body and the heading's title is the release name; GitHub's generated
  compare link is appended. The gate, the three-platform build and the `SHA256SUMS`
  manifest are unchanged. `TestReleaseNotesScript` exercises the extractor.
- **Toolbar glyphs are now `theme.ThemedResource`s instead of static SVGs with the theme
  foreground baked in at construction.** Two consequences. They track a runtime light/dark
  switch (the old note about rebuilding the toolbar after a theme change no longer
  applies). And the wrap toggle is readable while it is on: `widget.Button` recolors a
  themed icon to the theme's `foregroundOnPrimary` on a `HighImportance` button, so a host
  theme with a light primary and a light foreground (a bright green with a light-gray
  foreground, say) now gets its own contrast color on the fill instead of light-on-light.
- **Go floor is now 1.26** (`go 1.26.0` in go.mod). The `golang.org/x/net` 0.59.0,
  `x/image` 0.46.0, `x/sys` 0.48.0 and `x/text` 0.42.0 releases all require Go 1.26, and
  Go 1.27 is out, so 1.26 is the older of the two supported releases. The pinned toolchain
  moves to go1.26.8 (bug fixes to cgo, the compiler, the runtime, `debug/elf` and `os`; no
  security content). Fyne, `fyne-tooltip` and `oksvg` are already at their latest releases
  and all six CI action pins already match the current release SHAs, so nothing else moved.
- **govulncheck pin v1.5.0 to v1.8.0** (`GOVULNCHECK_VERSION` in the Makefile). Scan is clean.

### Fixed
- **The search glyph rasterized as a half-filled disc.** Font Awesome's magnifying glass
  draws its inner circle as two exact 180-degree arcs, the ambiguous case for the SVG arc
  command, and Fyne's rasterizer picked the wrong sweep for one of them at every size and
  on every resource path. The vendored `search.svg` now draws that circle with cubic
  curves; the outer shape and the attribution comment are unchanged.
- **Two explicit icon bakes of the same glyph shared one raster.** Fyne caches rasterized
  SVGs by resource name, so a static resource named `fa-wrap-text.svg` drawn once in one
  color kept that raster for every later resource of the same name. This was latent in the
  old bake (a toolbar rebuilt after a theme switch could keep the previous foreground) and
  would have broken the new `ActiveIconColor` swap; explicit bakes now carry their hex in
  the resource name.
- **Nightly fuzz job for `FuzzEditUndoRoundTrip` died every night with exit 143.** Each fuzz
  exec opened its own `test.NewApp()` and window; `test.NewApp` clears Fyne's font cache so
  every exec re-parsed the fonts, and Fyne's global renderer cache kept every closed window's
  renderers (and those fonts) alive for a minute, so four workers ran the runner out of
  memory in under a minute. The target now shares one app and window and resets the widget
  with `SetText("")` per input. Workers stay flat at ~160 MB; throughput went from ~110 to
  ~850 execs/s.

## [v2.6.0-alpha] — 2026-09-01 — Fyne 2.8, dependency and CI-action refresh

No source change and no API change — the exported-surface golden is untouched. This is a
**minor** rather than a patch because Fyne 2.8 narrows the supported-platform window (see
below), not because anything was added to the API. Every bump was validated by applying it
and running the repo's real gate (`make check`, `make vulncheck`, the `-coverpkg` coverage
gate and the `PV_SHOTS=1` screenshot render), not by reading release notes alone.

### Changed
- **`fyne.io/fyne/v2` 2.7.4 → 2.8.1.** Two consequences worth knowing before you take this:
  - **Wayland is now a default backend on Linux.** Fyne 2.8 moves to `go-gl/glfw` v3.4,
    whose `c_glfw_lin_wayland.go` builds under `(linux && !x11 && !wayland)`, so an untagged
    Linux build compiles *both* backends and needs the Wayland headers
    (`libwayland-dev`, `libxkbcommon-dev`) that an X11-only build did not. Without them the
    build fails at `wl_platform.h:27: wayland-client-core.h: No such file or directory`.
    This repo's CI installs them now; downstreams must too, or build with `-tags x11`.
    At runtime the demo binary will pick Wayland where the session offers it, instead of
    going through XWayland.
  - **Fyne 2.8 drops Windows 7/8 and macOS 10.14 and older.**
  Rendering is unaffected: the `-race` suite, the cross-package coverage gate (96.0%, gate
  is >95%) and the committed screenshots all pass, the last regenerating byte-identically.
  Several transitive deps land on pre-release or pseudo-versions as a result
  (`go-gl/glfw/v3.4` `v0.1.0-pre.1…`, `fyne.io/systray`, `fyne-io/gl-js`), and
  `FyshOS/fancyfs`, `anthonynsimon/bild` and `clipperhouse/uax29/v2` join the graph while
  `fredbi/uri` and `rivo/uniseg` leave it.
- **`golang.org/x/net` 0.56.0 → 0.58.0** (the `x/net/html` parser behind the HTML format),
  **`golang.org/x/image` 0.43.0 → 0.45.0** (keeping its deliberate pin ahead of Fyne's
  request for tiff CVE coverage), **`github.com/yuin/goldmark` 1.7.8 → 1.8.5** and
  **`github.com/stretchr/testify` 1.11.1 → 1.12.1** (test-only; it drops `go-spew` and
  `go-difflib` and moves to `go.yaml.in/yaml/v3`, which `go mod tidy` reflects).
  `golang.org/x/sys` and `golang.org/x/text` follow as transitive requirements.
- **CI actions moved to their current majors**, keeping this repo's SHA-pin convention:
  `actions/checkout` → `3d3c42e5` (v7.0.1) and `actions/setup-go` → `b7ad1dad` (v7.0.0),
  both across all six call sites in `ci.yml`/`nightly.yml`/`release.yml`. Both v7 releases
  are ESM-migration only — the `action.yml` input surface of `setup-go` is byte-identical to
  v6.4.0, and `checkout` v7 only adds `allow-unsafe-pr-checkout`, whose companion breaking
  change (blocking fork checkouts) applies to `pull_request_target` / `workflow_run`, which
  no workflow here uses.
- **`softprops/action-gh-release` → `efb35369` (v3.0.3)**, three patches on from the pinned
  v3.0.0: it hardens streamed asset uploads and stops malformed GitHub API errors from
  cascading into a secondary failure — both directly on this repo's release path.

### Fixed
- **The `codecov/codecov-action` pin was mislabelled.** Its SHA `fb8b3582` carries the
  `v7.0.0`, `v7`, `v6.0.2` and `v6` tags simultaneously, so the job has been running v7 code
  under a `# v6` comment. Corrected to `# v7`; zero bytes of behaviour change.

## [v2.5.1-alpha] — 2026-09-01 — bump the pinned Go toolchain to close five stdlib advisories

`v2.5.0-alpha`'s release CI failed `govulncheck` on the pinned `go1.26.5` toolchain: five
standard-library advisories published after the previous release (`GO-2026-6088` and
`GO-2026-5972`, recursion-depth guards in `encoding/xml` and `encoding/asn1`; `GO-2026-5026`,
Punycode label handling reached through `net/http`; plus two more), all fixed in `go1.26.6`.
They are reachable only through the standard library's own paths (`app.New`,
`theme.jsonTheme.Font`, `xml.Decoder`) — nothing this module does differently. As with
`v2.4.0-alpha`, no Go release was published for `v2.5.0-alpha` (CI failed before the publish
step) but its tag is already pushed and resolvable via the module proxy, so it is left in
place and this ships as a patch.

### Fixed
- Bumped `toolchain` in `go.mod` from `go1.26.5` to `go1.26.7` (the newest patch, which
  carries the `go1.26.6` fixes). No source change; `make check` (gofmt + vet + `-race` tests)
  and `govulncheck` are both green on the new toolchain.

## [v2.5.0-alpha] — 2026-09-01 — `SetOnWrapChanged`: hosts can observe and persist the soft-wrap toggle

One additive method — the **/v2** surface stays additively compatible (the exported-surface
golden tracks the addition).

### Added
- **`PrettyView.SetOnWrapChanged(func(WrapMode))`** reports every soft-wrap mode change,
  including the flips made through the bundled `NewWrapToggle` / `ToolbarConfig.ShowWrap`
  control (which route through `SetWrap`). A host could previously *set* the mode
  (`WithWrap`, `SetWrap`) and *read* it (`Wrap()`), but had no way to learn that the user
  had toggled it — so remembering the preference across launches meant polling `Wrap()` at
  shutdown. Pair the hook with `WithWrap` to restore a stored preference at construction.
  The callback never fires for the construction-time `WithWrap` option.

### Changed
- **`SetWrap` now returns early when the requested mode is already current.** It previously
  ran a full `refreshContent()` reflow for a redundant set; that reflow was pure waste (the
  projection is already reconciled) and would have made the new hook fire on non-changes.
  Visible behaviour is otherwise unchanged — `SetWrap` is still the only way to flip the
  mode, and a real flip reflows exactly as before.

## [v2.4.1-alpha] — 2026-07-15 — bump the pinned Go toolchain to close GO-2026-5856

`v2.4.0-alpha`'s release CI failed `govulncheck` on the pinned `go1.26.4` toolchain
(`GO-2026-5856`, an Encrypted Client Hello privacy leak in `crypto/tls`, fixed in
`go1.26.5`) — reachable only through the standard library's own TLS paths (`app.New`,
`theme.jsonTheme.Font`), not through anything this module does. No Go release was ever
published for `v2.4.0-alpha` (CI failed before the publish step), but the tag itself is
already pushed and resolvable via the module proxy, so it is left in place rather than
moved — this ships as a new patch instead.

### Fixed
- Bumped `toolchain` in `go.mod` from `go1.26.4` to `go1.26.5`, closing GO-2026-5856.
  No source change; `make check` (gofmt + vet + `-race` tests) and `govulncheck` both
  green on the new toolchain.

## [v2.4.0-alpha] — 2026-07-15 — `SetHostShortcuts`: host shortcuts keep firing while the viewer has focus

One additive method — the **/v2** surface stays additively compatible (the exported-surface
golden tracks the addition).

### Added
- **`PrettyView.SetHostShortcuts(map[string]func())`** lets a host window's own keyboard
  shortcuts keep firing while the viewer holds keyboard focus. Fyne only dispatches a
  detected shortcut to `Canvas.AddShortcut` handlers when the focused widget does *not*
  implement `fyne.Shortcutable`; PrettyView does (for Copy/SelectAll/Undo/Redo/Paste/Cut and
  the bundled Ctrl+F), so a host's canvas-level shortcut was previously silently skipped
  whenever the viewer had focus — the same gap `registerFindShortcut` already worked around
  for Ctrl+F, generalized to any host shortcut. Entries are keyed by `ShortcutName()` and
  never override the viewer's own built-in bindings.

## [v2.3.0-alpha] — 2026-06-29 — deep-review passes 3–8: lossless JSONC comments, O(window) soft-wrap, security & docs/CI hardening

Pre-alpha deep-review passes 3–8 (issues #87–#92, #106, #110–#123). No existing exported signature
changed; one additive method (`AcceptsTab`, from the editor Tab support) makes this a **minor** — the
**/v2** surface stays additively compatible (the exported-surface golden tracks the addition).

### Added
- **The editor inserts a literal tab on `Tab`** instead of moving focus: an editable widget now
  reports `AcceptsTab() bool` (true when editable) so Fyne routes the key to the buffer (#90).
- **Read-only viewers now surface parse status.** `ParseStatus()` / `SetOnValidationChanged`
  previously updated only in editable mode; a non-editable viewer fed via `SetData` now reports the
  document's status too, so a host can react to malformed input it merely displays (#87).

### Fixed
- **`Reformat`, `Text()`, and `CopySubtree` no longer corrupt multi-line JSONC block comments.** A
  `/* … */` comment is shown on a single display row with its interior newlines escaped to a display
  `\n`; the shared pretty-line routine wrote that escaped form into the rewritten buffer, `Text()`,
  and the clipboard, so a multi-line comment collapsed (every real newline became the literal
  two-character `\n`) — silent data loss (rule 7). Comments are now re-emitted from their source
  bytes verbatim by the one routine that backs all three paths, scoped to JSONC (XML/HTML comments
  keep their canonical whitespace-collapsed form); display is unchanged (#121, #123).
- **HTML `<script>`/`<style>` `Reformat` is now idempotent.** The raw-text body re-emitted its
  source span verbatim, including surrounding whitespace-only lines, so each Reformat accreted a
  blank line unboundedly; the body's whole leading/trailing blank lines are now trimmed once, so a
  second Reformat is a fixed point (#110).
- **Reformatting a JSON string holding a raw control byte now produces valid JSON.** A C0/DEL byte
  in a string value/key was written to the buffer as its display escape (`\xNN`), which is not valid
  JSON; it is now emitted as a proper `\b`/`\t`/`\n`/`\f`/`\r` or `\u00NN` escape that round-trips (#106).

### Performance
- **Soft-wrap reflow no longer walks the whole line on every frame.** A single multi-megabyte wrapped
  line recomputed every soft-break to end-of-line on every scroll/resize frame; the per-frame break
  walk is now bounded to the visible sub-rows. The top-of-line case is O(visible window) (~520× faster
  on a 2 MB line); scrolling deep into one huge wrapped line is O(scroll-position-into-line + window) —
  reaching a sub-row in a word-wrapped line is inherently sequential — still far below the old
  O(line length). The wrap-axis analogue of the existing horizontal cull (#120).
- **Fewer per-keystroke / per-token allocations:** the editable settle path no longer double-copies
  the buffer to a string (`TextBuffer.String`, #114), and the markup grid-breaker check is generic
  over `string`/`[]byte` to drop a per-token allocation (#116).

### Security
- **Bumped `golang.org/x/image` to v0.43.0** to clear two reachable tiff tile-size DoS advisories
  (GO-2026-5062 + sibling) reachable through Fyne's window-icon decode, and **pinned the `govulncheck`
  binary** (new `GOVULNCHECK_VERSION`, run via `make vulncheck` in CI/release) so the scanner version
  is reproducible while its advisory database stays live (#119). `golang.org/x/net` was also bumped (#33).

### Changed
- **The bundled file picker now defaults to a 64 MiB read ceiling** (overridable), and the O(size)
  cost of `Reformat`/`Text`/`ShowOpenDialog` is documented (#88).
- Documentation accuracy: corrected the redo keybinding (`Ctrl/Cmd+Y`) and the `fonttheme` import path
  in the README, and reconciled the documented method table and memory figures with the code (#92, #112).
- Internal refactors with no behavior change: shared edit-commit (`commitEdit`/`commitBufferState`,
  #113), split `parseContainer` + shared parse-error recovery (#115), a single clipboard helper (#117),
  and a model DRY/naming pass (`isFoldNode`, `clampRow`, `segRange`; #118). Test coverage was tightened
  with direct geometry-culling tests and runnable examples (#111, #91).

## [v2.2.0-alpha] — 2026-06-15 — second deep-review pass: correctness, perf, theme-reset, docs & CI hardening

From a second pre-alpha deep-review pass (issues #94–#106). No existing exported signature changed;
one additive method (`ResetTheme`) makes this a **minor** — the **/v2** surface stays additively
compatible (the exported-surface golden tracks the addition).

### Fixed
- **Forced-format JSON/JSONC no longer silently drops a container's contents on unrecoverable
  input.** Under an explicit `FormatJSON`/`FormatJSONC` (e.g. a host passing a known format for a
  `.json` file), an array element or object member whose first byte can't begin a JSON value/key
  (`[NaN,1]`, `['a','b']`, `{foo:1,"ok":2}`) collapsed the whole container to an empty `[]`/`{}`
  with no error marker — discarding the user's bytes. The unparseable run is now surfaced as a
  visible error-marker line and the parser continues to the following siblings, so every byte stays
  visible (the project's core contract), matching the existing object-key/trailing-junk recovery.
  Auto-detect already routed these to raw, so only the forced-format path was affected (#94).
- **Edit-mode Copy/Cut no longer corrupts tab and control bytes on the clipboard.** In an editable
  widget, `CopySelection`/`Cut`/`SelectedText` walked the display projection, which renders a tab
  and every C0/DEL control as a single placeholder rune — so a copied/cut tab became `·` (structured
  buffers) or a control byte became a literal tab (raw buffers). Copy/Cut now source the exact edit
  buffer bytes (the projection maps 1:1 onto the buffer), giving a byte-faithful clipboard round-trip
  (CODE_BIBLE rule 7). The read-only viewer path is unchanged (#95).
- **An edit in an editable widget now invalidates an active search.** A keystroke reprojects the
  buffer and reassigns line/column coordinates, but the per-keystroke path never cleared
  `pv.search`, so highlights and the `SearchStatus` count drifted onto the wrong text as you typed
  (`Reformat` already cleared for the same reason). Edits now drop stale matches before the repaint
  (#97).
- **Regex search no longer drops real matches to zero-width hits under a small `MaxMatches`.** A
  zero-width-capable pattern (e.g. `o*`) spent the per-line match budget on the skipped empty
  matches, so real matches past them were lost and the count under-reported with `capped` false.
  The budget now counts only recorded matches (#98).
- **Robustness batch (#102):** a whitespace-only XML/HTML element (`<a>   </a>`) now renders as an
  inline empty element instead of a pointlessly-foldable container; `LineAtRow` clamps an
  out-of-range row to the last *visible* line (it could return a hidden trailing line);
  `SetWrapColumns` enables wrap even on a zero-line document (a nil-reslice left `WrapActive()`
  false); and `MouseOut` clears the fold-triangle hover so the cursor can't stay a pointer after
  the pointer leaves.

### Added
- **`ResetTheme(variant)`** clears every color override for a theme variant and reverts it to the
  built-in defaults — which track the host Fyne theme. The existing `SetTheme`/`SetSyntaxColors`
  are additive (a nil field keeps the prior override, never reverts), so this was previously
  impossible. Additive minor; the exported-surface golden is updated accordingly (#103).

### Changed
- **The built-in controls no longer clobber a host's `SetOnDataChanged` / `SetOnSearchChanged` /
  `SetOnSearchRequested`.** `NewFormatSelect` and `NewSearchBar` previously registered through those
  single-slot public setters, so using a bundled control *and* your own callback silently dropped
  one. They now subscribe through internal hooks that fire **alongside** the public callback, so an
  app can mix a built-in control with its own hook (as the docs always claimed). No API change (#99).

### Tests
- **`Reformat` output is now locked by a semantic round-trip + fuzz**, re-parsing the result with the
  stdlib (`encoding/json` with `UseNumber`, `encoding/xml`) — an oracle independent of the model's own
  serializer, which the prior `serializePretty`-vs-`Text()` parity check could not be (both share
  `AppendPrettyLine`). The structured Cut test now asserts clipboard **equality**, not substring (#100).
  The new fuzz surfaced a separate, pre-existing `Reformat` bug — a raw C0/DEL byte in a JSON string
  reformats to the invalid `\xNN` display escape — now filed as #106 and excluded from the fuzz's
  domain until fixed.

### Performance
- **`rebuildMatches` no longer re-scans every match on a wrapped line for each sub-row it occupies.**
  Since a line's matches are sorted by column, it now binary-searches to the first match touching the
  visual row's window and breaks past it — O(visible matches + log K) per sub-row instead of O(K),
  which matters on a single giant wrapped line carrying thousands of matches (#101). The same change
  documents (in DESIGN.md, with a characterization test) that the O(visible-window) reflow walk holds
  only for byte-grid (ASCII) lines; a line with any multibyte rune pays O(FirstVisibleCol) under
  horizontal scroll — a known limitation, not a regression.

### Documentation
- **Accuracy sweep (#104):** the threading docs (package doc + README) now mention the edit-mode
  settle timer alongside the search-debounce timer (both run off the Fyne goroutine); the `Reparse`
  docstring no longer claims a no-op that can't happen; the `InputConfig.DebounceFor` comment matches
  the merge semantics (a zero field keeps the default; pass a negative value for immediate); the
  README context-menu rows list *Copy subtree* and *Copy key path*; and STRUCTURE.md lists the
  `cmd/prettyview-editor` demo binary.

### CI
- **The release workflow now runs the full test gate on the released SHA before building any
  artifact.** A tag push triggers only `release.yml`, which previously built and published binaries
  without running tests (`ci.yml` fires on branches/PRs, not tags) — so the race detector, the >95%
  coverage gate, the perf guards, and the API-freeze golden never ran at release time. A `test` job
  (race + cross-package coverage + the coverage threshold + a benchmark smoke-run + `govulncheck`,
  mirroring `ci.yml`) now gates the `build` matrix via `needs: test` (#96).
- **CI hardening sweep (#105):** every GitHub Action is pinned to a commit SHA (with a `# vN`
  comment; dependabot keeps them current), prioritizing the write-scoped release publisher; `ci.yml`
  cancels superseded in-flight runs (`concurrency`) and every job has a `timeout-minutes`; the lint
  step adds `go mod verify` and a `go mod tidy` drift gate; a new **nightly** workflow (cron +
  manual) runs every fuzz target for a bounded time (uploading any crashers) and the gremlins
  mutation-efficacy gate that CODE_BIBLE documents but CI never ran; gremlins is version-pinned in
  the Makefile; and a comment records that the Codecov upload is best-effort (the awk threshold step
  is the authoritative gate).

## [v2.1.7-alpha] — 2026-06-13 — markup raw-text fidelity + parse hardening

From the pre-launch production-readiness review. No exported API signatures changed; the **/v2**
surface stays frozen.

### Fixed
- **HTML `<script>`/`<style>` bodies and XML `<![CDATA[…]]>` are now preserved byte-for-byte on
  `Reformat`** instead of being whitespace-collapsed and entity-escaped. Escaping a script body's
  `<` to `&lt;` produced invalid JavaScript (and a `//` line comment collapsed onto the next
  statement); these raw-text spans are re-emitted verbatim from the source. Ordinary element text
  is still escaped/canonicalized as before (#85).
- **A panic in the raw fallback or the model finish step can no longer escape `parse.Parse`.** The
  recover boundary previously wrapped only the structured parsers; it now covers the whole
  function, degrading to the raw fallback (or an empty document) so an unforeseen panic can't crash
  the embedding host (#86).

### Documentation
- README now documents that markup `Reformat` preserves raw-text content verbatim and
  whitespace-canonicalizes ordinary element text (#85).
- Fixed a misattached doc comment (`TypedKey`'s description sat on `KeyDown`) and a stale
  "JSONC is not rewritten" comment in the reformat path (#89).

### Performance
- **The live edit reproject now reuses a single segment-build scratch across all lines** instead
  of allocating one temporary `[]Seg` per physical line (#84, first half of the #80 follow-up).
  Combined with #80's arena pooling, a steady-state keystroke reproject of a large buffer now
  allocates **0 B / 0 allocations** on both minified and pretty-printed shapes (the pretty shape
  was ~2.16 MB / ~67 k allocations). The non-pooled `ParseEditableColored` benefits too (one
  scratch reused across lines instead of one per line). Output is byte-identical to before
  (locked by the equality fuzz). The remaining half of #84 — work strictly proportional to the
  edited region — is still open.

## [v2.1.5-alpha] — 2026-06-13 — production-hardening follow-ups

The remaining gaps from the code- & test-quality reviews (milestone "v2.2.0 — production
hardening"). No exported API signatures changed; the **/v2** surface stays frozen.

### Fixed
- **XML/HTML `Reformat` no longer decodes entities into the buffer.** Reserialization
  re-encodes the reserved characters the parser decoded (`&` → `&amp;`, `<` → `&lt;`, and a
  `"` inside an attribute value → `&quot;`), so a reformat-then-save stays valid markup and
  round-trips `&amp;` rather than emitting an invalid bare `&` (#81). Display/copy are
  unchanged — they still show the decoded text.
- **A JSONC document that begins with a comment now auto-detects as JSONC** instead of
  falling back to raw. A leading `// license` header (or `{ // note`) is an unambiguous
  JSONC signal, so the comment is preserved as a visible node; a `//` inside a string value
  still stays plain JSON (#82).

### Performance
- **The live edit reproject now reuses its Document arenas and the buffer snapshot across
  keystrokes** instead of re-allocating the whole projection every time (#80). A keystroke
  reproject of a large (over-budget, monochrome) buffer drops from ~18.6 MB / 18 allocations to
  ~32 B / 1 allocation, and is ~35 % faster on both minified and pretty-printed multi-MB
  buffers — a GC-pressure/RSS/jitter win. The pooled projection is byte-identical to a fresh
  parse (locked by a randomized equality fuzz), so caret/selection/search behavior is unchanged.
  Per-keystroke wall time is still proportional to the buffer (the snapshot copy and rune-count
  extent pass are inherently whole-buffer); work strictly proportional to the edited region is a
  separate, deferred follow-up (#84).

### Changed
- **Dropped the dead `tabWidth` parameter from the internal `ParseEditableColored`** — every
  grid-hostile byte (a tab included) renders as one placeholder rune, so there was no
  tab-width to honor. Internal package only; the `/v2` public surface is unchanged (#83).

## [v2.1.4-alpha] — 2026-06-13 — reflow allocation + mutation testing

### Performance
- Reuse the soft-wrap break scratch across reflows instead of re-allocating the whole wrapped
  line's break list every scroll tick (review #3).

### Changed
- Make the API-surface golden line-ending-agnostic and pin LF via `.gitattributes`, so the
  cross-OS CI (added in #69) passes on a Windows CRLF checkout.
- Add `make mutation` (gremlins) to measure test *efficacy* beyond coverage; the pure logic
  packages stand at 100 % (review #3, documented in CODE_BIBLE/WORKFLOWS).

## [v2.1.3-alpha] — 2026-06-12 — P2 production hardening

### Fixed
- Close four latent defensive gaps in the parsers/buffer (a trailing backslash pushing past
  EOF, and similar) (#76).

### Performance
- Preallocate the reformat source spans and binary-search the caret remap (millions of spans
  on a multi-MB reformat); memoize the gutter digit width; add regression benches (#77).

### Changed
- Lower the `go` directive to the real floor, unpin `govulncheck`, and document the deps (#79).

### Tests
- Lock the binary-search caret-remap against the linear oracle (#77); convert a self-erasing
  `t.Skip` to `t.Fatal` and lock the structured-classification guard (#78).

## [v2.1.2-alpha] — 2026-06-12 — cross-OS CI + robustness + test breadth

### Fixed
- Clear the undo history when `SetData` re-seeds the buffer, so an undo can't resurrect a
  previous document's bytes (#66).
- Bound the bundled Open dialog's read by `WithMaxInputBytes` (#73).

### Performance
- Stop copying the whole buffer on every delete / arrow keystroke (#68).

### Changed
- CI now runs the test suite on Windows and macOS, not just Linux (#69).

### Tests
- XML/HTML editor round-trip + undo-restores-bytes parity (#70); exercise the real async
  debounce path under `-race` plus the shutdown drop (#71); fuzz the editor undo round-trip,
  caret cells and wrap partition, with an unbounded-undo oracle fix (#72); tighten the
  model-size guard to the documented band (#74); document production limits + accessibility (#75).

## [v2.1.1-alpha] — 2026-06-11 — live-colorizer budget

### Performance
- Cap the live colorizer with a 2 MiB budget so a large editable buffer is rendered monochrome
  rather than re-lexed on every keystroke; color resumes automatically once it drops back under
  budget (#65).

## [v2.1.0-alpha] — 2026-06-11 — live highlighting while typing

### Changed
- **Edit mode: real-time syntax highlighting while typing, and prettify on demand.** The
  editor no longer swaps to a separate structured projection or reflows on a timer. While
  you type, the buffer is shown through a tolerant, layout-preserving syntax colorizer —
  live colors on every keystroke, with the caret kept an exact buffer position — so typing
  never breaks the existing formatting.
  - **`AutoFormat` now defaults to `AutoFormatOff`** (was `AutoFormatOnPause`): nothing
    reflows the text out from under you. Opt into `AutoFormatOnPause` / `AutoFormatOnBlur`
    for the old auto behavior.
  - **`Reformat()` now pretty-prints by rewriting the edit buffer in place** (instead of a
    display-only swap) and remaps the caret to the same token, so the prettified layout
    persists as you keep typing. It rewrites only a structured, *valid* parse; raw or
    invalid input is left exactly as typed. `Source()` therefore returns the indented bytes
    after a `Reformat`, and a reformat is a single undo unit.
  - The settle (debounced) now refreshes live parse validity and fires `OnChanged`/the
    validation callback without reflowing; `SetData` no longer arms a settle.
  - No exported API signatures changed; the **/v2** surface stays frozen.
- The editor demo (`make run-editor`) reflects the new model: live colors as you type, a
  Reformat button that prettifies in place, no surprise auto-formatting.

### Fixed
- Resolve the dead-code / duplication / gap audit (#55–#64) and raise the quality bar; drop
  code orphaned by the live-highlight redesign; guard JSONC reformat; harden tests.

### Added
- An editable-input editor demo, and `make run-viewer` / `make run-editor`.

## [v2.0.0-alpha] — 2026-06-11 — editable input + live formatting

v2 makes the same widget an **opt-in light editor**: a host can let a user type or paste
data and watch it pretty-format live. Read-only hosts migrate by changing only the import
path — see [MIGRATION.md](MIGRATION.md). The exported surface is re-frozen as the **/v2**
surface (`TestExportedSurfaceGolden`); a future breaking change ships under `.../v3`.

### Changed (breaking)
- **Module path** bumped to `github.com/ideaconnect/go-fyne-pretty-view/v2` (Go semantic
  import versioning). This is the only breaking change: **no v1 symbol was renamed or had
  its semantics changed.** Read-only ergonomics (`New`, `NewWithData`, `SetData`/`SetText`,
  `Source`, `Reparse`, `Format`, all `With*`) are preserved with v1 semantics.

### Added
- **Edit mode (opt-in, construction-time):** `WithEditable()` + `Editable() bool`. The
  input-vs-output purpose is fixed at construction — there is no `SetEditable` and no
  chrome toggle (a host-only runtime flip is deferred, see issue #54). A rendered caret,
  character input, Enter/arrows/Home/End, and selection editing.
- **Live formatting:** `InputConfig{ DebounceFor, AutoFormat, MaxEditBytes }` +
  `AutoFormatMode` (`AutoFormatOff`/`AutoFormatOnPause`/`AutoFormatOnBlur`),
  `WithInputConfig`/`SetInputConfig`, and `Reformat()`. On a debounced pause (or an
  explicit `Reformat`) the buffer is re-parsed into the structured, syntax-colored view;
  the caret is anchored across the reformat by its byte offset.
- **`Text() string`** — the document as displayed (pretty), distinct from the raw
  `Source()` bytes; `Source()`/`Reparse` read the live edit buffer in edit mode.
- **Caret API:** `Caret() (line, col int)`, `SetCaret(line, col int) bool`.
- **Undo/redo:** `Undo()`, `Redo()`, `WithUndoLimit(n)` (word-coalesced, bounded).
- **Clipboard:** `Cut()`, `Paste()` (control-byte-safe, one undo unit).
- **Validation feedback:** `ParseStatus{ OK, ErrorLine }`, `ParseStatus()`,
  `SetOnValidationChanged`, and an error-tinted gutter marker.
- **`SetOnChanged(func(string))`** — fired (debounced) after the edited text settles.

## [v1.1.0-alpha] — 2026-06-11

### Added
- The built-in toolbar and search-bar icon controls now carry **hover tooltips** (via
  [fyne-tooltip](https://github.com/dweymouth/fyne-tooltip)) — e.g. *Find next*,
  *Previous match*, *Case-sensitive*, *Regular expression*, *Open file…*, *Expand all*,
  *Collapse all*, *Toggle soft-wrap*. Tooltips render when the host wraps its window in
  `fynetooltip.AddWindowToolTipLayer(content, canvas)` (the demo does this); they are
  absent, not an error, without it. Additive and backward-compatible (the control
  constructors still return `fyne.CanvasObject`).

## [v1.0.0-alpha] — 2026-06-11 — frozen public surface

The exported API of `prettyview` and `fonttheme` is declared stable as of v1.0.0 and
guarded by `TestExportedSurfaceGolden`; see the README **Stability** section. After
1.0 a breaking change ships under a new major module path (`.../v2`).

### Changed (breaking)
- `Match` now uses `int` for all columns (`Line` was `int32`), and
  `PrettyView.Matches() []Match` returns a snapshot of the current hits.
- `WithSearchConfig` merges field-by-field over the defaults: a zero field keeps its
  default, removing the `DebounceFor: 0` zero-value trap. A negative `DebounceFor`
  disables keystroke coalescing.
- `DefaultToolbarConfig(win fyne.Window)` takes the window, so it truly enables every
  control (`nil` omits Open and Ctrl/Cmd+F).

### Added
- A frozen exported-surface golden test (`testdata/api_surface.txt`) and a
  **Stability** section in the README and both package docs.

### Fixed
- Search bar: pressing Enter (find-next) repeatedly now advances through every match
  (1→2→3→…, wrapping) instead of always snapping back to match #2.
- Search bar: the leading magnifier renders at button size and padding (aligned with
  the control row) instead of as a small bare icon.

### Documentation
- Pinned the `Search` (immediate) vs `SearchDebounced` (coalescing) contract and the
  `SearchMode` constants; `Source()` notes that its slice aliases the retained buffer.

## [v0.9.0-alpha] — 2026-06-11 — feature-complete + freeze candidate

### Added
- `ScrollToLine(line) bool`, `ScrollOffset()`, and `SetScrollOffset(pos)` — a
  format-independent programmatic scroll / go-to-line API and scroll-position
  save/restore.
- `CollapseToDepth(d)` / `ExpandToDepth(d)` — runtime fold-to-depth on `PrettyView`
  and `Document`.
- `WithLineNumbers()` — an opt-in line-number gutter (numbers drawn from the model,
  no per-line widgets).
- Right-click **Copy key path** (JSON/JSONC) — the clicked node's JSONPath accessor,
  e.g. `$.users[1].name`.
- Keyboard selection and fold control: `Shift`+arrows / `Shift`+`Home`/`End` extend a
  selection from the caret, `Enter` toggles the caret line's fold, `Left`/`Right`
  scroll horizontally.
- `example_test.go` (rendered on pkg.go.dev), `CHANGELOG.md`, and `SECURITY.md`;
  release archives now ship a `SHA256SUMS` manifest.

### Changed
- `CopySubtree(byteOffset)` and `ExpandTo(byteOffset)` now resolve nodes for **XML and
  HTML** too (real per-node source byte offsets are populated), not JSON/JSONC only.

## [v0.5.0-alpha] — parser hardening + chrome parity

### Added
- `FuzzParse` native fuzz target across all formats (run in CI), plus a govulncheck
  gate in CI and the release workflow.
- Search bar: case-sensitive (`Aa`) and regex (`.*`) toggles, Shift+Enter (find
  previous), Esc (clear); the counter shows `bad regex` for an invalid pattern.
- Public `SearchDebounced(q)` (coalescing scan) and `SearchError() error`.
- Right-click **Copy subtree** for the node under the cursor — works for every format.
- `WithMaxInputBytes(n)` caps `SetData`/`SetText` input.
- JSONC `//` and `/* */` comments now render as nodes (visible, searchable, copyable).

### Fixed
- Control-byte leaks into display lines (XML/HTML text and tag/attribute names) found
  by fuzzing; a `recover()` boundary degrades a parser panic to the raw fallback;
  HTML nesting depth is bounded; the file-open dialog surfaces picker errors instead
  of swallowing them.

### Security
- Bumped `golang.org/x/image` to v0.41.0, clearing the last reachable CVEs;
  `govulncheck ./...` reports no vulnerabilities.

## [v0.4.0-alpha] — honor the invariants under load

### Changed
- Search match-highlight rectangles are culled to the horizontal visible window —
  per-reflow rect count is O(visible columns), not O(matches).
- A byte==column-grid fast path makes a reflow deep into a huge/soft-wrapped line
  O(visible window), not O(scroll position) (a 2 MB line: ~16 ms → ~1.4 ms).
- Regex search gained a literal-prefix prefilter; performance/model-size docs were
  re-scoped to measured numbers (plain scan ~5 ms; model ~4.85×–7.1× source).

### Added
- Renderer-attached perf/alloc regression guards and a benchmark smoke step in CI.

## [v0.3.0-alpha] — stop silently dropping or misrepresenting input

### Fixed
- JSON auto-detect requires a plausible token after a leading bracket (log/markdown
  lines no longer mis-parse as JSON); trailing content after a JSON root falls back to
  raw (NDJSON stays visible); raw control bytes in segments are C-escaped; a search
  match on a collapsed fold-head is now highlighted.

### Changed
- `ExpandTo` and `CopySubtree` return `bool` and are documented JSON/JSONC-only;
  `CopySubtree` copies the pretty-printed rendering.

### Security
- Toolchain bumped to go 1.26.4, clearing two stdlib CVEs.

## [v0.2.0-alpha] — fonts, icons, parser/search hardening

### Added
- Opt-in `fonttheme` subpackage bundling JetBrains Mono + Inter (SIL OFL 1.1).
- Toolbar icons switched to Font Awesome Free (CC BY 4.0).

### Fixed
- Parser robustness across JSON/XML/HTML detection and recovery; a regex-search anchor
  regression (`^`, `\b`, `\B`) where re-slicing re-anchored the pattern.

## [v0.1.0-alpha] — initial alpha

- First public alpha of the virtualized JSON/JSONC/XML/HTML/raw viewer widget:
  syntax highlighting, folding with collapse summaries, char-level selection and copy,
  search with reveal-into-folds, optional soft-wrap, and an opt-in toolbar — built to
  a hard memory budget (only viewport-many rows are ever live widgets).

[Unreleased]: https://github.com/ideaconnect/go-fyne-pretty-view/compare/v2.8.0...HEAD
[v2.8.0]: https://github.com/ideaconnect/go-fyne-pretty-view/compare/v2.7.0...v2.8.0
[v2.7.0]: https://github.com/ideaconnect/go-fyne-pretty-view/compare/v2.6.0-alpha...v2.7.0
[v1.1.0-alpha]: https://github.com/ideaconnect/go-fyne-pretty-view/compare/v1.0.0-alpha...v1.1.0-alpha
[v1.0.0-alpha]: https://github.com/ideaconnect/go-fyne-pretty-view/compare/v0.9.0-alpha...v1.0.0-alpha
[v0.9.0-alpha]: https://github.com/ideaconnect/go-fyne-pretty-view/compare/v0.5.0-alpha...v0.9.0-alpha
[v0.5.0-alpha]: https://github.com/ideaconnect/go-fyne-pretty-view/releases/tag/v0.5.0-alpha
[v0.4.0-alpha]: https://github.com/ideaconnect/go-fyne-pretty-view/releases/tag/v0.4.0-alpha
[v0.3.0-alpha]: https://github.com/ideaconnect/go-fyne-pretty-view/releases/tag/v0.3.0-alpha
[v0.2.0-alpha]: https://github.com/ideaconnect/go-fyne-pretty-view/releases/tag/v0.2.0-alpha
[v0.1.0-alpha]: https://github.com/ideaconnect/go-fyne-pretty-view/releases/tag/v0.1.0-alpha
