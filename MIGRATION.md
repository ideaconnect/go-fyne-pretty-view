# Migrating from v1 to v2

v2 turns the read-only viewer into an **opt-in light editor** — a host can let a user
type or paste data and watch it pretty-format live — while keeping every v1 behavior
intact. It ships under a new major module path because new exported symbols cannot be
added to the frozen v1 surface (Go [semantic import versioning](https://go.dev/ref/mod#major-version-suffixes)).

## TL;DR

- **Read-only hosts:** change the import path. That is the only required change.
- **Editing is opt-in and additive:** nothing changes unless you pass `WithEditable()`.
- **No v1 symbol was renamed or changed semantics.** v2 is additive over v1, except the
  module path.

## The one required change (read-only hosts)

```sh
go get github.com/ideaconnect/go-fyne-pretty-view/v2@latest
```

```diff
-import prettyview "github.com/ideaconnect/go-fyne-pretty-view"
+import prettyview "github.com/ideaconnect/go-fyne-pretty-view/v2"
```

Everything else is unchanged: `New`, `NewWithData`, `SetData`/`SetText`, `Source`,
`Reparse`, `Format`, the fold/scroll/search/selection API, all `With*` options, and the
`fonttheme` package keep their v1 names and semantics.

## Opt-in editing (new in v2)

Construct the widget with `WithEditable()`. The input-vs-output purpose is **set at
construction**, and the widget renders no view/edit toggle; since a later v2.x minor the
host may switch it with `SetEditable` (see [Not in v2.0](#not-in-v20) and
[docs/DESIGN.md §12](docs/DESIGN.md)).

```go
ed := prettyview.New(
    prettyview.WithEditable(),
    prettyview.WithInputConfig(prettyview.InputConfig{AutoFormat: prettyview.AutoFormatOnPause}),
)
ed.SetOnChanged(func(text string) { /* mirror the edited text into your host */ })
ed.SetOnValidationChanged(func(s prettyview.ParseStatus) { /* show valid / error line */ })
```

A complete, compiled example lives in [examples/migrate/](examples/migrate/main.go).

### New surface (all additive)

| Area | Symbols |
|------|---------|
| Mode | `WithEditable()`, `Editable() bool` |
| Live formatting | `InputConfig{ DebounceFor, AutoFormat, MaxEditBytes }`, `AutoFormatMode` (`AutoFormatOff`/`AutoFormatOnPause`/`AutoFormatOnBlur`), `WithInputConfig`, `SetInputConfig`, `Reformat()` |
| Text | `Text() string` (the displayed/pretty text) — see below |
| Caret | `Caret() (line, col int)`, `SetCaret(line, col int) bool` |
| History | `Undo()`, `Redo()`, `WithUndoLimit(n)` |
| Clipboard | `Cut()`, `Paste()` (Copy already existed) |
| Validation | `ParseStatus{ OK, ErrorLine }`, `ParseStatus()`, `SetOnValidationChanged` |
| Callback | `SetOnChanged(func(string))` |

### `Text()` vs `Source()`

- **`Source() []byte`** — the raw bytes the user typed/loaded. In edit mode it is the
  live edit buffer (a fresh, owned copy); read-only, it is the v1 retained input.
- **`Text() string`** — the document *as displayed*: the pretty, depth-indented form
  after a reformat, or the raw text while typing.

Round-trip: `SetData(pv.Source(), pv.Format())` reproduces an equivalent document, so an
editable widget's edits reload into a read-only viewer losslessly.

### Not in v2.0

Runtime mode-flipping was out of scope for v2.0: the mode was construction-time only.
A host-only runtime flip has since landed as an additive v2.x minor
([#54](https://github.com/ideaconnect/go-fyne-pretty-view/issues/54)): `SetEditable(bool)`
switches one widget between viewer and editor from the host's own UI, and
`SetOnEditModeChanged(func(editable bool))` reports the switch. Leaving edit mode keeps
the edits, and every switch clears the undo history, the selection and the folds. The
widget still renders no view/edit toggle (see [docs/DESIGN.md §12.3](docs/DESIGN.md)).

## Renamed / changed-semantics table

| v1 symbol | v2 | Note |
|-----------|----|------|
| *(all)* | *unchanged* | No v1 symbol was renamed or had its semantics changed. The only breaking change is the module-path suffix `/v2`. |

The exported surface is pinned by `TestExportedSurfaceGolden`
(`testdata/api_surface.txt`), now frozen as the **/v2** surface; a future breaking change
ships under `.../v3`.

## Maintenance policy

- **v2** is where features land.
- **v1** is frozen: it receives **critical and security fixes only**, on a
  `v1-maintenance` branch. New features are not back-ported.
