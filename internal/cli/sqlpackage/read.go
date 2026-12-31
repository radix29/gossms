package sqlpackage

import (
	"bytes"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/radix29/gokit/slicex"
	"github.com/radix29/gokit/textenc"
	"github.com/radix29/gossms/internal/cli/args"
	"github.com/radix29/gossms/internal/cli/output"
)

// Env is what Read reads from the outside world.
type Env struct {
	Stdin    io.Reader                    // /SourcePasswordStdin, /TargetPasswordStdin
	Getenv   func(string) string          // /SourcePasswordEnv, /TargetPasswordEnv
	ReadFile func(string) ([]byte, error) // @file
}

// Request is a command line that has been read.
type Request struct {
	Action        Action // 0 only with Help or Version, or an error
	Help, Version bool

	// Properties and Variables are in the order given, names of properties in the
	// spelling of the table.
	Properties, Variables []Setting

	// SourcePassword and TargetPassword are the passwords, wherever they came from.
	SourcePassword, TargetPassword string

	// Secrets is the parameters that had a secret written out, for the warning
	// that is due.
	Secrets  []string
	Warnings []string

	values map[string]string // the other parameters, by name
	seen   []string          // their names, in the order given
}

// Setting is a /p: or /v:.
type Setting struct{ Name, Value string }

// Value is a parameter's value: True or False for a switch, empty when it was not
// given.
func (r *Request) Value(name string) string { return r.values[name] }

// Is reports whether a switch is on.
func (r *Request) Is(name string) bool { return r.values[name] == "True" }

// Format is /OutputFormat. It is known also when the command line has an error
// elsewhere, so that the error can be given in it.
func (r *Request) Format() output.Format {
	if r.values[paramOutputFormat] == string(output.FormatJSON) {
		return output.FormatJSON
	}
	return output.FormatText
}

// Quiet is /Quiet.
func (r *Request) Quiet() bool { return r.Is(paramQuiet) }

// Diagnostics is /Diagnostics.
func (r *Request) Diagnostics() bool { return r.Is(paramDiagnostics) }

func usage(hint, format string, a ...any) error {
	return output.NewError(output.CodeUsageError, fmt.Sprintf(format, a...), hint)
}

const helpHint = "Run `gossms sqlpackage /?` for help."

// Read reads the words after "gossms sqlpackage". The Request is never nil. An
// error is an *output.Error, and has no value of a secret parameter in it, nor
// the rest of one that was cut at a space.
func Read(argv []string, env Env) (*Request, error) {
	r := &Request{values: map[string]string{}}
	words, err := expand(argv, env.ReadFile, nil)
	r.scan(words)
	if err != nil || r.Help || r.Version {
		if r.Help || r.Version {
			err = nil
		}
		return r, err
	}
	if len(words) == 0 {
		r.Help = true
		return r, nil
	}
	for i, w := range words {
		if err := r.parameter(words, i, w); err != nil {
			return r, err
		}
	}
	if r.Action == 0 {
		return r, usage(helpHint, "no /Action: given; it is one of %s", strings.Join(actionNames(false), ", "))
	}
	if err := r.check(); err != nil {
		return r, err
	}
	for _, side := range []struct {
		name     string
		password *string
	}{{"Source", &r.SourcePassword}, {"Target", &r.TargetPassword}} {
		if err := r.password(side.name, env, side.password); err != nil {
			return r, err
		}
	}
	return r, nil
}

// --- Words ------------------------------------------------------------------

// split takes a word apart: /Name:value, -Name:value, --Name:value, or without a
// value. ok is false when it does not start as a parameter does.
//
// The dashes are there because Git Bash on Windows takes a word with a slash for a
// path and rewrites it.
func split(word string) (name, value string, hasValue, ok bool) {
	for _, prefix := range []string{"/", "--", "-"} {
		if rest, found := strings.CutPrefix(word, prefix); found {
			name, value, hasValue = strings.Cut(rest, ":")
			return name, value, hasValue, true
		}
	}
	return "", "", false, false
}

// scan takes from the words what matters whatever else is wrong: a request for
// help or the version, with the action it is about, and the format of an error.
func (r *Request) scan(words []string) {
	for _, w := range words {
		name, value, hasValue, ok := split(w)
		if !ok {
			continue
		}
		switch strings.ToLower(name) {
		case "?", "h", "help":
			r.Help = r.Help || !hasValue || strings.EqualFold(value, "True")
			continue
		case "version":
			r.Version = r.Version || !hasValue || strings.EqualFold(value, "True")
			continue
		}
		if p := findParameter(name); p != nil && (p.name == paramAction || p.name == paramOutputFormat) {
			if v, ok := p.kind.parse(value, p.values); ok && p.name == paramAction {
				r.Action = actionOf(v)
			} else if ok {
				r.values[p.name] = v
			}
		}
	}
	if !r.Help { // the rest is read again, and checked
		r.Action = 0
	}
}

func actionOf(name string) Action {
	return actions[slices.IndexFunc(actionNames(false), func(n string) bool { return n == name })].action
}

func (r *Request) parameter(words []string, i int, word string) error {
	name, value, hasValue, ok := split(word)
	var before *parameter
	if i > 0 {
		n, _, _, _ := split(words[i-1])
		before = findParameter(n)
	}
	if !ok || before != nil && before.secret && findParameter(name) == nil {
		// It is most often the rest of a value with a space, a password's too.
		where := fmt.Sprintf("in place %d", i+1)
		if before != nil {
			where = "after /" + before.name
		}
		return usage("Write parameters as /Name:value, and put a value that has spaces in quotes.",
			"the text %s is not a parameter", where)
	}
	p := findParameter(name)
	if p == nil && !hasValue && name != "" {
		// /Quiet+ and /Quiet-
		last := len(name) - 1
		if q := findParameter(name[:last]); q != nil && q.kind == boolean && strings.Contains("+-", name[last:]) {
			p, hasValue = q, true
			value = map[byte]string{'+': "True", '-': "False"}[name[last]]
		}
	}
	if p == nil {
		return unknownParameter(name)
	}
	if !hasValue && p.kind == boolean {
		value, hasValue = "True", true
	}
	if !hasValue || value == "" {
		return usage(helpHint, "/%s needs a value: /%s:value", p.name, p.name)
	}
	if p.repeat {
		return r.setting(p.name, value)
	}
	if slices.Contains(r.seen, p.name) || p.name == paramAction && r.Action != 0 {
		return usage("", "/%s is given twice", p.name)
	}
	v, ok := p.kind.parse(value, p.values)
	if !ok {
		hint := "It is " + p.kind.want(p.values) + "."
		return usage(hint, "/%s:%s is not a valid value", p.name, value)
	}
	if p.name == paramAction {
		r.Action = actionOf(v)
		return nil
	}
	if p.secret && (!strings.HasSuffix(p.name, "ConnectionString") || hasPassword.MatchString(v)) {
		r.Secrets = append(r.Secrets, p.name)
	}
	r.values[p.name] = v
	r.seen = append(r.seen, p.name)
	return nil
}

var hasPassword = regexp.MustCompile(`(?i)(^|;)\s*(password|pwd)\s*=`)

func unknownParameter(name string) error {
	// Only the name, and of that only what cannot be a value.
	name, _, wrongSign := strings.Cut(name, "=")
	if name == "" {
		return usage(helpHint, "a parameter without a name")
	}
	hint := helpHint
	names := slicex.Map(parameters, func(p parameter) string { return p.name })
	switch s := args.Suggest(name, names); {
	case wrongSign:
		hint = "Write /Name:value, with a colon."
	case strings.EqualFold(name, "o") || strings.EqualFold(name, "output"):
		hint = "The options of the other commands are not read here. Write /OutputFormat:json."
	case s != "":
		hint = fmt.Sprintf("Did you mean /%s?", s)
	}
	return usage(hint, "unknown parameter /%s", name)
}

// setting is one /p: or /v:.
func (r *Request) setting(param, text string) error {
	name, value, ok := strings.Cut(text, "=")
	if !ok || name == "" || value == "" {
		return usage("", "/%s:%s needs a name and a value: /%s:Name=Value", param, name, param)
	}
	s := Setting{name, value}
	if param == paramProperties {
		r.Properties = append(r.Properties, s)
		return nil
	}
	if slices.ContainsFunc(r.Variables, func(v Setting) bool { return strings.EqualFold(v.Name, name) }) {
		// As Microsoft's tool, which says nothing.
		r.Warnings = append(r.Warnings, fmt.Sprintf("The variable %s is given more than once; the first value is used.", name))
		return nil
	}
	r.Variables = append(r.Variables, s)
	return nil
}

// --- Rules ------------------------------------------------------------------

func (r *Request) check() error {
	for _, name := range r.seen {
		p := findParameter(name)
		if err := r.takes(p); err != nil {
			return err
		}
		switch {
		case p.support == ignored:
			r.Warnings = append(r.Warnings, fmt.Sprintf("/%s has no effect here.", p.name))
		case p.support != supported && !(p.kind == boolean && r.values[name] == "False"):
			return usage("", "/%s is not supported%s", p.name, p.support.yet())
		}
	}
	if len(r.Properties) > 0 {
		if err := r.takes(findParameter(paramProperties)); err != nil {
			return err
		}
	}
	if len(r.Variables) > 0 {
		if err := r.takes(findParameter(paramVariables)); err != nil {
			return err
		}
	}
	if err := r.checkProperties(); err != nil {
		return err
	}
	if err := r.checkSides(); err != nil {
		return err
	}
	if r.Action == Inspect && r.values[paramSourceFile] == "" {
		return usage(helpHint, "the Inspect action needs /SourceFile:")
	}
	return nil
}

func (r *Request) takes(p *parameter) error {
	if p.actions&r.Action != 0 {
		return nil
	}
	return usage(fmt.Sprintf("Run `gossms sqlpackage /Action:%s /?` for its parameters.", r.Action),
		"the %s action does not take /%s", r.Action, p.name)
}

func (s support) yet() string {
	if s == later {
		return " yet"
	}
	return ""
}

func (r *Request) checkProperties() error {
	seen := map[string]bool{}
	for i, s := range r.Properties {
		p := findProperty(r.Action, s.Name)
		if p == nil {
			var names []string
			for _, p := range properties {
				if p.actions&r.Action != 0 {
					names = append(names, p.name)
				}
			}
			hint := ""
			if s := args.Suggest(s.Name, names); s != "" {
				hint = fmt.Sprintf("Did you mean /p:%s=?", s)
			}
			return usage(hint, "the %s action has no property %s", r.Action, s.Name)
		}
		if seen[p.name] && !p.repeat {
			return usage("", "/p:%s is given twice", p.name)
		}
		seen[p.name] = true
		v, ok := p.kind.parse(s.Value, p.values)
		if !ok {
			return usage("It is "+p.kind.want(p.values)+".", "/p:%s=%s is not a valid value", p.name, s.Value)
		}
		switch {
		case p.support == ignored:
			r.Warnings = append(r.Warnings, fmt.Sprintf("/p:%s has no effect here.", p.name))
		case p.support != supported && p.def == "":
			return usage("", "/p:%s is not supported%s", p.name, p.support.yet())
		case p.support != supported && v != p.def:
			return usage(fmt.Sprintf("Leave it out, or write /p:%s=%s.", p.name, p.def),
				"/p:%s=%s is not supported%s", p.name, v, p.support.yet())
		}
		r.Properties[i] = Setting{p.name, v}
	}
	return nil
}

// checkSides refuses two answers to what the source or the target is.
func (r *Request) checkSides() error {
	for _, side := range []string{"Source", "Target"} {
		file, conn := side+"File", side+"ConnectionString"
		for _, name := range r.seen {
			if !strings.HasPrefix(name, side) || name == file || name == conn {
				continue
			}
			// With a file as its target, Script still takes the name of the
			// database the script is for.
			if r.values[file] != "" && !r.writesTo(file) && name != "TargetDatabaseName" {
				return usage("The "+strings.ToLower(side)+" is a file or a database.", "/%s and /%s are both given", file, name)
			}
			if r.values[conn] != "" {
				return usage("A connection string says all of it.", "/%s and /%s are both given", conn, name)
			}
		}
		if r.values[file] != "" && r.values[conn] != "" && !r.writesTo(file) {
			return usage("The "+strings.ToLower(side)+" is a file or a database.", "/%s and /%s are both given", file, conn)
		}
	}
	return nil
}

// writesTo reports whether a file is the output rather than a side to read.
func (r *Request) writesTo(file string) bool {
	return file == paramTargetFile && r.Action&(Extract|Export) != 0
}

func (r *Request) password(side string, env Env, to *string) error {
	written, variable := r.values[side+"Password"], r.values[side+"PasswordEnv"]
	stdin := r.Is(side + "PasswordStdin")
	n := 0
	for _, given := range []bool{written != "", variable != "", stdin} {
		if given {
			n++
		}
	}
	if n > 1 {
		return usage("Give one of them.", "the %s password is given in more than one way", strings.ToLower(side))
	}
	if r.Is("SourcePasswordStdin") && r.Is("TargetPasswordStdin") {
		return usage("Give one of them with /SourcePasswordEnv: or /TargetPasswordEnv:.",
			"the source and the target password cannot both come from stdin")
	}
	refuse := func(format string, a ...any) error {
		return output.NewError(output.CodeAuthFailed, fmt.Sprintf(format, a...), "")
	}
	switch {
	case variable != "":
		if env.Getenv != nil {
			*to = env.Getenv(variable)
		}
		if *to == "" {
			return refuse("/%sPasswordEnv:%s: the variable is not set or empty", side, variable)
		}
	case stdin:
		if env.Stdin == nil {
			return refuse("/%sPasswordStdin: no stdin", side)
		}
		b, err := io.ReadAll(io.LimitReader(env.Stdin, 64<<10))
		if err != nil {
			return refuse("/%sPasswordStdin: %v", side, err)
		}
		// One line, as --password-stdin reads (internal/cli/connect).
		b, _, _ = bytes.Cut(b, []byte("\n"))
		if *to = string(bytes.TrimSuffix(b, []byte("\r"))); *to == "" {
			return refuse("/%sPasswordStdin: stdin held no password", side)
		}
	default:
		*to = written
	}
	return nil
}

// AuditArgs is the command line for the audit log: no secret, and of properties
// and variables only the names.
func (r *Request) AuditArgs() []string {
	out := []string{"/" + paramAction + ":" + r.Action.String()}
	for _, name := range r.seen {
		v := r.values[name]
		if findParameter(name).secret {
			v = "***"
		}
		out = append(out, "/"+name+":"+v)
	}
	for _, s := range r.Properties {
		out = append(out, "/p:"+s.Name)
	}
	for _, s := range r.Variables {
		out = append(out, "/v:"+s.Name)
	}
	return out
}

func isInteger(s string) bool {
	_, err := strconv.ParseInt(s, 10, 32)
	return err == nil
}

// --- Response files ---------------------------------------------------------

// expand puts the words of a response file in the place of @file, or /@file as
// Microsoft's help has it. Files can name others, as with Microsoft's; open is
// the ones being read. The words so far are there also with an error. Empty words
// are left out.
func expand(argv []string, readFile func(string) ([]byte, error), open []string) ([]string, error) {
	var out []string
	for _, w := range argv {
		file, ok := strings.CutPrefix(strings.TrimLeft(w, "/-"), "@")
		if !ok {
			if w != "" {
				out = append(out, w)
			}
			continue
		}
		fail := func(hint, format string, a ...any) ([]string, error) {
			return out, usage(hint, "response file %s: %s", file, fmt.Sprintf(format, a...))
		}
		if file == "" {
			return out, usage("", "@ needs the name of a file")
		}
		if slices.Contains(open, file) {
			return fail("", "it names itself")
		}
		if readFile == nil {
			return fail("", "not available here")
		}
		b, err := readFile(file)
		if err != nil {
			return fail("", "%v", err)
		}
		text, _, lossy := textenc.Decode(b)
		if lossy {
			return fail("Save the file as UTF-8, or UTF-16/UTF-32 with a byte-order mark.", "its text cannot be decoded")
		}
		words, ok := fileWords(text)
		if !ok {
			return fail("", `a " has no end`)
		}
		words, err = expand(words, readFile, append(slices.Clone(open), file))
		out = append(out, words...)
		if err != nil {
			return out, err
		}
	}
	return out, nil
}

// fileWords cuts the text of a response file into words, as Microsoft's tool was
// seen to: at white space, but for that in double quotes, which are dropped. A
// backslash is only a backslash. A # that starts a word starts a comment, to the
// end of the line. ok is false when a quote has no end.
func fileWords(text string) (words []string, ok bool) {
	var b strings.Builder
	word, quoted, comment := false, false, false
	for _, c := range text {
		switch {
		case comment:
			comment = c != '\n'
		case c == '"':
			quoted, word = !quoted, true
		case quoted:
			b.WriteRune(c)
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			if word {
				words = append(words, b.String())
				b.Reset()
				word = false
			}
		case c == '#' && !word:
			comment = true
		default:
			b.WriteRune(c)
			word = true
		}
	}
	if word {
		words = append(words, b.String())
	}
	return words, !quoted
}
