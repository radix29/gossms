package format

import (
	"context"
	"fmt"

	gkformat "github.com/radix29/gokit/format"
)

// verify is the runtime half of "formatting never changes meaning": it
// compares in and out as token streams with whitespace ignored, and any
// difference refuses the edit (ErrGuard) instead of handing the user a
// formatter bug. Tests can't cover every document a user formats; this runs
// on each one.
//
// A language whose formatter has no case here fails closed — registering a
// formatter without its guard can't ship output.
func verify(ctx context.Context, l Language, in, out string) error {
	return verifyLexed(ctx, l, in, nil, out)
}

// Verify is the guard Format runs, for a caller that formatted part of a
// document and must check the result in the whole one: a selection that starts
// inside a string, comment or CDATA section above it passes the guard on its
// own (it lexes as code) yet rewrites that value in place. It returns nil or
// an error wrapping ErrGuard, or ctx's error when ctx ends first.
func Verify(ctx context.Context, l Language, before, after string) error {
	return verify(ctx, l, before, after)
}

// verifyLexed is verify with in's SQL lexing already done (inLex, from
// lexSQL(in)); nil lexes in here.
//
// A lexing that stopped because ctx ended reads as text that "no longer
// tokenizes", so ctx's error is checked before any ErrGuard is reported: a
// cancelled format is not a formatter bug.
func verifyLexed(ctx context.Context, l Language, in string, inLex *sqlLexed, out string) error {
	err := verifyTokens(ctx, l, in, inLex, out)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
	}
	return err
}

// verifyTokens is verifyLexed's comparison, per language.
func verifyTokens(ctx context.Context, l Language, in string, inLex *sqlLexed, out string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	switch l {
	case LangJSON:
		return gkformat.VerifyJSON(ctx, in, out)
	case LangXML:
		return gkformat.VerifyXML(ctx, in, out)
	case LangSQL:
		n, same, err := sqlSameTokens(ctx, in, inLex, out)
		if err != nil {
			return fmt.Errorf("%w (SQL no longer tokenizes)", ErrGuard)
		}
		if same {
			return nil
		}
		return fmt.Errorf("%w (SQL differs at token %d)", ErrGuard, n+1)
	}
	return fmt.Errorf("%w (no check for %s)", ErrGuard, l)
}
