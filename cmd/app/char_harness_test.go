package main

// The characterization harness: tests that pin what Update and the key
// handlers do share these names and do not redefine them: charDump,
// charVolatile, charStep, charKeyStep, charCmd, charKey, charAPI, charApps.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
	"unsafe"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/darksworm/argonaut/pkg/model"
)

// charOwnModule marks the types the dump walks. Types of other modules
// (bubbles, lipgloss, bubbletea, the standard library) print their type
// name only, so a dependency bump does not change a golden.
const charOwnModule = "github.com/darksworm/argonaut"

// charVolatile lists the fields the dump masks: values that differ between
// 2 identical runs. A masked field prints <zero> or <set>, so a transcript
// still shows that a handler wrote it. An entry is <type>.<field> as reflect
// prints the type, so it holds wherever the type appears, messages included.
var charVolatile = []string{
	"model.NavigationState.LastEscPressed", // time.Now().UnixMilli() of the last esc, for the debounce
	"model.NavigationState.LastGPressed",   // time of the last g, for gg
	"model.NavigationState.LastZPressed",   // time of the last Z, for ZZ and ZQ
	"model.ApiError.Timestamp",             // time.Now() when an API error arrived
	"errors.ArgonautError.Timestamp",       // time.Now() when the error was built
	"model.ErrorState.AutoHideAt",          // time.Now() plus 5 s
	"model.UpdateInfo.LastChecked",         // time.Now() of the update check
	"model.UpdateInfo.NotificationShownAt", // time.Now() when the update notice first showed
	"main.Model.deltaHintShownAt",          // time.Now() when the delta tip was shown
	"main.Model.renderCount",               // counts View calls
}

// charDump returns a deterministic text dump of the whole model: one
// "path = value" line per leaf, exported and unexported fields alike.
func charDump(m *Model) string {
	w := newCharWalker()
	w.walk("", reflect.ValueOf(m).Elem())
	return strings.Join(w.lines, "\n") + "\n"
}

// charDumpValue dumps any value under the root path, for messages.
func charDumpValue(root string, v any) string {
	if v == nil {
		return root + " = nil\n"
	}
	w := newCharWalker()
	w.walk(root, charAddressable(reflect.ValueOf(v)))
	return strings.Join(w.lines, "\n") + "\n"
}

type charPtrKey struct {
	addr uintptr
	typ  reflect.Type
}

type charWalker struct {
	lines    []string
	seen     map[charPtrKey]string
	volatile map[string]bool
	masked   map[string]bool
}

func newCharWalker() *charWalker {
	w := &charWalker{seen: map[charPtrKey]string{}, volatile: map[string]bool{}, masked: map[string]bool{}}
	for _, p := range charVolatile {
		w.volatile[p] = true
	}
	return w
}

// isVolatile reports whether field name of struct type t is in charVolatile.
func (w *charWalker) isVolatile(t reflect.Type, name string) bool {
	key := t.String() + "." + name
	if w.volatile[key] {
		w.masked[key] = true
	}
	return w.volatile[key]
}

func (w *charWalker) emit(path, value string) {
	w.lines = append(w.lines, path+" = "+value)
}

func (w *charWalker) walk(path string, v reflect.Value) {
	if !charIsOwn(v.Type()) {
		w.emit(path, charExternal(v))
		return
	}
	if s, ok := charScalar(v); ok {
		w.emit(path, s)
		return
	}
	w.walkComposite(path, v)
}

func (w *charWalker) walkComposite(path string, v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer:
		w.walkPointer(path, v)
	case reflect.Interface:
		w.walkInterface(path, v)
	case reflect.Struct:
		w.walkStruct(path, v)
	case reflect.Slice, reflect.Array:
		w.walkList(path, v)
	case reflect.Map:
		w.walkMap(path, v)
	default:
		w.emit(path, charNilOrSet(v))
	}
}

func (w *charWalker) walkPointer(path string, v reflect.Value) {
	if v.IsNil() {
		w.emit(path, "nil")
		return
	}
	if s, ok := charScalar(v.Elem()); ok {
		w.emit(path, "&"+s)
		return
	}
	key := charPtrKey{addr: v.Pointer(), typ: v.Type()}
	if first, ok := w.seen[key]; ok {
		w.emit(path, "&"+first)
		return
	}
	w.seen[key] = path
	w.emit(path, "&"+v.Elem().Type().String())
	w.walk(path, v.Elem())
}

func (w *charWalker) walkInterface(path string, v reflect.Value) {
	if v.IsNil() {
		w.emit(path, "nil")
		return
	}
	if err, ok := v.Interface().(error); ok {
		w.emit(path, fmt.Sprintf("error(%T) %q", err, err.Error()))
		return
	}
	elem := charAddressable(v.Elem())
	if s, ok := charScalar(elem); ok {
		w.emit(path, "("+elem.Type().String()+") "+s)
		return
	}
	if elem.Kind() != reflect.Pointer {
		w.emit(path, "("+elem.Type().String()+")")
	}
	w.walk(path, elem)
}

func (w *charWalker) walkStruct(path string, v reflect.Value) {
	v = charAddressable(v)
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		f := v.Field(i)
		f = reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
		name := t.Field(i).Name
		if w.isVolatile(t, name) {
			w.emit(charJoin(path, name), charMask(f))
			continue
		}
		w.walk(charJoin(path, name), f)
	}
}

func (w *charWalker) walkList(path string, v reflect.Value) {
	if v.Kind() == reflect.Slice && v.IsNil() {
		w.emit(path, "nil")
		return
	}
	w.emit(path+".len", strconv.Itoa(v.Len()))
	for i := 0; i < v.Len(); i++ {
		w.walk(fmt.Sprintf("%s[%d]", path, i), v.Index(i))
	}
}

func (w *charWalker) walkMap(path string, v reflect.Value) {
	if v.IsNil() {
		w.emit(path, "nil")
		return
	}
	w.emit(path+".len", strconv.Itoa(v.Len()))
	keys := v.MapKeys()
	names := make([]string, len(keys))
	order := make([]int, len(keys))
	for i, k := range keys {
		names[i] = charMapKey(k)
		order[i] = i
	}
	sort.Slice(order, func(a, b int) bool { return names[order[a]] < names[order[b]] })
	for _, i := range order {
		w.walk(path+"["+names[i]+"]", v.MapIndex(keys[i]))
	}
}

// charMapKey prints a map key; a struct key prints its fields in order,
// as {name: "web", namespace: "team-a"}.
func charMapKey(k reflect.Value) string {
	if s, ok := charScalar(k); ok {
		return s
	}
	lines := strings.Split(strings.TrimSpace(charDumpValue("", k.Interface())), "\n")
	for i, line := range lines {
		path, value := charSplitLine(line)
		lines[i] = path + ": " + value
	}
	return "{" + strings.Join(lines, ", ") + "}"
}

func charJoin(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

// charAddressable returns v itself when it is addressable, or an
// addressable copy, so that unexported fields can be read through unsafe.
func charAddressable(v reflect.Value) reflect.Value {
	if v.CanAddr() {
		return reflect.NewAt(v.Type(), unsafe.Pointer(v.UnsafeAddr())).Elem()
	}
	c := reflect.New(v.Type()).Elem()
	c.Set(v)
	return c
}

// charIsOwn reports whether the dump walks a type: a named type of this
// module, or a builtin, or a pointer, slice or map of such types.
func charIsOwn(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Chan:
		return charIsOwn(t.Elem())
	case reflect.Map:
		return charIsOwn(t.Key()) && charIsOwn(t.Elem())
	}
	pkg := t.PkgPath()
	return pkg == "" || strings.HasPrefix(pkg, charOwnModule)
}

// charScalar prints booleans, numbers and strings; ok is false for others.
func charScalar(v reflect.Value) (string, bool) {
	switch v.Kind() {
	case reflect.Bool:
		return strconv.FormatBool(v.Bool()), true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return strconv.FormatUint(v.Uint(), 10), true
	case reflect.Float32, reflect.Float64:
		return strconv.FormatFloat(v.Float(), 'g', -1, 64), true
	case reflect.String:
		return strconv.Quote(v.String()), true
	}
	return "", false
}

func charNilOrSet(v reflect.Value) string {
	if v.IsNil() {
		return "nil"
	}
	return "set"
}

func charMask(v reflect.Value) string {
	if v.IsZero() {
		return "<zero>"
	}
	return "<set>"
}

// charExternal prints a value of a type from another module: its type name,
// plus the few values that are state rather than library internals.
func charExternal(v reflect.Value) string {
	switch x := v.Interface().(type) {
	case time.Time:
		return charTime(x)
	case *time.Time:
		return charTimePtr(x)
	case time.Duration:
		return x.String()
	case textinput.Model:
		return fmt.Sprintf("textinput.Model value=%q focused=%t pos=%d", x.Value(), x.Focused(), x.Position())
	case *atomic.Bool:
		return charAtomicBool(x)
	case error:
		return fmt.Sprintf("error(%T) %q", x, x.Error())
	}
	return charExternalName(v)
}

func charExternalName(v reflect.Value) string {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
		if v.IsNil() {
			return "nil"
		}
		return "set " + v.Type().String()
	}
	return v.Type().String()
}

func charTime(t time.Time) string {
	if t.IsZero() {
		return "time.Time(zero)"
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func charTimePtr(t *time.Time) string {
	if t == nil {
		return "nil"
	}
	return "&" + charTime(*t)
}

func charAtomicBool(b *atomic.Bool) string {
	if b == nil {
		return "nil"
	}
	return "&atomic.Bool " + strconv.FormatBool(b.Load())
}

// charDiff compares 2 dumps line by line, keyed by path: "~" changed,
// "-" gone, "+" new. It returns "" when nothing changed. A new or gone
// value lists only its non-zero fields, and a value that went to nil lists
// none, so that a field added to a type later does not change a
// transcript. A map entry or slice element always shows its own line.
func charDiff(before, after string) string {
	d := &charDiffer{}
	d.old, d.oldOrder = charParseDump(before)
	d.cur, d.curOrder = charParseDump(after)
	d.created = charNilRoots(d.old, d.cur)
	d.removed = charNilRoots(d.cur, d.old)
	return strings.Join(append(d.changedOrGone(), d.added()...), "\n")
}

type charDiffer struct {
	old, cur           map[string]string
	oldOrder, curOrder []string
	created, removed   []string
}

func (d *charDiffer) changedOrGone() []string {
	var out []string
	tree := charTree(d.curOrder)
	for _, p := range d.oldOrder {
		v, ok := d.cur[p]
		if !ok && !charUnder(p, d.removed) && !charElided(p, d.old[p], tree) {
			out = append(out, "- "+p+" = "+d.old[p])
		} else if ok && v != d.old[p] {
			out = append(out, "~ "+p+": "+d.old[p]+" -> "+v)
		}
	}
	return out
}

func (d *charDiffer) added() []string {
	var out []string
	tree := charTree(d.oldOrder)
	for _, p := range d.curOrder {
		_, ok := d.old[p]
		zeroInNew := charUnder(p, d.created) && charZeroValues[d.cur[p]] && !strings.HasSuffix(p, "]")
		if !ok && !zeroInNew && !charElided(p, d.cur[p], tree) {
			out = append(out, "+ "+p+" = "+d.cur[p])
		}
	}
	return out
}

// charElided reports whether a zero field line is left out because its
// parent value exists only on one side of the diff (tree is the other side).
func charElided(path, value string, tree map[string]bool) bool {
	if !charZeroValues[value] || strings.HasSuffix(path, "]") {
		return false
	}
	return !tree[charParent(path)]
}

// charNilRoots returns the paths that are nil in from and hold a value in to.
func charNilRoots(from, to map[string]string) []string {
	var roots []string
	for p, v := range from {
		_, hasLen := to[p+".len"]
		if w, ok := to[p]; v == "nil" && (hasLen || ok && w != "nil") {
			roots = append(roots, p)
		}
	}
	return roots
}

func charUnder(path string, roots []string) bool {
	for _, r := range roots {
		if strings.HasPrefix(path, r+".") || strings.HasPrefix(path, r+"[") {
			return true
		}
	}
	return false
}

// charTree returns every path of a dump and every ancestor of one.
func charTree(paths []string) map[string]bool {
	tree := map[string]bool{"": true}
	for _, p := range paths {
		for _, end := range charSegmentEnds(p) {
			tree[p[:end]] = true
		}
	}
	return tree
}

// charParent returns the path without its last segment.
func charParent(path string) string {
	ends := charSegmentEnds(path)
	if len(ends) < 2 {
		return ""
	}
	return path[:ends[len(ends)-2]]
}

// charSegmentEnds returns the end offset of each segment of a path: a
// segment is a field name or a bracketed index or map key, quotes included.
func charSegmentEnds(path string) []int {
	var ends []int
	s := &charPathScanner{}
	for i := 0; i < len(path); i++ {
		switch s.step(path[i]) {
		case charKeyOpens, charFieldDot:
			ends = charAppendEnd(ends, i)
		case charKeyCloses:
			ends = append(ends, i+1)
		}
	}
	return charAppendEnd(ends, len(path))
}

// charSplitLine cuts a dump line into path and value at the " = " that
// ends the path; a map key inside the path may hold " = " itself.
func charSplitLine(line string) (string, string) {
	s := &charPathScanner{}
	for i := 0; i < len(line); i++ {
		if s.depth == 0 && !s.inQuote && strings.HasPrefix(line[i:], " = ") {
			return line[:i], line[i+3:]
		}
		s.step(line[i])
	}
	return line, ""
}

const (
	charNoEvent = iota
	charKeyOpens
	charKeyCloses
	charFieldDot
)

// charPathScanner reads a path one byte at a time and tracks brackets and
// quoted map keys, escapes included.
type charPathScanner struct {
	depth   int
	inQuote bool
	escaped bool
}

func (s *charPathScanner) step(c byte) int {
	switch {
	case s.escaped:
		s.escaped = false
	case s.inQuote:
		s.escaped = c == '\\'
		s.inQuote = c != '"'
	case c == '"':
		s.inQuote = true
	case c == '[':
		return s.open()
	case c == ']':
		return s.close()
	case c == '.' && s.depth == 0:
		return charFieldDot
	}
	return charNoEvent
}

func (s *charPathScanner) open() int {
	s.depth++
	if s.depth == 1 {
		return charKeyOpens
	}
	return charNoEvent
}

func (s *charPathScanner) close() int {
	s.depth--
	if s.depth == 0 {
		return charKeyCloses
	}
	return charNoEvent
}

// charAppendEnd adds end unless it closes an empty segment.
func charAppendEnd(ends []int, end int) []int {
	if end == 0 || len(ends) > 0 && ends[len(ends)-1] == end {
		return ends
	}
	return append(ends, end)
}

// charZeroValues are the printed forms of zero values.
var charZeroValues = map[string]bool{
	"0": true, "false": true, `""`: true, "nil": true, "<zero>": true, "time.Time(zero)": true,
}

// charNonZero drops the lines of a dump that hold a zero value.
func charNonZero(dump string) string {
	var out []string
	for _, line := range strings.Split(strings.TrimSuffix(dump, "\n"), "\n") {
		if _, v := charSplitLine(line); !charZeroValues[v] {
			out = append(out, line)
		}
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\n") + "\n"
}

func charParseDump(dump string) (map[string]string, []string) {
	values := map[string]string{}
	var order []string
	for _, line := range strings.Split(strings.TrimSuffix(dump, "\n"), "\n") {
		path, value := charSplitLine(line)
		values[path] = value
		order = append(order, path)
	}
	return values, order
}

// charStepResult is what one step of a scenario produced.
type charStepResult struct {
	head   string
	before string
	m      *Model
	next   tea.Model
	cmd    tea.Cmd
}

// charStep calls m.Update(msg) and returns one transcript block: the
// message, the diff of the dump, and whether a command came back.
func charStep(t *testing.T, m *Model, msg tea.Msg) string {
	t.Helper()
	r := charStepResult{head: charMsgHead(msg), before: charDump(m), m: m}
	r.next, r.cmd = m.Update(msg)
	return charBlock(t, r, charCmd(t, r.cmd, false))
}

// charKeyStep is charStep through handleKeyMsg, with a key from charKey.
func charKeyStep(t *testing.T, m *Model, key string) string {
	t.Helper()
	r := charStepResult{head: fmt.Sprintf("== key %q\n", key), before: charDump(m), m: m}
	r.next, r.cmd = m.handleKeyMsg(charKey(key))
	return charBlock(t, r, charCmd(t, r.cmd, false))
}

// charExecStep is charStep that also runs the returned command (see charCmd
// for which commands may run).
func charExecStep(t *testing.T, m *Model, msg tea.Msg) string {
	t.Helper()
	r := charStepResult{head: charMsgHead(msg), before: charDump(m), m: m}
	r.next, r.cmd = m.Update(msg)
	return charBlock(t, r, charCmd(t, r.cmd, true))
}

func charMsgHead(msg tea.Msg) string {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		return fmt.Sprintf("== key %q\n", k.String())
	}
	if msg != nil && !charIsOwn(reflect.TypeOf(msg)) {
		return "== msg " + charForeignMsg(msg) + "\n"
	}
	fields := charNonZero(charDumpValue("msg", msg))
	if fields == "" {
		return fmt.Sprintf("== msg %T\n", msg)
	}
	return fmt.Sprintf("== msg %T\n", msg) + charIndent(fields)
}

// charForeignMsg prints a message type of another module: its name, plus
// the few fields a handler reads, so a dependency bump changes nothing.
func charForeignMsg(msg tea.Msg) string {
	switch x := msg.(type) {
	case tea.WindowSizeMsg:
		return fmt.Sprintf("tea.WindowSizeMsg %dx%d", x.Width, x.Height)
	case tea.PasteMsg:
		return fmt.Sprintf("tea.PasteMsg %q", x.Content)
	case interface{ Mouse() tea.Mouse }:
		mouse := x.Mouse()
		return fmt.Sprintf("%T x=%d y=%d button=%d", msg, mouse.X, mouse.Y, mouse.Button)
	}
	return fmt.Sprintf("%T", msg)
}

func charBlock(t *testing.T, r charStepResult, cmd string) string {
	t.Helper()
	var b strings.Builder
	b.WriteString(r.head)
	if r.next != tea.Model(r.m) {
		fmt.Fprintf(&b, "model: replaced by %T\n", r.next)
	}
	diff := charDiff(r.before, charDump(r.m))
	if diff == "" {
		b.WriteString("state: unchanged\n")
	} else {
		b.WriteString("state:\n" + charIndent(diff+"\n"))
	}
	b.WriteString("cmd: " + cmd + "\n")
	return b.String()
}

func charIndent(text string) string {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	return "  " + strings.Join(lines, "\n  ") + "\n"
}

// charCmdTimeout bounds a command run by charCmd; a timer would block.
const charCmdTimeout = 10 * time.Second

// charCmd prints "nil" or "set". With exec it runs the command and prints
// the messages, flattening batches and sequences. Set exec only for a
// command that returns at once or calls the fake API, never for a timer.
func charCmd(t *testing.T, cmd tea.Cmd, exec bool) string {
	t.Helper()
	if cmd == nil {
		return "nil"
	}
	if !exec {
		return "set"
	}
	var b strings.Builder
	b.WriteString("ran\n")
	charRunCmd(t, cmd, &b)
	return strings.TrimSuffix(b.String(), "\n")
}

var charCmdListType = reflect.TypeOf([]tea.Cmd(nil))

func charRunCmd(t *testing.T, cmd tea.Cmd, b *strings.Builder) {
	t.Helper()
	if cmd == nil {
		b.WriteString("  -> nil cmd\n")
		return
	}
	msg := charRunWithTimeout(t, cmd)
	v := reflect.ValueOf(msg)
	if msg != nil && v.Kind() == reflect.Slice && v.Type().ConvertibleTo(charCmdListType) {
		fmt.Fprintf(b, "  -> %T of %d\n", msg, v.Len())
		for _, c := range v.Convert(charCmdListType).Interface().([]tea.Cmd) {
			charRunCmd(t, c, b)
		}
		return
	}
	b.WriteString(charIndent(strings.TrimPrefix(charMsgHead(msg), "== ")))
}

func charRunWithTimeout(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		return msg
	case <-time.After(charCmdTimeout):
		t.Fatalf("charCmd: the command did not return within %s; do not run timers", charCmdTimeout)
		return nil
	}
}

// charSpecialKeys maps the names of keys without text to their code.
var charSpecialKeys = map[string]rune{
	"enter": tea.KeyEnter, "esc": tea.KeyEscape, "tab": tea.KeyTab,
	"backspace": tea.KeyBackspace, "delete": tea.KeyDelete, "space": tea.KeySpace,
	"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
	"pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown, "home": tea.KeyHome, "end": tea.KeyEnd,
}

var charModifiers = map[string]tea.KeyMod{"ctrl": tea.ModCtrl, "alt": tea.ModAlt, "shift": tea.ModShift}

// charUnreachableKeys are names the handlers compare with that no key
// press produces in bubbletea v2; asking for one fails the test.
var charUnreachableKeys = map[string]string{
	" ":     `the space key's String() is "space"`,
	"paste": "a paste arrives as tea.PasteMsg; send that with charStep",
}

// charKey returns the key press whose String() is name, as a terminal
// sends it. An unknown or unreachable name panics, which fails the test.
func charKey(name string) tea.KeyPressMsg {
	if why, ok := charUnreachableKeys[name]; ok {
		panic(fmt.Sprintf("charKey(%q): no key press has this name: %s", name, why))
	}
	k := charBuildKey(name)
	if got := k.String(); got != name {
		panic(fmt.Sprintf("charKey(%q): unknown key name (built a key named %q)", name, got))
	}
	return k
}

func charBuildKey(name string) tea.KeyPressMsg {
	parts := strings.Split(name, "+")
	base := parts[len(parts)-1]
	var mod tea.KeyMod
	for _, p := range parts[:len(parts)-1] {
		mod |= charModifiers[p]
	}
	if code, ok := charSpecialKeys[base]; ok {
		return tea.KeyPressMsg{Code: code, Mod: mod}
	}
	r, size := utf8.DecodeRuneInString(base)
	if base == "" || size != len(base) {
		return tea.KeyPressMsg{}
	}
	return charRuneKey(r, mod)
}

// charRuneKey builds a printable key. A capital letter comes as shift plus
// the lower-case code, with the capital as text. Ctrl and alt send no text.
func charRuneKey(r rune, mod tea.KeyMod) tea.KeyPressMsg {
	if unicode.IsUpper(r) {
		return tea.KeyPressMsg{Code: unicode.ToLower(r), ShiftedCode: r, Mod: mod | tea.ModShift, Text: string(r)}
	}
	if mod&(tea.ModCtrl|tea.ModAlt) != 0 {
		return tea.KeyPressMsg{Code: r, Mod: mod}
	}
	return tea.KeyPressMsg{Code: r, Mod: mod, Text: string(r)}
}

// charAPIRequest is one request the fake Argo CD API received.
type charAPIRequest struct {
	Method string
	Path   string
	Query  string
	Body   string
}

type charAPIAnswer struct {
	status int
	body   string
}

// charAPILog records the requests of charAPI in order and holds its
// canned answers, keyed by "METHOD /path".
type charAPILog struct {
	mu       sync.Mutex
	requests []charAPIRequest
	answers  map[string]charAPIAnswer
}

// charAPI starts a fake Argo CD API. It answers the version, the user info
// and the application list (charApps) by default; answer adds more. A
// request without an answer gets 404 and stays in the log.
func charAPI(t *testing.T) (*httptest.Server, *charAPILog) {
	t.Helper()
	log := &charAPILog{answers: map[string]charAPIAnswer{}}
	log.answer("GET /api/version", http.StatusOK, `{"Version":"v2.13.0"}`)
	log.answer("GET /api/v1/session/userinfo", http.StatusOK, `{"loggedIn":true,"username":"char-user"}`)
	log.answer("GET /api/v1/applications", http.StatusOK, charAppListJSON(charApps()))
	srv := httptest.NewServer(http.HandlerFunc(log.serve))
	t.Cleanup(srv.Close)
	return srv, log
}

// answer sets the canned answer for a route such as "POST /api/v1/x".
func (l *charAPILog) answer(route string, status int, body string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.answers[route] = charAPIAnswer{status: status, body: body}
}

func (l *charAPILog) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	req := charAPIRequest{Method: r.Method, Path: r.URL.EscapedPath(), Query: r.URL.RawQuery, Body: string(body)}
	l.mu.Lock()
	l.requests = append(l.requests, req)
	a, ok := l.answers[req.Method+" "+req.Path]
	l.mu.Unlock()
	if !ok {
		a = charAPIAnswer{status: http.StatusNotFound, body: `{"error":"charAPI: no canned answer","code":5}`}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(a.status)
	_, _ = io.WriteString(w, a.body)
}

// Requests returns a copy of the requests so far.
func (l *charAPILog) Requests() []charAPIRequest {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]charAPIRequest(nil), l.requests...)
}

// String prints the requests as transcript lines, one per request.
func (l *charAPILog) String() string {
	var b strings.Builder
	for _, r := range l.Requests() {
		fmt.Fprintf(&b, "%s %s", r.Method, r.Path)
		if r.Query != "" {
			b.WriteString("?" + r.Query)
		}
		if r.Body != "" {
			b.WriteString(" body=" + r.Body)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func charKeepTheme(t *testing.T) {
	t.Helper()
	restore, palette := v2SaveGlobals(), currentPalette
	t.Cleanup(func() {
		restore()
		currentPalette = palette
	})
}

func charStr(s string) *string { return &s }

// charApps is the standard fixture: 4 apps, with 2 apps named "web" in
// different namespaces, first and last in the list (ADR-0004).
func charApps() []model.App {
	return []model.App{
		{Name: "web", Sync: "Synced", Health: "Healthy", Project: charStr("shop"), ClusterID: charStr("in-cluster"),
			ClusterLabel: charStr("in-cluster"), Namespace: charStr("web"), AppNamespace: charStr("team-a")},
		{Name: "api", Sync: "OutOfSync", Health: "Degraded", Project: charStr("shop"), ClusterID: charStr("in-cluster"),
			ClusterLabel: charStr("in-cluster"), Namespace: charStr("api"), AppNamespace: charStr("argocd")},
		{Name: "worker", Sync: "Synced", Health: "Progressing", Project: charStr("batch"), ClusterID: charStr("prod"),
			ClusterLabel: charStr("prod"), Namespace: charStr("jobs"), AppNamespace: charStr("argocd"), AutoSyncEnabled: true},
		{Name: "web", Sync: "OutOfSync", Health: "Missing", Project: charStr("shop"), ClusterID: charStr("prod"),
			ClusterLabel: charStr("prod"), Namespace: charStr("web"), AppNamespace: charStr("team-b")},
	}
}

// charAppListJSON renders apps as an Argo CD application list.
func charAppListJSON(apps []model.App) string {
	items := make([]map[string]any, len(apps))
	for i, a := range apps {
		items[i] = map[string]any{
			"metadata": map[string]any{"name": a.Name, "namespace": *a.AppNamespace},
			"spec": map[string]any{"project": *a.Project, "syncPolicy": charSyncPolicy(a),
				"destination": map[string]any{"name": *a.ClusterLabel, "namespace": *a.Namespace}},
			"status": map[string]any{"sync": map[string]any{"status": a.Sync},
				"health": map[string]any{"status": a.Health}},
		}
	}
	out, _ := json.Marshal(map[string]any{"metadata": map[string]any{"resourceVersion": "1"}, "items": items})
	return string(out)
}

// charSyncPolicy renders the automated sync policy of an app, or nothing.
func charSyncPolicy(a model.App) map[string]any {
	if !a.AutoSyncEnabled {
		return map[string]any{}
	}
	return map[string]any{"automated": map[string]any{"prune": a.AutoSyncPrune, "selfHeal": a.AutoSyncSelfHeal}}
}
