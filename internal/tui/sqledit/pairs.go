package sqledit

import (
	"strings"

	"github.com/radix29/gossms/internal/sqltext"
	"github.com/radix29/tuikit/controls/editor"
)

// PairAt is the query editor's editor.PairFinder: the parenthesis, BEGIN, CASE
// or END the caret touches and its partner, or nil. Text in comments, literals
// and quoted identifiers never pairs, and neither does anything across a GO.
//
// Between two such tokens the caret means the one it encloses text with: a
// closer just left of it, then an opener just right, then the other two. An
// unpaired token marks nothing, as does the BEGIN of BEGIN TRANSACTION or
// BEGIN DIALOG and the END of END CONVERSATION, which open and close no block.
func PairAt(doc *editor.Document, row, col int) []editor.PairSpan {
	at, ok := pairTokenAt(doc, row, col)
	if !ok {
		return nil
	}
	partner, ok := partnerOf(doc, at)
	if !ok {
		return nil
	}
	return []editor.PairSpan{at, partner}
}

type pairKind uint8

const (
	pairNone pairKind = iota
	pairParenOpen
	pairParenClose
	pairBegin
	pairCase
	pairEnd
)

func (k pairKind) closer() bool { return k == pairParenClose || k == pairEnd }

// pairKindOf classifies a token Next began in ModeNormal.
func pairKindOf(line []rune, t sqltext.Token) pairKind {
	switch t.Kind {
	case sqltext.KindPunct:
		switch line[t.Start] {
		case '(':
			return pairParenOpen
		case ')':
			return pairParenClose
		}
	case sqltext.KindWord:
		// The length test spares nearly every word the string conversion.
		if n := t.End - t.Start; n < len("END") || n > len("BEGIN") {
			return pairNone
		}
		switch strings.ToUpper(string(line[t.Start:t.End])) {
		case "BEGIN":
			return pairBegin
		case "CASE":
			return pairCase
		case "END":
			return pairEnd
		}
	}
	return pairNone
}

// pairTokenAt finds the pairing token the caret touches, by PairAt's order.
// It lexes one line, so a caret on anything else costs nothing more.
func pairTokenAt(doc *editor.Document, row, col int) (editor.PairSpan, bool) {
	if row < 0 || row >= doc.Len() {
		return editor.PairSpan{}, false
	}
	line, st := doc.Line(row), LineState(doc, row)
	best, bestRank := editor.PairSpan{}, 4
	for i := 0; i < len(line); {
		fresh := st.Mode == sqltext.ModeNormal
		var t sqltext.Token
		t, st = sqltext.Next(line, i, len(line), st)
		if t.Kind == sqltext.KindEnd || t.Start > col {
			break
		}
		i = t.End
		if t.End < col || !fresh {
			continue
		}
		k := pairKindOf(line, t)
		if k == pairNone {
			continue
		}
		// Inside a word, both ranks below are 0 or 1 and nothing competes.
		rank := 0
		switch {
		case t.End == col && !k.closer():
			rank = 2
		case t.Start == col && k.closer():
			rank = 3
		case t.Start == col:
			rank = 1
		}
		if rank < bestRank {
			best, bestRank = editor.PairSpan{Row: row, Start: t.Start, Len: t.End - t.Start}, rank
		}
	}
	return best, bestRank < 4
}

// openPair is an opener waiting for its closer. tag is TRY or CATCH for a
// BEGIN TRY/CATCH, which only the same END closes.
type openPair struct {
	kind pairKind
	tag  string
	span editor.PairSpan
}

// partnerOf finds the partner of target, a token pairTokenAt returned, by
// pairing target's batch from its start until target's own pair closes.
//
// From the start, not outward from target: whether an END is a CASE's (whose
// alias may be spelled TRY or CONVERSATION) or a block's depends on what is
// open there.
func partnerOf(doc *editor.Document, target editor.PairSpan) (editor.PairSpan, bool) {
	p := pairer{target: target}
	from := target.Row
	for from > 0 && !isGoLine(doc, from-1) {
		from--
	}
	st := LineState(doc, from)
	for row := from; row < doc.Len() && !p.done; row++ {
		line := doc.Line(row)
		if row > from && st.Mode == sqltext.ModeNormal && sqltext.IsGoSeparatorLine(line) {
			break
		}
		for i := 0; i < len(line) && !p.done; {
			fresh := st.Mode == sqltext.ModeNormal
			var t sqltext.Token
			t, st = sqltext.Next(line, i, len(line), st)
			if t.Kind == sqltext.KindEnd {
				break
			}
			i = t.End
			if fresh && t.Kind != sqltext.KindComment {
				p.feed(line, row, t)
			}
		}
		st = st.NextLine()
	}
	if !p.done {
		p.settle("") // a BEGIN or END that is the batch's last token
	}
	return p.partner, p.found
}

// isGoLine reports whether line row is a batch separator.
func isGoLine(doc *editor.Document, row int) bool {
	return sqltext.IsGoSeparatorLine(doc.Line(row)) && LineState(doc, row).Mode == sqltext.ModeNormal
}

// pairer pairs a batch's tokens, fed in order, until it knows target's partner.
type pairer struct {
	target, partner editor.PairSpan
	found, done     bool

	open []openPair
	// held is a BEGIN or END whose meaning the next token decides.
	held     editor.PairSpan
	heldKind pairKind
	afterDot bool // the previous token was '.', so a keyword is a name part
}

func (p *pairer) feed(line []rune, row int, t sqltext.Token) {
	if p.heldKind != pairNone {
		next := ""
		if t.Kind == sqltext.KindWord {
			next = strings.ToUpper(string(line[t.Start:t.End]))
		}
		if p.settle(next); p.done {
			return
		}
	}
	afterDot := p.afterDot
	p.afterDot = t.Kind == sqltext.KindPunct && line[t.Start] == '.'
	span := editor.PairSpan{Row: row, Start: t.Start, Len: t.End - t.Start}
	switch k := pairKindOf(line, t); k {
	case pairParenOpen:
		p.push(k, "", span)
	case pairParenClose:
		// A CASE left open inside the parentheses ends with them.
		p.close(span, func(o openPair) bool { return o.kind == pairParenOpen }, pairBegin)
	case pairCase:
		if !afterDot {
			p.push(k, "", span)
		}
	case pairBegin, pairEnd:
		if !afterDot {
			p.held, p.heldKind = span, k
		}
	case pairNone:
		if t.Kind == sqltext.KindPunct && line[t.Start] == ';' {
			p.endExpression()
		}
	}
}

// settle gives the held BEGIN or END its meaning, next being the word after it,
// upper-cased, or "" for any other token.
func (p *pairer) settle(next string) {
	span, kind := p.held, p.heldKind
	p.heldKind = pairNone
	tag := ""
	if next == "TRY" || next == "CATCH" {
		tag = next
	}
	switch kind {
	case pairBegin:
		switch next {
		case "TRAN", "TRANSACTION", "DISTRIBUTED", "DIALOG", "CONVERSATION":
			p.skip(span)
			return
		}
		p.endExpression()
		p.push(pairBegin, tag, span)
	case pairEnd:
		for i := len(p.open) - 1; i >= 0; i-- {
			switch p.open[i].kind {
			case pairCase: // whatever follows is its alias
				p.closeAt(i, span)
				return
			case pairBegin:
				if next == "CONVERSATION" || (tag == "" && p.open[i].tag != "") {
					p.skip(span)
					return
				}
				// A plain END closes only the innermost block; END TRY may
				// close past a plain BEGIN the user has not finished.
				p.close(span, func(o openPair) bool { return o.kind == pairBegin && o.tag == tag }, pairNone)
				return
			}
		}
		p.skip(span)
	}
}

// endExpression drops the openers no statement boundary can sit inside: an
// unclosed parenthesis or CASE must not take a later statement's closer.
func (p *pairer) endExpression() {
	n := len(p.open)
	for n > 0 && p.open[n-1].kind != pairBegin {
		n--
	}
	p.truncate(n)
}

func (p *pairer) push(k pairKind, tag string, span editor.PairSpan) {
	p.open = append(p.open, openPair{k, tag, span})
}

// close pairs span with the innermost opener match accepts, looking no further
// out than one of kind barrier; with none, span pairs with nothing.
func (p *pairer) close(span editor.PairSpan, match func(openPair) bool, barrier pairKind) {
	for i := len(p.open) - 1; i >= 0; i-- {
		if match(p.open[i]) {
			p.closeAt(i, span)
			return
		}
		if barrier != pairNone && p.open[i].kind == barrier {
			break
		}
	}
	p.skip(span)
}

// closeAt pairs span with open[i], dropping the unclosed openers inside it.
func (p *pairer) closeAt(i int, span editor.PairSpan) {
	switch p.target {
	case span:
		p.partner, p.found, p.done = p.open[i].span, true, true
	case p.open[i].span:
		p.partner, p.found, p.done = span, true, true
	default:
		p.truncate(i + 1)
		p.open = p.open[:i]
	}
}

// truncate drops open[n:]; if target is one of them it has no partner.
func (p *pairer) truncate(n int) {
	for _, o := range p.open[n:] {
		p.skip(o.span)
	}
	p.open = p.open[:n]
}

// skip notes that span pairs with nothing, which settles it if it is target.
func (p *pairer) skip(span editor.PairSpan) {
	if span == p.target {
		p.done = true
	}
}
