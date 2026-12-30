package dataload

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/radix29/gokit/slicex"
	"github.com/radix29/gokit/textenc"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
)

// options.go is how a .csv or .tsv that gossms did not write is read: its
// delimiter, its encoding and whether it has a header row.

// Options is how a .csv or .tsv is written; the zero value is gossms's own way.
// A .jsonl, which only gossms writes, has none.
type Options struct {
	// Delimiter separates the fields, 0 for the format's own.
	Delimiter rune
	// Encoding is one of Encodings' names; "" goes by the file's byte order
	// mark, and is UTF-8 without one.
	Encoding string
	// NoHeader reads the first row as data: the columns are column1, column2...
	NoHeader bool
}

// Encoding is a character encoding a file may be in.
type Encoding struct {
	Name  string // as --encoding and Options.Encoding take it
	About string // what it is for

	enc encoding.Encoding // nil for UTF-8
}

const (
	// UTF8 is Options.Encoding for UTF-8 whatever the file starts with.
	UTF8            = "utf-8"
	encodingUTF16LE = "utf-16le"
	encodingUTF16BE = "utf-16be"
)

// Encodings are the encodings read, UTF-8 first.
var Encodings = []Encoding{
	{UTF8, "Unicode", nil},
	{encodingUTF16LE, "Unicode, Windows", unicode.UTF16(unicode.LittleEndian, unicode.UseBOM)},
	{encodingUTF16BE, "Unicode, big-endian", unicode.UTF16(unicode.BigEndian, unicode.UseBOM)},
	{"windows-1252", "Western European", charmap.Windows1252},
	{"windows-1250", "Central European", charmap.Windows1250},
	{"windows-1251", "Cyrillic", charmap.Windows1251},
	{"windows-1253", "Greek", charmap.Windows1253},
	{"windows-1254", "Turkish", charmap.Windows1254},
	{"windows-1255", "Hebrew", charmap.Windows1255},
	{"windows-1256", "Arabic", charmap.Windows1256},
	{"windows-1257", "Baltic", charmap.Windows1257},
	{"windows-1258", "Vietnamese", charmap.Windows1258},
	{"windows-874", "Thai", charmap.Windows874},
	{"iso-8859-1", "Latin 1, Western European", charmap.ISO8859_1},
	{"iso-8859-2", "Latin 2, Central European", charmap.ISO8859_2},
	{"iso-8859-5", "Cyrillic", charmap.ISO8859_5},
	{"iso-8859-7", "Greek", charmap.ISO8859_7},
	{"iso-8859-9", "Latin 5, Turkish", charmap.ISO8859_9},
	{"iso-8859-15", "Latin 9, Western European with the euro", charmap.ISO8859_15},
	{"koi8-r", "Russian", charmap.KOI8R},
	{"ibm437", "DOS, US", charmap.CodePage437},
	{"ibm850", "DOS, Western European", charmap.CodePage850},
	{"ibm852", "DOS, Central European", charmap.CodePage852},
	{"ibm866", "DOS, Cyrillic", charmap.CodePage866},
}

// EncodingNames are Encodings' names.
func EncodingNames() []string {
	return slicex.Map(Encodings, func(e Encoding) string { return e.Name })
}

// EncodingByName is the encoding called name.
func EncodingByName(name string) (Encoding, bool) {
	i := slices.IndexFunc(Encodings, func(e Encoding) bool { return e.Name == name })
	if i < 0 {
		return Encoding{}, false
	}
	return Encodings[i], true
}

// ErrEncoding is under a *FileError for text that is not in the encoding the
// file was read as.
var ErrEncoding = errors.New("the file is in another encoding")

// decoded is r as UTF-8 without its byte order mark, and the name of the
// encoding it was read as: name, or for "" the mark's. Bytes that are not in
// the encoding come through for checkText to refuse.
func decoded(r io.Reader, name string) (io.Reader, string, error) {
	if name == "" {
		br := bufio.NewReader(r)
		r, name = br, UTF8
		mark, _ := br.Peek(2)
		switch string(mark) {
		case textenc.BOMUTF16LE:
			name = encodingUTF16LE
		case textenc.BOMUTF16BE:
			name = encodingUTF16BE
		}
	}
	e, ok := EncodingByName(name)
	switch {
	case !ok:
		return nil, "", fmt.Errorf("unknown encoding %q", name)
	case e.enc == nil:
		return textenc.SkipUTF8BOM(r), name, nil
	}
	return e.enc.NewDecoder().Reader(r), name, nil
}

// checkText refuses text that did not decode from encoding: a decoder writes
// U+FFFD for what it cannot read, and UTF-8 is passed through as it is.
func checkText(s, encoding string) error {
	if encoding == UTF8 && !utf8.ValidString(s) || encoding != UTF8 && strings.ContainsRune(s, utf8.RuneError) {
		return encodingError(encoding)
	}
	return nil
}

// ParseDelimiter reads a delimiter as typed: one ASCII character, or tab or \t
// for a tab.
func ParseDelimiter(s string) (rune, error) {
	if s == "tab" || s == `\t` {
		return '\t', nil
	}
	if len(s) != 1 || s[0] >= utf8.RuneSelf || strings.Contains("\"\r\n\x00", s) {
		return 0, fmt.Errorf("%q is not a delimiter: give one ASCII character other than a quote or a line break, or tab", s)
	}
	return rune(s[0]), nil
}

func encodingError(encoding string) error {
	return fmt.Errorf("text that is not valid %s: %w", encoding, ErrEncoding)
}
