# Fix progress

Log of the autonomous fix loop started 2026-12-24 over gossms, gosmo, tuikit
and gokit. Commits are local, on `fix/open_threads` in each repo; nothing is
pushed.

## Fixed

| # | Repo | Issue | Fix | Verified |
|---|---|---|---|---|
| 1 | tuikit | A click on the frame of an open drop-down list (Classic) closed the list and reached the widget under it | The frame belongs to the list: the press is claimed and the list stays open | Regression test, both directions, framed and frameless palettes |
| 2 | tuikit | Opening "More ▾" on a tool row whose cells had just been replaced by fewer panicked (index out of range) | Hidden cells the row no longer has are skipped; no menu when none are left | Found by a random-input harness; regression test; harness clean afterwards |
| 3 | gossms | Format Document's Lowercase style refused a script (safety check failed) with a dotted name starting `TOP.`, `ALL.` or `DISTINCT.` after SELECT | The layout no longer reads a part of a dotted name as SELECT's own keyword, as its guard already did not | Found by `FuzzFormatSQL`; both inputs kept as seeds; 7 more minutes (9.7M runs) clean |
| 4 | gossms | Extended Events viewer: a filter `= nan` passed every number, and 64-bit values past 2^53 that round to one float (two `query_hash`es) were filtered and grouped as equal | NaN is text; such integers compare by their exact digits, in the filter and the groups alike | Unit test over both, filter and group key agreeing |
| 5 | gossms | Classic highlighter: a `DBCC` command name or a `sys.` object on the next line lost its colour (open thread) | The walk is part of the cached line state, so it crosses line breaks, blank lines and comments | Test fails with the old highlighter |
