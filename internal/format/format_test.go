package format

import (
	"context"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite testdata/*/*.out from the current formatters")

// TestGolden formats every testdata/<lang>/*.in in each of the language's
// styles at the default indent and compares with the matching .out — <name>.out
// for the default style, <name>.<style ID>.out for any other. Run with
// -update to regenerate the .out files, then read the diff. JSON and XML are
// gokit's formatters, with their goldens there.
func TestGolden(t *testing.T) {
	for _, l := range []Language{LangSQL} {
		dir := filepath.Join("testdata", strings.ToLower(l.String()))
		ins, _ := filepath.Glob(filepath.Join(dir, "*.in"))
		if len(ins) == 0 {
			t.Fatalf("no golden inputs in %s", dir)
		}
		for k, st := range Styles(l) {
			for _, in := range ins {
				outPath := strings.TrimSuffix(in, ".in") + ".out"
				if k > 0 {
					outPath = strings.TrimSuffix(in, ".in") + "." + st.ID + ".out"
				}
				t.Run(filepath.Base(outPath), func(t *testing.T) { golden(t, l, st.ID, in, outPath) })
			}
		}
	}
}

func golden(t *testing.T, l Language, styleID, in, outPath string) {
	src, err := os.ReadFile(in)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Format(t.Context(), l, styleID, string(src), Options{})
	if err != nil {
		t.Fatalf("Format: %v", err)
	}
	if *update {
		if err := os.WriteFile(outPath, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	again, err := Format(t.Context(), l, styleID, got, Options{})
	if err != nil || again != got {
		t.Errorf("not idempotent (err %v):\n%s", err, again)
	}
}

// esc spells a JSON \u escape as %u, so the tests' raw strings stay
// readable without Go interpreting the backslash.
func esc(s string) string { return strings.ReplaceAll(s, "%u", "\x5cu") }

func TestStyleRegistry(t *testing.T) {
	if s := Styles(LangJSON); len(s) != 1 || s[0].ID != "standard" || s[0].Name != "Standard" {
		t.Errorf("Styles(JSON) = %+v", s)
	}
	for _, id := range []string{"", "standard", "no-such-style"} {
		if st, ok := StyleByID(LangJSON, id); !ok || st.ID != "standard" {
			t.Errorf("StyleByID(JSON, %q) = %+v, %v; want the default", id, st, ok)
		}
	}
	// Styles hands out a copy: a caller can't edit the registry.
	Styles(LangJSON)[0].ID = "mutated"
	if Styles(LangJSON)[0].ID != "standard" {
		t.Error("Styles exposed the registry")
	}
	if _, ok := StyleByID(LangText, ""); ok {
		t.Error("StyleByID(Text) found a style; plain text has no formatter")
	}
	if _, err := Format(t.Context(), LangText, "", "x", Options{}); !errors.Is(err, ErrNoFormatter) {
		t.Errorf("Format(Text) err %v, want ErrNoFormatter", err)
	}
	for _, l := range []Language{LangXML, LangJSON} {
		if s := Styles(l); len(s) != 1 || s[0].ID != "standard" {
			t.Errorf("Styles(%s) = %+v", l, s)
		}
	}
	// SQL: Standard stays the default, so an empty or stale config value
	// formats as it always has.
	if s := Styles(LangSQL); len(s) != 2 || s[0].ID != "standard" || s[1].ID != "lowercase" || s[1].Name != "Lowercase" {
		t.Errorf("Styles(SQL) = %+v", s)
	}
	for id, want := range map[string]string{"": "standard", "no-such-style": "standard", "lowercase": "lowercase"} {
		if st, ok := StyleByID(LangSQL, id); !ok || st.ID != want {
			t.Errorf("StyleByID(SQL, %q) = %+v, %v; want %s", id, st, ok, want)
		}
	}
}

// The guard refuses output that differs from the input in more than
// whitespace, whatever the formatter claims.
func TestGuardRefusesChangedOutput(t *testing.T) {
	for name, fn := range map[string]func(context.Context, string, Options) (string, error){
		"drops a token":      func(context.Context, string, Options) (string, error) { return `{"a":1}`, nil },
		"edits a string":     func(context.Context, string, Options) (string, error) { return `{"a":1,"b":"x y"}`, nil },
		"reorders keys":      func(context.Context, string, Options) (string, error) { return `{"b":"xy","a":1}`, nil },
		"rewrites a number":  func(context.Context, string, Options) (string, error) { return `{"a":1.0,"b":"xy"}`, nil },
		"unescapes a string": func(context.Context, string, Options) (string, error) { return esc(`{"a":1,"b":"%u0078y"}`), nil },
	} {
		st := Style{ID: "broken", fn: plain(fn)}
		out, err := run(t.Context(), LangJSON, st, `{"a":1,"b":"xy"}`, Options{})
		if !errors.Is(err, ErrGuard) || out != "" {
			t.Errorf("%s: got %q, %v; want ErrGuard and no output", name, out, err)
		}
	}
	ok := Style{ID: "spaces", fn: plain(func(context.Context, string, Options) (string, error) { return "{ \"a\" :\n\t1 , \"b\":\"xy\" }", nil })}
	if _, err := run(t.Context(), LangJSON, ok, `{"a":1,"b":"xy"}`, Options{}); err != nil {
		t.Errorf("whitespace-only change refused: %v", err)
	}
	// Whitespace inside a string is a token, not layout.
	if err := verify(t.Context(), LangJSON, `["a b"]`, `["ab"]`); !errors.Is(err, ErrGuard) {
		t.Errorf("verify missed a space removed from a string: %v", err)
	}
	if err := verify(t.Context(), LangJSON, `["a\"b", 1]`, "[\n\"a\\\"b\",\n1]"); err != nil {
		t.Errorf("verify tripped on an escaped quote: %v", err)
	}
}

// A language with a formatter but no verify case fails closed.
func TestGuardFailsClosedWithoutACheck(t *testing.T) {
	if err := verify(t.Context(), LangText, "x", "x"); !errors.Is(err, ErrGuard) {
		t.Errorf("verify(Text) = %v, want ErrGuard: Text has no check", err)
	}
}

// JSON and XML go to gokit's formatters, which run their own guard and apply
// LineIndent themselves: run must neither indent their output a second time
// nor lose their errors, and Verify must reach their guards.
func TestJSONAndXMLAreGokits(t *testing.T) {
	for l, tc := range map[Language]struct{ src, want, bad string }{
		LangJSON: {`{"a":1}`, "  {\n      \"a\": 1\n  }", `[1,2,]`},
		LangXML:  {`<a><b/></a>`, "  <a>\n      <b/>\n  </a>", `<a>`},
	} {
		got, err := Format(t.Context(), l, "", tc.src, Options{LineIndent: "  "})
		if err != nil || got != tc.want {
			t.Errorf("Format(%s, %q) = %q, %v; want %q", l, tc.src, got, err, tc.want)
		}
		_, err = Format(t.Context(), l, "", tc.bad, Options{})
		if se, ok := errors.AsType[*SyntaxError](err); !ok || se.Lang != l.String() {
			t.Errorf("Format(%s, %q) err %v, want a *SyntaxError for %q", l, tc.bad, err, l.String())
		}
		if err := Verify(t.Context(), l, tc.src, tc.src+"x"); !errors.Is(err, ErrGuard) {
			t.Errorf("Verify(%s) of a changed document = %v, want ErrGuard", l, err)
		}
		if err := Verify(t.Context(), l, tc.src, "\n"+tc.src+"\n"); err != nil {
			t.Errorf("Verify(%s) refused a whitespace-only change: %v", l, err)
		}
	}
}
