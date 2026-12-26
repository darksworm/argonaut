package main

import (
	"bufio"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const (
	unguarded      = -1
	maxWhyLines    = 4
	minWhyWords    = 4
	baselineHeader = "# Unmarked comment groups allowed per Go file. A file that is not listed may have none. '*' means not guarded yet.\n"
)

var (
	toolDirective = regexp.MustCompile(`^//(go:\S|line \S|export \S|lint:(file-)?ignore \S+ \S|nolint:\S+ // \S| Deprecated: \S)`)
	generatedMark = regexp.MustCompile(`^// Code generated .* DO NOT EDIT\.$`)
	legalNotice   = regexp.MustCompile(`^(//|/\*)\s*(Copyright |SPDX-License-Identifier: )`)
	whyMarker     = regexp.MustCompile(`^// why: \S`)
	suppression   = regexp.MustCompile(`^//(nolint|lint:)`)
	workaround    = regexp.MustCompile(`(?i)work(s|ed|ing)?[ -]?around|upstream bug`)
	link          = regexp.MustCompile(`https://\S+`)
)

type finding struct {
	file string
	line int
	text string
}

type report struct {
	unmarked map[string][]finding
	invalid  []finding
	whys     int
}

type options struct {
	root     string
	baseline string
	against  string
	tighten  bool
	seed     bool
	list     bool
}

func main() {
	failed, err := run(os.Stdout, parseOptions())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if failed > 0 {
		fmt.Println("\nSay it in a name, a type or a test. See CONTRIBUTING.md, \"Comments\".")
		os.Exit(1)
	}
}

func parseOptions() options {
	opts := options{root: "."}
	flag.StringVar(&opts.baseline, "baseline", ".comment-baseline.tsv", "per-file allowance")
	flag.BoolVar(&opts.tighten, "tighten", false, "lower the allowance of each listed file to today's count")
	flag.BoolVar(&opts.seed, "seed", false, "write a first baseline: today's count for every file that no '*' line covers")
	flag.StringVar(&opts.against, "against", "", "the baseline of the base branch: no allowance may be higher or new here")
	flag.BoolVar(&opts.list, "list", false, "print every unmarked comment")
	flag.Parse()
	if flag.NArg() > 0 {
		opts.root = flag.Arg(0)
	}
	return opts
}

func run(out io.Writer, opts options) (int, error) {
	rep := scanTree(opts.root)
	base, err := readBaseline(opts.baselinePath())
	if err != nil {
		return 0, err
	}
	if opts.list {
		printUnmarked(out, rep)
	}
	if opts.tighten || opts.seed {
		return 0, opts.updateBaseline(out, base, rep)
	}
	failed := verdict(out, rep, base)
	if opts.against == "" {
		return failed, nil
	}
	before, err := readBaseline(opts.against)
	if err != nil {
		return 0, err
	}
	return failed + raised(out, base, before), nil
}

func (o options) baselinePath() string {
	return filepath.Join(o.root, o.baseline)
}

func scanTree(root string) report {
	rep := report{unmarked: map[string][]finding{}}
	filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			rep.invalid = append(rep.invalid, finding{filepath.ToSlash(path), 0, "cannot read: " + err.Error()})
			return nil
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == "vendor") {
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(path, ".go") {
			rel, _ := filepath.Rel(root, path)
			scanFile(path, filepath.ToSlash(rel), &rep)
		}
		return nil
	})
	return rep
}

func scanFile(path, rel string, rep *report) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		rep.invalid = append(rep.invalid, finding{rel, 0, "does not parse: " + err.Error()})
		return
	}
	for _, group := range file.Comments {
		prose := proseLines(group)
		if len(prose) == 0 {
			continue
		}
		at := finding{rel, fset.Position(prose[0].Pos()).Line, prose[0].Text}
		if bare := bareSuppression(prose); bare != nil {
			rep.invalid = append(rep.invalid, finding{rel, fset.Position(bare.Pos()).Line, "a suppression names its check and gives a reason: " + bare.Text})
			continue
		}
		switch {
		case legalNotice.MatchString(prose[0].Text) && group.End() < file.Package:
		case whyMarker.MatchString(prose[0].Text):
			rep.whys++
			if problem := whyProblem(fset, prose); problem != "" {
				at.text = problem
				rep.invalid = append(rep.invalid, at)
			}
		default:
			rep.unmarked[rel] = append(rep.unmarked[rel], at)
		}
	}
}

func proseLines(group *ast.CommentGroup) []*ast.Comment {
	var prose []*ast.Comment
	for _, c := range group.List {
		if !toolDirective.MatchString(c.Text) && !generatedMark.MatchString(c.Text) {
			prose = append(prose, c)
		}
	}
	return prose
}

func bareSuppression(prose []*ast.Comment) *ast.Comment {
	for _, c := range prose {
		if suppression.MatchString(c.Text) {
			return c
		}
	}
	return nil
}

func whyProblem(fset *token.FileSet, prose []*ast.Comment) string {
	var words []string
	for _, c := range prose {
		words = append(words, strings.Fields(strings.TrimPrefix(c.Text, "//"))...)
	}
	text := strings.Join(words, " ")
	lines := fset.Position(prose[len(prose)-1].End()).Line - fset.Position(prose[0].Pos()).Line + 1
	switch {
	case lines > maxWhyLines:
		return fmt.Sprintf("a why-comment has at most %d lines; move the rest to an ADR and name it", maxWhyLines)
	case len(words)-1 < minWhyWords:
		return "a why-comment gives a reason, in a sentence"
	case workaround.MatchString(text) && !link.MatchString(text):
		return "a workaround names its upstream issue with an https link"
	}
	return ""
}

type baseline struct {
	exact     map[string]int
	globs     []string
	whyBudget int
	present   bool
	invalid   []string
}

func readBaseline(path string) (baseline, error) {
	base := baseline{exact: map[string]int{}}
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return base, nil
	}
	if err != nil {
		return base, fmt.Errorf("read baseline %s: %w", path, err)
	}
	defer f.Close()
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		line := lines.Text()
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		base.present = true
		name, value, ok := strings.Cut(line, "\t")
		if !ok || !base.add(name, value) {
			base.invalid = append(base.invalid, line)
		}
	}
	if err := lines.Err(); err != nil {
		return base, fmt.Errorf("read baseline %s: %w", path, err)
	}
	return base, nil
}

func (b *baseline) add(name, value string) bool {
	if value == "*" && name != "why-budget" {
		if strings.ContainsAny(name, "*?[") {
			b.globs = append(b.globs, name)
		} else {
			b.exact[name] = unguarded
		}
		return true
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 {
		return false
	}
	if name == "why-budget" {
		b.whyBudget = n
	} else {
		b.exact[name] = n
	}
	return true
}

func (b baseline) allowed(file string) int {
	if n, ok := b.exact[file]; ok {
		return n
	}
	if b.globbed(file) {
		return unguarded
	}
	return 0
}

func (b baseline) globbed(file string) bool {
	for _, glob := range b.globs {
		name := file
		if !strings.Contains(glob, "/") {
			name = filepath.Base(file)
		}
		if ok, _ := filepath.Match(glob, name); ok {
			return true
		}
	}
	return false
}

func verdict(out io.Writer, rep report, base baseline) int {
	for _, line := range base.invalid {
		fmt.Fprintf(out, "baseline: %q is not a valid line. A value is '*' or a number from 0 up.\n", line)
	}
	printInvalid(out, rep.invalid)
	failed := len(base.invalid) + len(rep.invalid)
	for _, file := range sortedFiles(rep.unmarked) {
		found, allowed := rep.unmarked[file], base.allowed(file)
		if allowed == unguarded || len(found) <= allowed {
			continue
		}
		failed++
		printOverAllowance(out, found, allowed)
	}
	if base.whyBudget != unguarded && rep.whys > base.whyBudget {
		fmt.Fprintf(out, "%d why-comments, the budget is %d. Raise why-budget in the baseline only if the new one passes the test in CONTRIBUTING.md.\n", rep.whys, base.whyBudget)
		failed++
	}
	return failed
}

func printOverAllowance(out io.Writer, found []finding, allowed int) {
	if allowed > 0 {
		file := found[0].file
		fmt.Fprintf(out, "%s: %d unmarked comments, the baseline allows %d. New ones: git diff -U0 origin/main -- %s\n", file, len(found), allowed, file)
		return
	}
	for _, c := range found {
		fmt.Fprintf(out, "%s:%d: comment: %s\n", c.file, c.line, c.text)
	}
}

func raised(out io.Writer, now, before baseline) int {
	if !before.present {
		return 0
	}
	failed := raisedNumbers(out, now, before) + numbersTurnedIntoStars(out, now, before) + newPatterns(out, now, before)
	printNotices(out, now, before)
	return failed
}

func raisedNumbers(out io.Writer, now, before baseline) int {
	failed := 0
	for _, file := range sortedNames(numbered(now)) {
		was := before.allowed(file)
		if was != unguarded && now.exact[file] > was {
			fmt.Fprintf(out, "%s: the baseline allows %d, the base branch allowed %d. An allowance only goes down.\n", file, now.exact[file], was)
			failed++
		}
	}
	return failed
}

func numbersTurnedIntoStars(out io.Writer, now, before baseline) int {
	failed := 0
	for _, file := range sortedNames(numbered(before)) {
		if now.allowed(file) == unguarded {
			fmt.Fprintf(out, "%s: the base branch allowed %d, and now the file is on the not-guarded list. A numbered file never moves there.\n", file, before.exact[file])
			failed++
		}
	}
	return failed
}

func newPatterns(out io.Writer, now, before baseline) int {
	failed := 0
	for _, glob := range now.globs {
		if !slices.Contains(before.globs, glob) {
			fmt.Fprintf(out, "%s: a new pattern on the not-guarded list. Only a new file of a refactor slice may be added, by its full name.\n", glob)
			failed++
		}
	}
	return failed
}

func printNotices(out io.Writer, now, before baseline) {
	for _, file := range sortedNames(unguardedFiles(now)) {
		if _, hadEntry := before.exact[file]; !hadEntry && before.allowed(file) != unguarded {
			fmt.Fprintf(out, "notice: %s is new on the not-guarded list; only a file that a refactor slice creates belongs there\n", file)
		}
	}
	if now.whyBudget > before.whyBudget {
		fmt.Fprintf(out, "notice: why-budget rose from %d to %d; check each new why-comment against CONTRIBUTING.md\n", before.whyBudget, now.whyBudget)
	}
}

func numbered(b baseline) map[string]bool {
	files := map[string]bool{}
	for file, n := range b.exact {
		if n != unguarded {
			files[file] = true
		}
	}
	return files
}

func unguardedFiles(b baseline) map[string]bool {
	files := map[string]bool{}
	for file, n := range b.exact {
		if n == unguarded {
			files[file] = true
		}
	}
	return files
}

func printUnmarked(out io.Writer, rep report) {
	for _, file := range sortedFiles(rep.unmarked) {
		for _, c := range rep.unmarked[file] {
			fmt.Fprintf(out, "%s:%d: %s\n", c.file, c.line, c.text)
		}
	}
}

func (o options) updateBaseline(out io.Writer, base baseline, rep report) error {
	if len(rep.invalid) > 0 {
		printInvalid(out, rep.invalid)
		return fmt.Errorf("baseline %s not updated: the %d findings above leave the counts incomplete", o.baselinePath(), len(rep.invalid))
	}
	return writeBaseline(o.baselinePath(), base, rep, o.seed)
}

func printInvalid(out io.Writer, invalid []finding) {
	for _, bad := range invalid {
		fmt.Fprintf(out, "%s:%d: %s\n", bad.file, bad.line, bad.text)
	}
}

func writeBaseline(path string, base baseline, rep report, seed bool) error {
	var out strings.Builder
	out.WriteString(baselineHeader)
	if base.whyBudget != unguarded {
		budget := rep.whys
		if !seed {
			budget = min(base.whyBudget, rep.whys)
		}
		fmt.Fprintf(&out, "why-budget\t%d\n", budget)
	}
	for _, glob := range base.globs {
		fmt.Fprintf(&out, "%s\t*\n", glob)
	}
	names := map[string]bool{}
	for file := range rep.unmarked {
		names[file] = true
	}
	for file := range base.exact {
		names[file] = true
	}
	for _, file := range sortedNames(names) {
		listed, isListed := base.exact[file]
		count := len(rep.unmarked[file])
		switch {
		case isListed && listed == unguarded:
			fmt.Fprintf(&out, "%s\t*\n", file)
		case seed && !base.globbed(file) && count > 0:
			fmt.Fprintf(&out, "%s\t%d\n", file, count)
		case !seed && isListed && (min(listed, count) > 0 || base.globbed(file)):
			fmt.Fprintf(&out, "%s\t%d\n", file, min(listed, count))
		}
	}
	if err := replaceFile(path, []byte(out.String())); err != nil {
		return fmt.Errorf("write baseline %s: %w", path, err)
	}
	return nil
}

func replaceFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func sortedNames(set map[string]bool) []string {
	names := make([]string, 0, len(set))
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func sortedFiles(byFile map[string][]finding) []string {
	files := make([]string, 0, len(byFile))
	for file := range byFile {
		files = append(files, file)
	}
	sort.Strings(files)
	return files
}
