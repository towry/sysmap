package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/towry/sysmap/internal/smap"
)

var version = "dev" // set with -ldflags "-X main.version=..."; go install builds report the module version

const usage = `sysmap: a system map an agent can maintain and a person can browse.

  sysmap outline [file] [-d N] [--no-convergence] [--full] [id]   tree of the system (default depth 2), or of one node
  sysmap show <id...|flow> [file] [--full]     zoom into node(s), or print a flow's steps
  sysmap show --planned [file] [--full]        zoom into every planned (+, ~ or -) node in one shot
  sysmap find <query> [file] [--full]          search ids, titles, descriptions, details and @ refs
  sysmap find --caveats [file] [--full]        list node, edge and flow caveats
  sysmap vocab [context|context.term] [file] [--find query] [--context id]
               [--part core|examples|aliases|refs|nodes] [--page N] [--json] [--full]
  sysmap check [file] [--refs] [--strict] [--json] [--full]  validate rules and references
  sysmap check [file] --touched files [--coverage]  check planned ownership or CI coverage
  sysmap impact [id...] [file] [--json] [--full]  inspect planned changes or an in-memory what-if
  sysmap accept [file]                validate and apply shipped node/edge plans
  sysmap build [file] [-o out.html]   write one shareable HTML file
  sysmap serve [file] [-addr host:port]  show in the browser and follow edits
  sysmap json [file]                  the model as JSON
  sysmap spec [section] [--full]      the file format, in sections; --full prints all
  sysmap guide [--full]               the versioned agent workflow
  sysmap version

file ends in .smap or contains a /; any other word is a node id (for find, the query).
A node id is local to its file and may not contain a dot; a mounted node is addressed as
<mount>.<id>, and a bind target may be dotted. file defaults to $SYSMAP_FILE, system.smap,
then .sysmap/system.smap. Use ./path for an ambiguous extensionless impact filename.
For vocab, context.term takes priority; use ./name.smap for an ambiguous map filename.
--refs resolves @ path[:line] (format 2 also supports @ path#Symbol) from the nearest ancestor of the
map file that contains .git, or from the map file's own directory. --touched <files> on
check warns when a changed code file is not covered by a planned owner. --coverage
checks ownership without plan marks; --strict fails on warnings; --json prints one report.
--tasks <file> joins a Markdown checklist for serve, build, json, check, show and impact;
it is never read without the flag and never changes the .smap.
Human-readable output stops at 3600 characters with a notice; add --full to print all,
or narrow the query (outline <id>, show <id>). A selected 'sysmap spec <section>'
prints whole; check --refs starts with resolved #Symbol anchors. Map/check/impact JSON is complete.
vocab text and JSON use atomic pages of at most 10 items and 1000 characters; --full
only removes the capacity limit for the same core/page, never expands optional parts.
`

// outputLimit is how much human-readable output a command prints before it stops
// and points at --full. Agents read these commands, so an accidental full-map
// dump must not consume their context; 3600 fits normal bounded nodes in one call.
const outputLimit = 3600

// allowedFlags is the single source of truth for which flags each command
// accepts. Every flag is registered on the FlagSet so parsing keeps normal flag
// semantics (values and "--"); -h and the misplaced-flag error filter this table.
var commandOrder = []string{"outline", "show", "find", "vocab", "check", "impact", "accept", "build", "serve", "json", "spec", "guide", "version"}

var allowedFlags = map[string][]string{
	"outline": {"d", "no-convergence", "full"},
	"show":    {"planned", "tasks", "full"},
	"find":    {"caveats", "full"},
	"vocab":   {"find", "context", "part", "page", "json", "full"},
	"check":   {"refs", "touched", "tasks", "json", "strict", "coverage", "full"},
	"impact":  {"json", "tasks", "full"},
	"accept":  {},
	"build":   {"o", "tasks"},
	"serve":   {"addr", "tasks"},
	"json":    {"tasks"},
	"spec":    {"full"},
	"guide":   {"full"},
	"version": {},
}

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	smap.SetProgramVersion(version)
	if len(args) == 0 || isHelpArg(args[0]) || args[0] == "help" {
		fmt.Print(usage)
		return 0
	}
	cmd, rest := args[0], args[1:]
	if cmd == "-v" || cmd == "--version" {
		cmd = "version"
	}

	switch cmd {
	case "outline", "show", "find", "vocab", "check", "impact", "accept", "build", "serve", "json", "spec", "guide", "version":
	default:
		return fail("unknown command %q\n\n%s", cmd, usage)
	}

	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.Usage = func() {} // -h prints through printCommandHelp; parse errors stay one line
	depth, noConvergence := 2, false
	fs.IntVar(&depth, "d", 2, "outline depth")
	fs.BoolVar(&noConvergence, "no-convergence", false, "omit the outline convergence section")
	out, addr, tasks := "sysmap.html", "127.0.0.1:4317", ""
	fs.StringVar(&out, "o", "sysmap.html", "output file")
	fs.StringVar(&addr, "addr", "127.0.0.1:4317", "listen address")
	asJSON, strict, coverage, refs, caveats, planned, full := false, false, false, false, false, false, false
	fs.BoolVar(&asJSON, "json", false, "machine-readable output")
	fs.BoolVar(&strict, "strict", false, "fail check on warnings as well as errors")
	fs.BoolVar(&coverage, "coverage", false, "check touched file coverage without requiring plan markers")
	fs.BoolVar(&refs, "refs", false, "verify @ path[:line] references")
	fs.BoolVar(&caveats, "caveats", false, "list nodes with unverified: or open: caveats")
	fs.BoolVar(&planned, "planned", false, "show all planned (+ and ~) nodes")
	fs.StringVar(&tasks, "tasks", "", "tasks checklist file")
	fs.BoolVar(&full, "full", false, "print all output instead of stopping at 3600 characters")
	vocabFind, context, part, page := "", "", "core", 1
	fs.StringVar(&vocabFind, "find", "", "search vocabulary")
	fs.StringVar(&context, "context", "", "restrict vocabulary search to a context")
	fs.StringVar(&part, "part", "core", "vocabulary content selection")
	fs.IntVar(&page, "page", 1, "vocabulary page")
	var touched stringListFlag
	fs.Var(&touched, "touched", "touched code files (comma- or whitespace-separated)")
	positional, err := parseInterleaved(fs, rest)
	if err == flag.ErrHelp {
		printCommandHelp(os.Stdout, cmd, fs)
		return 0
	}
	if err != nil {
		return 2
	}
	var flagError string
	fs.Visit(func(f *flag.Flag) {
		if flagError != "" || containsFlag(allowedFlags[cmd], f.Name) {
			return
		}
		flagError = fmt.Sprintf("--%s is only supported by %s", f.Name, strings.Join(commandsWithFlag(f.Name), ", "))
	})
	if flagError != "" {
		code := fail("%s", flagError)
		if cmd == "vocab" {
			return 2
		}
		return code
	}
	if coverage && len(touched) == 0 {
		return fail("--coverage requires --touched")
	}
	if cmd == "spec" || cmd == "guide" || cmd == "version" {
		return runDocCommand(cmd, positional, full)
	}

	// show takes one or more ids (or --planned); outline takes an optional id last. Anything
	// that looks like a file (has a path separator or the .smap suffix) is the file, except on
	// find where a path query like app/orders/checkout.ex is a search word unless it ends in .smap.
	var file, id string
	var ids, words []string
	for _, p := range positional {
		isMapArg := strings.HasSuffix(p, ".smap") || strings.Contains(p, "/")
		if cmd == "vocab" && regexp.MustCompile(`^[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$`).MatchString(p) {
			isMapArg = false // sales.smap is a term; use ./sales.smap for a map.
		}
		if cmd == "find" && !caveats {
			isMapArg = file == "" && strings.HasSuffix(p, ".smap") && len(positional) > 1
		}
		switch {
		case isMapArg && file == "":
			file = p
		case cmd == "find":
			words = append(words, p)
		case (cmd == "show" || cmd == "impact") && !isMapArg:
			ids = append(ids, p)
		case id == "" && !isMapArg:
			id = p
		default:
			code := fail("unexpected argument %q", p)
			if cmd == "vocab" {
				return 2
			}
			return code
		}
	}
	query := strings.Join(words, " ")
	if cmd == "find" {
		if caveats {
			if query != "" {
				return fail("find --caveats takes no search word")
			}
		} else if query == "" {
			return fail("find needs a search word")
		}
	} else if cmd == "show" && planned && len(ids) > 0 {
		return fail("show --planned takes no node id")
	} else if cmd != "show" && cmd != "outline" && cmd != "impact" && cmd != "vocab" && id != "" {
		if file != "" {
			return fail("unexpected argument %q", id)
		}
		file, id = id, ""
	}
	if cmd == "vocab" {
		invalid := page < 1 || (vocabFind != "" && id != "") || (context != "" && vocabFind == "")
		switch part {
		case "core", "examples", "aliases", "refs", "nodes":
		default:
			invalid = true
		}
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "find" && strings.TrimSpace(vocabFind) == "" {
				invalid = true
			}
			if f.Name == "part" && !strings.Contains(id, ".") {
				invalid = true
			}
			if f.Name == "context" && context == "" {
				invalid = true
			}
			if f.Name == "page" && strings.Contains(id, ".") && part == "core" {
				invalid = true
			}
		})
		if invalid {
			fmt.Fprintln(os.Stderr, "sysmap: invalid vocab selector/flags; use vocab --help")
			return 2
		}
	}
	path, err := smap.Resolve(file)
	if err != nil {
		if cmd == "check" && asJSON {
			return printCheckReport(nil, []smap.Diag{{File: file, Level: "error", Msg: err.Error()}}, nil, strict)
		}
		return fail("%v", err)
	}

	switch cmd {
	case "accept":
		_, m, diags, err := smap.Load(path)
		if err != nil {
			return fail("%v", err)
		}
		diags = append(diags, m.CheckAccept()...)
		printDiagnostics(path, false, diags)
		if smap.HasErrors(diags) {
			return 1
		}
		n, written, err := smap.AcceptFiles(m.Files)
		if err != nil {
			return fail("%v", err)
		}
		if len(written) == 1 {
			fmt.Printf("removed %d marker(s) in %s\n", n, written[0])
		} else {
			fmt.Printf("removed %d marker(s) in %d files\n", n, len(written))
		}
		return 0
	case "serve":
		if err := smap.Serve(path, tasks, addr); err != nil {
			return fail("%v", err)
		}
		return 0
	}

	src, m, diags, err := smap.Load(path)
	if err != nil {
		if cmd == "check" && asJSON {
			return printCheckReport(nil, []smap.Diag{{File: path, Level: "error", Msg: err.Error()}}, nil, strict)
		}
		return fail("%v", err)
	}
	resolvedRefs := []smap.ResolvedRef{}
	if cmd == "check" && refs {
		refDiags, resolved := m.CheckReferences()
		diags = append(diags, refDiags...)
		resolvedRefs = resolved
	}
	if cmd == "check" && len(touched) > 0 {
		if coverage {
			diags = append(diags, m.CheckCoverage(touched)...)
		} else {
			diags = append(diags, m.CheckTouched(touched)...)
		}
	}
	var overlay *smap.TaskOverlay
	var ownTasks map[string][]smap.Task
	if tasks != "" {
		taskSrc, list, taskDiags, err := smap.LoadTasks(tasks)
		if err != nil {
			if cmd == "check" && asJSON {
				diags = append(diags, smap.Diag{File: tasks, Level: "error", Msg: fmt.Sprintf("cannot read tasks: %v", err)})
				return printCheckReport(m, diags, resolvedRefs, strict)
			}
			return fail("cannot read tasks %s: %v", tasks, err)
		}
		overlay = &smap.TaskOverlay{Source: taskSrc, Tasks: list}
		ownTasks = m.OwnTasks(list)
		diags = append(diags, taskDiags...)
		if cmd == "check" {
			diags = append(diags, m.CheckTasks(list, tasks)...)
		}
	}
	if cmd == "check" && asJSON {
		return printCheckReport(m, diags, resolvedRefs, strict)
	}
	printDiagnostics(path, cmd == "check", diags)
	if smap.HasErrors(diags) {
		return 1
	}

	switch cmd {
	case "vocab":
		result := m.Vocab(smap.VocabQuery{Selector: id, Find: vocabFind, Context: context, Part: part, Page: page, JSON: asJSON, Full: full, MapPath: path})
		if result.Error != "" {
			fmt.Fprintln(os.Stderr, "sysmap: "+result.Error)
		}
		fmt.Print(result.Output)
		return result.Code
	case "check":
		var report strings.Builder
		for _, r := range resolvedRefs {
			fmt.Fprintf(&report, "%s:%d: %s resolved to %s:%v\n", r.File, r.Line, r.Ref, r.Path, r.Lines)
		}
		fmt.Fprintf(&report, "ok: %d nodes, %d edges, %d flows\n", len(m.Nodes), len(m.Edges), len(m.Flows))
		report.WriteString(m.VersionText())
		// Refs come first so the cap always shows the lines --refs asked for.
		writeOutput(os.Stdout, report.String(), full)
		if strict && len(diags) > 0 {
			return 1
		}
	case "outline":
		text, err := m.OutlineWithOptions(id, depth, smap.OutlineOptions{Convergence: !noConvergence})
		if err != nil {
			return fail("%v", err)
		}
		writeOutput(os.Stdout, text, full)
	case "show":
		if planned {
			writeOutput(os.Stdout, m.ShowPlanned(ownTasks), full)
			return 0
		}
		if len(ids) == 0 {
			return fail("show needs a node or flow id (or --planned)")
		}
		var blocks []string
		for _, one := range ids {
			text, err := m.ShowWithTasks(one, ownTasks)
			if err != nil {
				return fail("%v", err)
			}
			blocks = append(blocks, strings.TrimRight(text, "\n"))
		}
		writeOutput(os.Stdout, strings.Join(blocks, "\n\n")+"\n", full)
	case "find":
		if caveats {
			writeOutput(os.Stdout, m.FindCaveats(), full)
		} else {
			result := m.FindOutput(query, full)
			if result == "" {
				fmt.Fprintf(os.Stderr, "no match for %q\n", query)
			}
			writeOutput(os.Stdout, result, full)
		}
	case "impact":
		for _, id := range ids {
			if err := m.WhatIf(id); err != nil {
				return fail("%v", err)
			}
		}
		imp := m.Impact()
		if asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			if err := enc.Encode(imp); err != nil {
				return fail("%v", err)
			}
			return 0
		}
		writeOutput(os.Stdout, imp.TextWithTasks(ownTasks), full)
	case "json":
		fmt.Println(string(m.JSONWithTasks(src, overlay, diags)))
	case "build":
		if err := os.WriteFile(out, m.HTMLWithTasks(src, overlay, diags, false), 0o644); err != nil {
			return fail("%v", err)
		}
		fmt.Printf("wrote %s\n", out)
	}
	return 0
}

// writeOutput prints text, stopping at outputLimit characters unless full is set.
// The notice names the flag and the alternative so a reader does not have to
// guess how to see the rest.
func writeOutput(w io.Writer, text string, full bool) {
	total := utf8.RuneCountInString(text)
	if full || total <= outputLimit {
		io.WriteString(w, text)
		return
	}
	cutAt, count := len(text), 0
	for i := range text {
		if count == outputLimit {
			cutAt = i
			break
		}
		count++
	}
	cut := text[:cutAt]
	if i := strings.LastIndexByte(cut, '\n'); i >= 0 && utf8.RuneCountInString(cut[:i]) >= outputLimit/2 {
		cut = cut[:i]
	}
	fmt.Fprintf(w, "%s\n[sysmap: output truncated to %d of %d characters; add --full to print all, or run the command in a subagent]\n",
		cut, utf8.RuneCountInString(cut), total)
}

func runDocCommand(cmd string, args []string, full bool) int {
	switch cmd {
	case "version":
		if len(args) > 0 {
			return fail("unexpected argument %q", args[0])
		}
		fmt.Println(smap.ProgramVersion)
		return 0
	case "guide":
		if len(args) > 0 {
			return fail("unexpected argument %q", args[0])
		}
		writeOutput(os.Stdout, smap.Guide, full)
		return 0
	default: // spec
		return runSpec(args, full)
	}
}

func runSpec(args []string, full bool) int {
	if len(args) == 0 {
		if full {
			fmt.Print(smap.Spec)
		} else {
			fmt.Print(smap.SpecIndex)
		}
		return 0
	}
	if len(args) > 1 {
		return fail("unexpected argument %q", args[1])
	}
	body, err := smap.SpecSectionBody(args[0])
	if err != nil {
		return fail("%v", err)
	}
	// A chosen section is already the narrow view; print it whole.
	fmt.Print(body)
	return 0
}

func isHelpArg(arg string) bool {
	return arg == "-h" || arg == "-help" || arg == "--help"
}

func containsFlag(flags []string, name string) bool {
	for _, flag := range flags {
		if flag == name {
			return true
		}
	}
	return false
}

// commandsWithFlag lists the commands that accept a flag, in command order, so
// the misplaced-flag error stays accurate without a second table.
func commandsWithFlag(name string) []string {
	var commands []string
	for _, cmd := range commandOrder {
		if containsFlag(allowedFlags[cmd], name) {
			commands = append(commands, cmd)
		}
	}
	return commands
}

// commandUsageLines returns the global usage lines for one command, so the
// per-command help and the top-level listing stay in sync.
func commandUsageLines(cmd string) []string {
	var lines []string
	for _, line := range strings.Split(usage, "\n") {
		line = strings.TrimSpace(line)
		if line == "sysmap "+cmd || strings.HasPrefix(line, "sysmap "+cmd+" ") {
			lines = append(lines, line)
		}
	}
	return lines
}

func printCommandHelp(w io.Writer, cmd string, fs *flag.FlagSet) {
	fmt.Fprintf(w, "usage:\n")
	for _, line := range commandUsageLines(cmd) {
		fmt.Fprintf(w, "  %s\n", line)
	}
	fmt.Fprintf(w, "\nflags:\n")
	if len(allowedFlags[cmd]) == 0 {
		fmt.Fprintln(w, "  (none)")
	} else {
		help := flag.NewFlagSet(cmd, flag.ContinueOnError)
		fs.VisitAll(func(f *flag.Flag) {
			if !containsFlag(allowedFlags[cmd], f.Name) {
				return
			}
			help.Var(f.Value, f.Name, f.Usage)
			help.Lookup(f.Name).DefValue = f.DefValue
		})
		help.SetOutput(w)
		help.PrintDefaults()
	}
	fmt.Fprintf(w, "\nrun 'sysmap' for all commands and file defaults.\n")
}

// diagnosticLines formats diagnostics for stderr. check prints every warning; other
// commands print errors only and summarize warnings, since the full list is one `check`
// away. More than three diagnostics with the same text in one file collapse after three.
func diagnosticLines(path string, all bool, diags []smap.Diag) []string {
	type key struct{ file, msg string }
	display := func(d smap.Diag) string {
		if d.File != "" {
			return d.File
		}
		return path
	}
	var shown []smap.Diag
	warnings := 0
	for _, d := range diags {
		if d.Level == "warn" {
			warnings++
			if !all {
				continue
			}
		}
		shown = append(shown, d)
	}
	total := map[key]int{}
	for _, d := range shown {
		total[key{display(d), d.Msg}]++
	}
	seen := map[key]int{}
	var lines []string
	for _, d := range shown {
		file := display(d)
		k := key{file, d.Msg}
		seen[k]++
		if seen[k] > 3 {
			continue
		}
		lines = append(lines, fmt.Sprintf("%s:%d: %s: %s", file, d.Line, d.Level, d.Msg))
		if seen[k] == 3 && total[k] > 3 {
			lines = append(lines, fmt.Sprintf("(and %d more like this in %s)", total[k]-3, file))
		}
	}
	if !all && warnings > 0 {
		word := "warnings"
		if warnings == 1 {
			word = "warning"
		}
		lines = append(lines, fmt.Sprintf("note: %d %s (run 'sysmap check' to see them)", warnings, word))
	}
	return lines
}

func printDiagnostics(path string, all bool, diags []smap.Diag) {
	for _, line := range diagnosticLines(path, all, diags) {
		fmt.Fprintln(os.Stderr, line)
	}
}

// parseInterleaved lets flags appear before or after positional arguments.
func parseInterleaved(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) > 0 {
			positional = append(positional, args[0])
			args = args[1:]
		}
	}
	return positional, nil
}

type stringListFlag []string

func (s *stringListFlag) String() string { return strings.Join(*s, ",") }
func (s *stringListFlag) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func printCheckReport(m *smap.Model, diags []smap.Diag, resolvedRefs []smap.ResolvedRef, strict bool) int {
	if m == nil {
		m = &smap.Model{}
	}
	versions := append([]smap.FileVersion{}, m.FileVersions...)
	for i := range versions {
		versions[i].Advice = versions[i].Guidance()
	}
	ok := !smap.HasErrors(diags) && (!strict || len(diags) == 0)
	report := struct {
		OK           bool               `json:"ok"`
		Nodes        int                `json:"nodes"`
		Edges        int                `json:"edges"`
		Flows        int                `json:"flows"`
		Diagnostics  []smap.Diag        `json:"diagnostics"`
		Versions     []smap.FileVersion `json:"versions"`
		ResolvedRefs []smap.ResolvedRef `json:"resolvedRefs"`
	}{ok, len(m.Nodes), len(m.Edges), len(m.Flows), append([]smap.Diag{}, diags...), versions, append([]smap.ResolvedRef{}, resolvedRefs...)}
	if err := json.NewEncoder(os.Stdout).Encode(report); err != nil {
		return fail("%v", err)
	}
	if !ok {
		return 1
	}
	return 0
}

func fail(format string, args ...any) int {
	fmt.Fprintf(os.Stderr, "sysmap: "+format+"\n", args...)
	return 1
}
