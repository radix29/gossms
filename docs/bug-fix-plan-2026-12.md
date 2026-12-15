# Bug-fix plan, 2026-12-15

Review of gossms, gosmo, tuikit and gokit. Three bugs, each reproduced with a
throwaway test (nothing in the repos was edited). Breaking changes in gosmo and
tuikit are allowed; gokit changes should stay source-compatible.

Status: **plan only, not implemented.** Do not commit; the user commits.

## Bug 1 - One wrongly-typed setting discards the whole config (gossms)

`internal/config/config.go` `decodeConfig` (line ~690):

```go
err := json.Unmarshal(data, cfg)
if err != nil { cfg = new(Config) }
```

`encoding/json` only stops early on a `*json.SyntaxError`. On a
`*json.UnmarshalTypeError` it skips the offending field and decodes the rest,
but `decodeConfig` throws that partial result away.

Repro (overlay test in `internal/config`): `{"connections":[{...},{...}],
"max_cell_length":"40"}` gives `err != nil`, `len(cfg.Connections) == 0`.

Impact: a hand edit or a future/older build writing one field with another type
makes every saved connection vanish from the UI. `Save` re-reads through
`parseConfig` (`config_save.go:147`), so the next save writes a file holding
only the connections added this session. The old content survives only in the
`.corrupt-<time>` copy. `profile.go:218` shares `decodeConfig`.

Fix:
1. In `decodeConfig`, reset to `new(Config)` only when the error is not an
   `*json.UnmarshalTypeError` (use `errors.AsType`). For a type error keep the
   partial config; the clamps below it already replace a zero/invalid value with
   its default.
2. Keep returning the error so `parseConfig` still writes the `.corrupt` copy
   (the user's original bytes stay recoverable) and logs which field was bad.
   Decide whether `Save` should then refuse (current behaviour for unparseable
   files) or proceed: proceeding is safe once the connections are kept, and
   rewrites the bad field with a valid value.
3. `Connection.UnmarshalJSON` (config.go:338) has the same shape for one bad
   connection field; check it fails per connection, not for the whole list.
4. Tests (`internal/config/config_test.go`): wrong-typed setting keeps
   connections; wrong-typed field inside one connection; real syntax error still
   starts empty and keeps the `.corrupt` copy; `Save` after a type error keeps
   the connections.

Docs: `docs/open-threads.md` only if step 2 is left undecided.

## Bug 2 - textenc Encode/Decode do not round-trip (gokit)

`~/go/gokit/textenc/textenc.go`. Found by encoding random text in every
`Encoding` and decoding it back.

a) **Leading U+FEFF with `UTF8`.** `Encode("﻿select", UTF8)` yields bytes
   that start with `EF BB BF`, which `Decode` reads as a UTF-8 BOM: it strips the
   character and reports `UTF8BOM`. The text changes and the encoding flips.
   (UTF-16/32 round-trip correctly because their BOM is written in front of the
   text's own U+FEFF.)

b) **Leading U+0000 with `UTF16LE`.** The output starts `FF FE 00 00`, which is
   also UTF-32LE's mark, and `Decode` tests UTF-32LE first. Observed:
   `"\x00\x00\n"` decodes to `"\U000a0000"` with `lossy == false` (silent
   corruption); `"\x00\n"` decodes as UTF-32 with `lossy == true`. The comment
   in `Decode` accepts the ambiguity for a real file, but `Encode` can produce
   it from editor text.

Fix:
1. `Encode`, `UTF8` case: if `text` starts with U+FEFF, emit `BOMUTF8 + text`
   (the doubled mark decodes back to the same text; the file reloads as
   `UTF8BOM`, no data lost). Document it on `Encode`.
2. `Decode`: take the UTF-32LE branch only when the payload after the mark is a
   multiple of 4 bytes and every code point is valid; otherwise fall through to
   UTF-16LE. This resolves every case in (b) except an even count of leading
   NULs followed by nothing else, which stays UTF-32 (genuinely ambiguous);
   document that residual case. Apply the same rule to the BE pair for symmetry
   (`00 00 FE FF` cannot be a UTF-16 mark, so BE needs no change; say so in a
   comment).
3. Tests in `textenc_test.go`: a table round-trip over all six encodings and
   atoms {U+FEFF, NUL, CR, LF, CRLF, U+2028, emoji}; the residual ambiguous
   input asserted explicitly.
4. gossms: grep callers (`Decode`/`Encode`: editor open/save, CLI script file)
   for code that assumes `Encode(s, UTF8)` is just `[]byte(s)`.

## Bug 3 - TabGroupLayout.Split floors disagree (tuikit)

`controls/tab_group.go` `Split` (line ~47) and `footer` (line ~61).

`Split` reserves footer rows with `max(MinContentRows, 1)` and caption rows with
`max(MinContentRows, 0)`; `footer()` then recomputes the footer from the
already-reduced body with `max(MinContentRows, 1)` again. With
`MinContentRows == 0` (the zero value) the two disagree, so the caption takes
rows the footer was promised.

Repro: `TabGroupLayout{CaptionRows: 5, FooterRows: 2}`, width 20:
height 8 gives caption 5, footer 1, content 1; with `MinContentRows: 1` the same
height gives caption 4, footer 2. Footer rows shrink only because the caption
grew, which is backwards (the caption is the one that should yield).

Fix (breaking changes allowed):
1. Compute the footer once, in `Split`, from the pre-caption `available` and one
   floor `minContent := max(l.MinContentRows, 1)`; use it for both caption and
   footer; have `footer()` take the already-decided height instead of
   re-deriving it (the Hidden / too-small early return passes the height from
   the plain `bounds`).
2. Decide whether `MinContentRows == 0` should mean "content may be empty" (then
   use 0 everywhere) or "at least one row" (then use 1 everywhere). Recommended:
   1 everywhere, matching `pageVisible()` in `tab_group_pages.go:91`, which
   already floors at 1.
3. Tests in `tab_group_test.go`: a table over heights 1..10 and
   `MinContentRows` 0 and 1 asserting the footer height never depends on the
   caption's, the partition tiles the bounds exactly, and `Content.H >= 1`
   whenever `Body.H >= 1`.
4. Grep gossms for `TabGroupLayout{` and `FooterRows` users and check none
   relied on the old squeeze (only `NewTabGroupWithPages` and `NewTabGroup` set
   `MinContentRows` in tuikit; none set `FooterRows`).

## Recommended implementation order

1. **Bug 1 (config).** Highest user impact (silent loss of saved connections),
   self-contained in `internal/config`, no library change.
2. **Bug 2 (gokit textenc).** Data-fidelity bug in a library the editor and CLI
   share. Land it in gokit first (tests there), then run `go test ./...` in
   tuikit and gossms against the active `replace` before touching callers.
3. **Bug 3 (tuikit layout).** Lowest impact (needs `MinContentRows == 0` plus a
   footer); do it last, with the broader layout tests.

Per bug: change, `gofmt -w .`, `go vet ./...`, `staticcheck ./...`,
`deadcode -test ./...`, `go test ./...` (add `-race -count=1` for the config
save path), then drive the built binary per `docs/testing.md` (Bug 1: a
config.json with `"max_cell_length":"40"` and two connections - both must
still show in the connect dialog; Bug 2: open and save a UTF-8 file whose first
character is U+FEFF; Bug 3: no gossms screen exposes it today, so unit tests
only). Update `CHANGELOG.md` only when asked.

## Reviewed and not a bug

Checked without findings: gokit `fileutil` (atomic writes, lock, log rotation),
`secret`, `export` JSON/CSV/XML writers and CSV reader, `format` JSON/XML;
tuikit `core` text helpers (property-tested: Truncate, TruncateLeft,
TruncateLine hold their width; WrapText exceeds the width only for a single
grapheme wider than it, which is documented), editor search and the document
splice log, TabGroup pages; gosmo quoting, name splitting, DSN building, retry
classification; gossms `safety.Classify`, `sqltext` batch splitting, result-grid
sort keys. Narrow edge cases left alone (not worth a change): `secret.LoadOrCreateKey`
can see a half-written key on a filesystem that cannot hard-link (documented on
`CreateAtomic`); `parseVersion` reads a 4-part version's patch as 0.
