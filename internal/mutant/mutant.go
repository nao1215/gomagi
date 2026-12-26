package mutant

import (
	"bytes"
	"go/ast"
	"go/constant"
	"go/printer"
	"go/token"
	"go/types"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Kind names a mutation operator. The values are the gremlins names, so a
// report can be compared with a gremlins report line by line.
type Kind string

// The mutation operators gomagi applies.
const (
	// ArithmeticBase swaps + and -, * and /, and turns % into *.
	ArithmeticBase Kind = "ARITHMETIC_BASE"
	// ConditionalsBoundary moves the boundary of an ordered comparison: < becomes <=.
	ConditionalsBoundary Kind = "CONDITIONALS_BOUNDARY"
	// ConditionalsNegation negates a comparison: < becomes >=, == becomes !=.
	ConditionalsNegation Kind = "CONDITIONALS_NEGATION"
	// IncrementDecrement swaps ++ and --.
	IncrementDecrement Kind = "INCREMENT_DECREMENT"
	// InvertNegatives drops a unary minus: -x becomes +x.
	InvertNegatives Kind = "INVERT_NEGATIVES"
	// InvertLogical swaps && and ||.
	InvertLogical Kind = "INVERT_LOGICAL"
	// InvertLoopCtrl swaps break and continue inside a loop.
	InvertLoopCtrl Kind = "INVERT_LOOPCTRL"
	// InvertAssignments swaps += and -=, *= and /=.
	InvertAssignments Kind = "INVERT_ASSIGNMENTS"
	// RemoveSelfAssignments turns x op= y into x = y.
	RemoveSelfAssignments Kind = "REMOVE_SELF_ASSIGNMENTS"
	// InvertBitwise swaps & and |, << and >>, and turns ^ and &^ into &.
	InvertBitwise Kind = "INVERT_BITWISE"
	// InvertBitwiseAssignments does the same to &=, |=, ^=, &^=, <<= and >>=.
	InvertBitwiseAssignments Kind = "INVERT_BITWISE_ASSIGNMENTS"
	// RemoveCalls removes a statement that only calls a function. It is
	// gomagi's own and one of the Optional kinds.
	RemoveCalls Kind = "REMOVE_CALLS"
	// ZeroReturns makes a return statement return the zero values of the
	// function's results. It is gomagi's own and one of the Optional kinds.
	ZeroReturns Kind = "ZERO_RETURNS"
	// RemoveBlocks empties the body of an if, an else, a loop or a case of a
	// switch or a select. It is one of the Optional kinds.
	RemoveBlocks Kind = "REMOVE_BLOCKS"
	// RemoveAssignments removes an assignment, an operator assignment or an
	// increment or decrement statement. It is one of the Optional kinds.
	RemoveAssignments Kind = "REMOVE_ASSIGNMENTS"
	// RemoveOperands drops an operand of && or ||, so that the other one
	// alone decides. It is gomagi's own and one of the Optional kinds.
	RemoveOperands Kind = "REMOVE_OPERANDS"
	// ForceConditions makes the condition of an if or a case of a switch
	// without a tag true, and false, and the condition of a for false. It
	// is gomagi's own and one of the Optional kinds.
	ForceConditions Kind = "FORCE_CONDITIONS"
	// RemoveNot drops the ! of a negation. It is gomagi's own and one of the
	// Optional kinds.
	RemoveNot Kind = "REMOVE_NOT"
	// InvertBooleans makes the literal true false, and false true. It is
	// one of the Optional kinds.
	InvertBooleans Kind = "INVERT_BOOLEANS"
	// ChangeNumbers makes a number literal one more and one less. It is
	// one of the Optional kinds.
	ChangeNumbers Kind = "CHANGE_NUMBERS"
	// ChangeStrings makes a string literal empty, and the empty one
	// "gomagi". It is one of the Optional kinds.
	ChangeStrings Kind = "CHANGE_STRINGS"
	// RemoveStatements removes a defer, go or channel send statement. It is
	// one of the Optional kinds.
	RemoveStatements Kind = "REMOVE_STATEMENTS"
	// NilErrors makes a returned variable of type error nil. It is one of
	// the Optional kinds.
	NilErrors Kind = "NIL_ERRORS"
	// ReplaceArithmetic replaces an arithmetic operator, or its assignment
	// form, with each other one. It is one of the Optional kinds.
	ReplaceArithmetic Kind = "REPLACE_ARITHMETIC"
	// ReplaceComparisons replaces a comparison of ordered values with each
	// other one. It is one of the Optional kinds.
	ReplaceComparisons Kind = "REPLACE_COMPARISONS"
	// ReplaceBitwise replaces &, |, ^ or &^, or its assignment form, with
	// each other one. It is one of the Optional kinds.
	ReplaceBitwise Kind = "REPLACE_BITWISE"
	// ForceLoops makes the condition of a for loop true. It is one of the
	// Optional kinds.
	ForceLoops Kind = "FORCE_LOOPS"
	// RunNow makes defer f() and go f() call f at once. It is one of the
	// Optional kinds.
	RunNow Kind = "RUN_NOW"
	// BreakRanges makes a range loop stop before its first iteration's
	// body. It is one of the Optional kinds.
	BreakRanges Kind = "BREAK_RANGES"
	// ZeroFields makes the value of a keyed field of a struct or map
	// literal the zero value. It is one of the Optional kinds.
	ZeroFields Kind = "ZERO_FIELDS"
	// NilContexts passes nil for a context.Context argument. It is one of
	// the Optional kinds.
	NilContexts Kind = "NIL_CONTEXTS"
	// UnwrapErrors turns %w into %v in the format of an Errorf call. It is
	// one of the Optional kinds.
	UnwrapErrors Kind = "UNWRAP_ERRORS"
	// IgnoreRecovers makes recover() panic again with what it recovered, so
	// the panic goes on. It
	// is one of the Optional kinds.
	IgnoreRecovers Kind = "IGNORE_RECOVERS"
	// RemoveSelectCases keeps a case of a select from being chosen, and
	// removes its default. It is one of the Optional kinds.
	RemoveSelectCases Kind = "REMOVE_SELECT_CASES"
	// NegateConditions makes the condition of an if, a for or a case of a
	// switch without a tag its negation. It is one of the Optional kinds.
	NegateConditions Kind = "NEGATE_CONDITIONS"
	// TrueReturns makes a returned boolean true. It is one of the Optional
	// kinds.
	TrueReturns Kind = "TRUE_RETURNS"
	// DetachContexts passes context.Background() for a context.Context
	// argument. It is one of the Optional kinds.
	DetachContexts Kind = "DETACH_CONTEXTS"
	// RemoveLoopCtrl removes a break or a continue of a loop. It is one of
	// the Optional kinds.
	RemoveLoopCtrl Kind = "REMOVE_LOOPCTRL"
	// SwapMinMax turns min into max and max into min, the builtins and
	// those of package math. It is one of the Optional kinds.
	SwapMinMax Kind = "SWAP_MIN_MAX"
	// SwapCalls calls a function of the standard library in place of
	// another of the same signature, such as strings.Contains in place of
	// strings.HasPrefix. It is one of the Optional kinds.
	SwapCalls Kind = "SWAP_CALLS"
	// BufferChannels gives an unbuffered channel a buffer of one. It is one
	// of the Optional kinds.
	BufferChannels Kind = "BUFFER_CHANNELS"
	// EmptyReturns makes a returned slice or map empty and not nil. It is
	// one of the Optional kinds.
	EmptyReturns Kind = "EMPTY_RETURNS"
)

// StatementKinds lists the Optional kinds that remove or replace whole
// statements, which a package --critical names gets. They reach code the
// operators miss, such as a call whose effect no test checks or a result or
// a value no test reads.
var StatementKinds = []Kind{RemoveCalls, ZeroReturns, RemoveBlocks, RemoveAssignments}

// Optional lists the kinds a run makes only when asked to, at the cost of
// more mutants: the StatementKinds, and the kinds that change a condition
// as a whole, such as a check no test makes fail.
var Optional = []Kind{RemoveCalls, ZeroReturns, RemoveBlocks, RemoveAssignments, RemoveOperands, ForceConditions, RemoveNot, InvertBooleans, ChangeNumbers, ChangeStrings, RemoveStatements, NilErrors, ReplaceArithmetic, ReplaceComparisons, ReplaceBitwise, ForceLoops, RunNow, BreakRanges, ZeroFields, NilContexts, UnwrapErrors, IgnoreRecovers, RemoveSelectCases, NegateConditions, TrueReturns, DetachContexts, RemoveLoopCtrl, SwapMinMax, SwapCalls, BufferChannels, EmptyReturns}

// KindChange is a kind and the change its mutants make, in Markdown.
type KindChange struct {
	Kind   Kind
	Change string
}

// Kinds lists every kind in the order the documentation shows them, with
// the change each makes, written as Markdown. internal/dev/docgen renders
// the table of mutants from it.
var Kinds = []KindChange{
	{ArithmeticBase, "`+` and `-` swap, `*` and `/` swap, `%` becomes `*` (numbers only)"},
	{ConditionalsBoundary, "`<` becomes `<=`, `>` becomes `>=`, and back"},
	{ConditionalsNegation, "`==` and `!=` swap, `<` becomes `>=`, `>` becomes `<=`"},
	{IncrementDecrement, "`++` and `--` swap"},
	{InvertNegatives, "`-x` becomes `+x`"},
	{InvertLogical, "`&&` and `\\|\\|` swap"},
	{InvertLoopCtrl, "`break` and `continue` swap inside a loop"},
	{InvertAssignments, "`+=` and `-=` swap, `*=` and `/=` swap"},
	{RemoveSelfAssignments, "`x op= y` becomes `x = y`"},
	{InvertBitwise, "`&` and `\\|` swap, `<<` and `>>` swap, `^` and `&^` become `&`"},
	{InvertBitwiseAssignments, "the same for `&=`, `\\|=`, `^=`, `&^=`, `<<=` and `>>=`"},
	{RemoveCalls, "a statement that only calls a function is removed, `panic` aside; only with `--include-mutators remove-calls` or in a package `--critical` names"},
	{ZeroReturns, "`return x, err` returns the zero values, such as `return 0, nil`, unless it returns them already; only with `--include-mutators zero-returns` or in a package `--critical` names"},
	{RemoveBlocks, "the body of an `if`, an `else`, a `for` or a case of a `switch` or a `select` is emptied, unless the function needs it to end; only with `--include-mutators remove-blocks` or in a package `--critical` names"},
	{RemoveAssignments, "an assignment such as `x = y`, `x += y` or `x++` is removed, unless it declares a variable or assigns only to `_`; only with `--include-mutators remove-assignments` or in a package `--critical` names"},
	{RemoveOperands, "`a && b` becomes `a` and `b`, the same for `\\|\\|`; the dropped operand still runs where it ran; only with `--include-mutators remove-operands`"},
	{ForceConditions, "the condition of an `if` or a case of a `switch` without a tag becomes `true` and `false`, and that of a `for` `false`, after it runs; only with `--include-mutators force-conditions`"},
	{RemoveNot, "`!x` becomes `x`; only with `--include-mutators remove-not`"},
	{InvertBooleans, "`true` becomes `false` and `false` becomes `true`, outside constant declarations and constant expressions; only with `--include-mutators invert-booleans`"},
	{ChangeNumbers, "a number literal becomes one more and one less, and a float other than zero `0.0`, outside constant declarations and constant expressions, unless its type cannot hold the value, `0` becomes `-1` or a divisor `1` becomes `0`; only with `--include-mutators change-numbers`"},
	{ChangeStrings, "a string literal on one line becomes `\"\"` and `\"\"` becomes `\"gomagi\"`, outside constant declarations, constant expressions, imports and struct tags; only with `--include-mutators change-strings`"},
	{RemoveStatements, "a `defer`, `go` or channel send statement is removed; only with `--include-mutators remove-statements`"},
	{NilErrors, "`return x, err` returns `nil` for the variable `err` of type `error`; only with `--include-mutators nil-errors`"},
	{ReplaceArithmetic, "`+`, `-`, `*`, `/` and `%` each become every other one, `%` only for integers, and the same for `+=` and the other assignments; only with `--include-mutators replace-arithmetic`"},
	{ReplaceComparisons, "`<`, `<=`, `>`, `>=`, `==` and `!=` each become every other one, for values that `<` compares; only with `--include-mutators replace-comparisons`"},
	{ReplaceBitwise, "`&`, `\\|`, `^` and `&^` each become every other one, and the same for `&=` and the other assignments; only with `--include-mutators replace-bitwise`"},
	{ForceLoops, "the condition of a `for` becomes `true`; a loop that then does not end stops as an endless loop; only with `--include-mutators force-loops`"},
	{RunNow, "`defer f()` and `go f()` call `f` at once, when the statement is on one line or calls a function literal with no arguments; only with `--include-mutators run-now`"},
	{BreakRanges, "a `range` loop stops before the body of its first iteration; only with `--include-mutators break-ranges`"},
	{ZeroFields, "the value of a keyed field of a struct or map literal becomes the zero value, unless it is one already or a mutant of `change-strings`, `invert-booleans` or `change-numbers` makes the field its zero value; only with `--include-mutators zero-fields`"},
	{NilContexts, "an argument of type `context.Context` becomes `nil`; only with `--include-mutators nil-contexts`"},
	{UnwrapErrors, "`%w` becomes `%v` in the format of a function named `Errorf`, so the error no longer wraps its cause; only with `--include-mutators unwrap-errors`"},
	{IgnoreRecovers, "`recover()` panics again with what it recovered, so the panic goes on; only with `--include-mutators ignore-recovers`"},
	{RemoveSelectCases, "a case of a `select` with two or more clauses is never chosen, and its `default` is removed, so the `select` waits; only with `--include-mutators remove-select-cases`"},
	{NegateConditions, "the condition of an `if` or a case of a `switch` without a tag, and that of a `for`, becomes its negation, `c` becoming `!(c)`, unless it is a comparison that `CONDITIONALS_NEGATION` already negates, such as `err == nil` or `n < 3` of integers; only with `--include-mutators negate-conditions`"},
	{TrueReturns, "`return x` of a function that returns one `bool` becomes `return true`, after `x` runs, unless `x` is `true` already; only with `--include-mutators true-returns`"},
	{DetachContexts, "an argument of type `context.Context` becomes `context.Background()`, so canceling the caller's context no longer reaches the call, unless the argument is `context.Background()` already; only with `--include-mutators detach-contexts`"},
	{RemoveLoopCtrl, "a `break` or a `continue` of a loop, without a label, is removed, unless nothing runs after the `continue` before the next iteration; only with `--include-mutators remove-loopctrl`"},
	{SwapMinMax, "`min` and `max` swap, the builtins with two arguments and `math.Min` and `math.Max`; only with `--include-mutators swap-min-max`"},
	{SwapCalls, "a call of the standard library calls another of the same signature. `strings.HasPrefix` and `strings.HasSuffix` become `strings.Contains`. In `strings` and `bytes`, each `Prefix` function swaps with its `Suffix` one (`TrimPrefix`, `CutPrefix`), and each `Index` function with its `LastIndex` one (`Index`, `IndexByte`, `IndexAny`). `strings.ToUpper` swaps with `strings.ToLower`, and `math.Floor` with `math.Ceil`; only with `--include-mutators swap-calls`"},
	{BufferChannels, "`make(chan T)` becomes `make(chan T, 1)`, so a send no longer waits for its receiver; only with `--include-mutators buffer-channels`"},
	{EmptyReturns, "a returned slice or map becomes an empty one that is not `nil`, unless it is empty and not `nil` already: an empty literal, a `make` of a map, or a `make` of a slice of length 0 without a capacity; only with `--include-mutators empty-returns`"},
}

// Shape is how a site is rewritten so that one compiled binary can switch
// between the original and each of its mutants at run time.
type Shape int

// The rewriting shapes. Each one keeps every operand evaluated exactly once
// and in the original order.
const (
	// ShapeOrdered rewrites x < y as a call to an ordered-comparison helper.
	ShapeOrdered Shape = iota + 1
	// ShapeEquality rewrites x == y as ((x == y) != switch), which needs no types.
	ShapeEquality
	// ShapeArithmetic rewrites x + y as a call to an arithmetic helper.
	ShapeArithmetic
	// ShapeIncDec rewrites x++ as a call that receives the address of x.
	ShapeIncDec
	// ShapeNegation rewrites -x as a call to a negation helper.
	ShapeNegation
	// ShapeLogical rewrites x && y as a call that receives y as a function,
	// so y is still evaluated only when the operator needs it.
	ShapeLogical
	// ShapeBranch rewrites break as if switch { continue } else { break }.
	ShapeBranch
	// ShapeAssign rewrites x += y as a call that receives the address of x.
	ShapeAssign
	// ShapeBitwise rewrites x & y or x << y as a call to a bitwise helper.
	ShapeBitwise
	// ShapeRemove rewrites a run of statements, a call statement f() or the
	// body of a block, as if !switch { f() }.
	ShapeRemove
	// ShapeReturn puts if switch { return zero values } before a return
	// statement.
	ShapeReturn
	// ShapeForce rewrites a boolean x as a call that returns x, or the
	// constant of the active mutant.
	ShapeForce
	// ShapeNot rewrites !x as a call that returns !x, or x with its mutant
	// active.
	ShapeNot
	// ShapeNumber rewrites a number literal as a call that returns it, or
	// it plus or minus one with a mutant active.
	ShapeNumber
	// ShapeString rewrites a string literal as a call that returns it, or
	// its replacement with its mutant active.
	ShapeString
	// ShapeNilError rewrites a returned error variable as a call that
	// returns it, or nil with its mutant active.
	ShapeNilError
	// ShapeZero rewrites a value as a call that returns it, or the zero
	// value of its type with its mutant active.
	ShapeZero
	// ShapeRepanic rewrites recover() as a call that returns its value, or
	// panics again with it with its mutant active.
	ShapeRepanic
	// ShapeRunNow rewrites a defer or go statement so that, with its mutant
	// active, it calls its function at once.
	ShapeRunNow
	// ShapeBreak puts if switch { break } at the start of a range body.
	ShapeBreak
	// ShapeDefault takes the default of a select away, so the select waits
	// for another case. It is always built alone.
	ShapeDefault
	// ShapeContext rewrites a context argument as a call that returns it,
	// nil or context.Background() with a mutant active.
	ShapeContext
	// ShapeMinMax rewrites min(a, b) or max(a, b) as a call that computes
	// one or the other.
	ShapeMinMax
	// ShapeCall rewrites the function f of a call f(...) as a call that
	// returns f, or the function of the active mutant.
	ShapeCall
	// ShapeBuffer gives make(chan T) a capacity after T that is 1 with its
	// mutant active and 0 without it.
	ShapeBuffer
	// ShapeEmpty rewrites a returned slice or map as a call that returns
	// it, or an empty one with its mutant active.
	ShapeEmpty
)

// Mutant is one replacement of one operator.
type Mutant struct {
	// ID is unique within a package and starts at 1; 0 selects no mutant.
	ID   int
	Kind Kind
	From token.Token
	To   token.Token
	// NotViable reports that the package does not compile with this mutant,
	// as found by type-checking it; such a mutant is never run.
	NotViable bool
	// Forced is the constant, true or false as Go source, a ShapeForce
	// mutant gives its site, or the Go source a separate build writes in
	// place of the site's expression, where Operand stands for that
	// expression as the file spells it.
	Forced string
}

// Site is one operator occurrence and the mutants that replace it.
type Site struct {
	Shape Shape
	Op    token.Token
	// Func holds the byte offsets of the top-level function declaration
	// around the site, or zeros outside one. A compile error that no site
	// spans, such as a missing return reported at the closing brace,
	// still points into it.
	Func [2]int
	// File is the absolute path of the source file.
	File string
	// Line and Column locate the operator, 1-based, in the original file.
	Line   int
	Column int
	// EndLine and EndColumn locate the exclusive end of the source span.
	EndLine, EndColumn int
	// AnchorLine and AnchorColumn locate the start of the statement, listed
	// directly in a block, that evaluates the site. Coverage profiles mark
	// statements, not every expression: the condition of a case clause or
	// the post statement of a for loop lies outside every counted block, but
	// the statement that holds it does not.
	AnchorLine   int
	AnchorColumn int
	// Body holds the line and column of the opening and the closing brace
	// of the loop body when the site is in the condition or the post
	// statement of a for loop, and zeros otherwise. Those run once per
	// iteration, as the body does, while the statement at the anchor runs
	// once per entry to the loop.
	Body [4]int
	// Loops holds the braces of the bodies of the loops in the top-level
	// function declaration around the site, function literals included,
	// as Body holds them, and the start and end of each statement whose
	// label a goto names. A mutant can make any of them endless, and they
	// run, while it is active, in the switched copy of the function, which
	// counts their iterations.
	Loops [][4]int
	// Start and End are byte offsets of the rewritten expression or
	// statement; OpOffset is the byte offset of the operator token.
	Start    int
	End      int
	OpOffset int
	// TypeArg is an explicit type argument for the helper when the operands
	// are untyped constants and inference alone would pick the wrong type.
	TypeArg string
	// Split is a second byte offset some shapes rewrite: the parentheses
	// of the function literal a ShapeRunNow site calls at once, the start
	// of the body of a ShapeBreak site and of the default clause of a
	// ShapeDefault site, whose OpOffset is the clause itself.
	Split int
	// Fallback reports that the site cannot be switched at run time (for
	// example it sits in a constant declaration) and each mutant must be
	// compiled on its own.
	Fallback bool
	// CheckEach reports that the compiler may reject a mutant the switched
	// binary would still run, so each mutant is type-checked first: the
	// operands are constants outside a constant context, which the compiler
	// folds, rejecting for example a negative constant capacity; or the
	// site is a shift assignment whose count may not be assignable to the
	// value, which removing the shift needs.
	CheckEach bool
	// Init reports that the site is in the initializer of a package
	// variable, outside any function literal. It runs when the package
	// initializes, before any test, and a coverage profile does not record
	// it, so every test covers it.
	Init bool
	// Constant reports that the site sits in a constant declaration or an
	// array length. Coverage never marks such a line, so every test is a
	// candidate to kill its mutants.
	Constant bool
	// State reports that the site is in a function that writes a package
	// variable, or calls one of its package that does. A process that
	// serves many runs keeps what earlier runs wrote there, so a mutant of
	// the site may fail a test in it that passes in a process of its own.
	State bool
	// Concat reports that the site is a string +=, whose only mutant is
	// the removal and whose helper takes strings.
	Concat bool
	// UintCount reports that the site is a shift whose count is a constant
	// the helper must take as a uint, as Go does: its default type, which
	// inference gives it, is no integer type, as of 2.0, or an int that
	// may not hold it.
	UintCount bool
	// Text and Replacement show a statement site and its mutant, such as
	// "Close()" and "removed", where an operator site shows its operators.
	Text, Replacement string
	// Zero is the list of the zero values a ShapeReturn site returns, or
	// the call a ShapeRunNow site on one line makes at once, as Go source.
	Zero string
	// Critical reports that the site is in a file Wanted.Critical accepts.
	Critical bool
	Mutants  []Mutant
}

// Change returns how a report shows m, a mutant of s: what the source has
// and what the mutant makes of it.
func (s *Site) Change(m Mutant) (from, to string) {
	if to, ok := s.valueChange(m); ok {
		return s.Text, to
	}
	switch {
	case s.Shape == ShapeString:
		return s.Text, shorten(m.Forced)
	case s.Shape == ShapeRemove || s.Shape == ShapeReturn || s.Shape == ShapeForce || s.Shape == ShapeNot || s.Shape == ShapeNilError || s.Shape >= ShapeZero:
		return s.Text, s.Replacement
	case s.Shape == ShapeNumber && m.To == token.ILLEGAL:
		return s.Text, "0.0"
	case s.Shape == ShapeNumber:
		return s.Text, s.Text + " " + m.To.String() + " 1"
	}
	return m.From.String(), m.To.String()
}

// valueChange returns what a report shows m, a mutant of s that replaces a
// value whose source s.Text holds, gives, and false for other mutants.
func (s *Site) valueChange(m Mutant) (string, bool) {
	switch {
	case s.Shape == ShapeContext && m.Kind == NilContexts:
		return "nil", true
	case s.Shape == ShapeContext:
		return "context.Background()", true
	case s.Shape == ShapeForce && m.Forced == Negated:
		return "!(" + s.Text + ")", true
	case s.Shape == ShapeForce && s.Replacement == "":
		return m.Forced, true
	}
	return "", false
}

// Wanted selects the kinds Find makes besides the ones it always makes.
type Wanted struct {
	// Optional names the Optional kinds to make in every file.
	Optional []Kind
	// Critical, when not nil, reports whether the file at an absolute path
	// is critical. In such a file Find makes the CriticalKinds as well
	// and marks every site Critical.
	Critical func(file string) bool
	// CriticalKinds lists the Optional kinds to make in a critical file:
	// those a run does not leave out.
	CriticalKinds []Kind
	// Disabled lists the kinds a run leaves out. Find still makes them, as
	// the caller drops them, but no longer leaves a mutant to them that
	// another kind would make the same.
	Disabled []Kind
}

// forFile returns the Optional kinds to make in file and whether it is
// critical.
func (w Wanted) forFile(file string) ([]Kind, bool) {
	if w.Critical == nil || !w.Critical(file) {
		return w.Optional, false
	}
	kinds := slices.Clone(w.Optional)
	for _, k := range w.CriticalKinds {
		if !slices.Contains(kinds, k) {
			kinds = append(kinds, k)
		}
	}
	return kinds, true
}

// Find returns the sites of every file in files, in source order, with
// mutant IDs numbered from 1. Generated files, cgo files and files with a
// //line directive are skipped. Of the Optional kinds it makes those kinds
// selects, so a run without them numbers its mutants as before.
func Find(fset *token.FileSet, files []*ast.File, info *types.Info, pkg *types.Package, kinds Wanted) []Site {
	var sites []Site
	writers := stateWriters(files, info)
	for _, file := range files {
		if ast.IsGenerated(file) || importsC(file) || hasLineDirective(fset, file) {
			continue
		}
		optional, critical := kinds.forFile(fset.Position(file.Package).Filename)
		f := finder{fset: fset, info: info, pkg: pkg, file: file, names: importNames(file, info), loops: map[*ast.FuncDecl][][4]int{}, optional: optional, disabled: kinds.Disabled}
		skip := ignored(fset, file)
		ast.PreorderStack(file, nil, func(n ast.Node, stack []ast.Node) bool {
			// An assignment is a site of its operator and a site of its
			// removal, which wraps the first; a condition is a site of its
			// operator and a site that forces it, which wraps the first.
			for _, find := range []func(ast.Node, []ast.Node) (Site, bool){f.site, f.assignment, f.forced, f.wrapped} {
				if site, ok := find(n, stack); ok && !skip(site.Line, site.OpOffset) {
					site.AnchorLine, site.AnchorColumn = f.anchor(first(n, stack))
					f.reorder(&site, n, stack)
					site.Fallback = site.Fallback || f.unevaluated(stack)
					site.Body = f.loopBody(n, stack)
					site.Init = packageInit(stack)
					site.State = inWriter(writers, stack)
					site.Func = f.enclosingFunc(stack)
					site.Loops = f.funcLoops(stack)
					site.Critical = critical
					sites = append(sites, site)
				}
			}
			return true
		})
	}
	sort.SliceStable(sites, func(i, j int) bool {
		if sites[i].File != sites[j].File {
			return sites[i].File < sites[j].File
		}
		return sites[i].OpOffset < sites[j].OpOffset
	})
	id := 0
	for i := range sites {
		for j := range sites[i].Mutants {
			id++
			sites[i].Mutants[j].ID = id
		}
	}
	return sites
}

// hasLineDirective reports whether file moves its positions with a //line
// or /*line comment. Positions would then name another file and line than
// the source gomagi rewrites, and coverage reports them there too.
func hasLineDirective(fset *token.FileSet, file *ast.File) bool {
	for _, g := range file.Comments {
		for _, c := range g.List {
			// //line is a directive only at the start of a line.
			text, block := strings.CutPrefix(c.Text, "/*line ")
			if !block {
				var line bool
				if text, line = strings.CutPrefix(c.Text, "//line "); !line || fset.PositionFor(c.Slash, false).Column != 1 {
					continue
				}
			}
			if namesLine(strings.TrimSuffix(text, "*/")) {
				return true
			}
		}
	}
	return false
}

// namesLine reports whether text, what follows the word line in a comment,
// ends in a colon and a line number, as the compiler asks of a directive.
// Any other comment that starts with the word moves no position.
func namesLine(text string) bool {
	i := strings.LastIndexByte(text, ':')
	if i < 0 {
		return false
	}
	n, err := strconv.Atoi(strings.TrimSpace(text[i+1:]))
	return err == nil && n > 0
}

// ignoreDirective is the comment that keeps gomagi away from code: at the
// end of a line it ignores the mutants of that line, and in the doc comment
// of a function it ignores the whole function. Text may follow it after a
// space, such as the reason.
const ignoreDirective = "//gomagi:ignore"

func directive(c *ast.Comment) bool {
	return c.Text == ignoreDirective || strings.HasPrefix(c.Text, ignoreDirective+" ")
}

// ignored reports, by line and byte offset, which positions of file an
// ignoreDirective covers.
func ignored(fset *token.FileSet, file *ast.File) func(line, offset int) bool {
	lines := map[int]bool{}
	for _, group := range file.Comments {
		for _, c := range group.List {
			if directive(c) {
				lines[fset.Position(c.Slash).Line] = true
			}
		}
	}
	funcs := ignoredFuncs(fset, file)
	return func(line, offset int) bool {
		if lines[line] {
			return true
		}
		for _, f := range funcs {
			if offset >= f[0] && offset < f[1] {
				return true
			}
		}
		return false
	}
}

// ignoredFuncs returns the byte ranges of the functions whose doc comment
// holds an ignoreDirective.
func ignoredFuncs(fset *token.FileSet, file *ast.File) [][2]int {
	var spans [][2]int
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Doc == nil || !slices.ContainsFunc(fn.Doc.List, directive) {
			continue
		}
		spans = append(spans, [2]int{fset.Position(fn.Pos()).Offset, fset.Position(fn.End()).Offset})
	}
	return spans
}

// Count returns the number of mutants across sites.
func Count(sites []Site) int {
	n := 0
	for i := range sites {
		n += len(sites[i].Mutants)
	}
	return n
}

type finder struct {
	fset  *token.FileSet
	info  *types.Info
	pkg   *types.Package
	file  *ast.File
	names map[string]string
	// vars holds what facts learned of the file's local variables.
	vars  *locals
	loops map[*ast.FuncDecl][][4]int
	// optional holds the Optional kinds to make, and disabled the kinds
	// the run leaves out.
	optional, disabled []Kind
}

func (f *finder) site(n ast.Node, stack []ast.Node) (Site, bool) {
	switch n := n.(type) {
	case *ast.BinaryExpr:
		return f.binary(n, stack)
	case *ast.UnaryExpr:
		if n.Op == token.NOT && slices.Contains(f.optional, RemoveNot) {
			return f.removeNot(n, stack)
		}
		if n.Op != token.SUB {
			return Site{}, false
		}
		// A key or a case that another one equals does not compile.
		if v := f.info.Types[n.X].Value; v != nil && f.otherCase(n, stack, v) {
			return Site{}, false
		}
		s := f.newSite(ShapeNegation, n.Op, n.Pos(), n.End(), n.OpPos)
		s.Mutants = []Mutant{{Kind: InvertNegatives, From: token.SUB, To: token.ADD}}
		f.constant(&s, n, stack)
		return s, true
	case *ast.IncDecStmt:
		s := f.newSite(ShapeIncDec, n.Tok, n.X.Pos(), n.End(), n.TokPos)
		s.Mutants = []Mutant{{Kind: IncrementDecrement, From: n.Tok, To: opposite(n.Tok)}}
		// The helper receives &x, and a map element has no address.
		s.Fallback = f.mapElement(n.X)
		return s, true
	case *ast.AssignStmt:
		s, ok := f.assign(n)
		if ok {
			f.dropFirst(&s, n, stack)
		}
		return s, ok
	case *ast.BranchStmt:
		return f.branch(n, stack)
	}
	return f.optionalSite(n, stack)
}

// optionalSite finds the site of n, with parents stack, that one of the
// Optional kinds f makes.
func (f *finder) optionalSite(n ast.Node, stack []ast.Node) (Site, bool) {
	switch n := n.(type) {
	case *ast.Ident:
		return f.identSite(n, stack)
	case *ast.BasicLit:
		return f.literalSite(n, stack)
	case *ast.CallExpr:
		return f.callSite(n)
	case ast.Stmt:
		return f.statementSite(n, stack)
	}
	return Site{}, false
}

// statementSite finds the site of the statement n, with parents stack,
// that one of the Optional kinds f makes.
func (f *finder) statementSite(n ast.Stmt, stack []ast.Node) (Site, bool) {
	switch n := n.(type) {
	case *ast.ExprStmt:
		if slices.Contains(f.optional, RemoveCalls) {
			return f.call(n, stack)
		}
	case *ast.ReturnStmt:
		if slices.Contains(f.optional, ZeroReturns) {
			return f.zeroReturn(n, stack)
		}
	case *ast.BlockStmt:
		if slices.Contains(f.optional, RemoveBlocks) {
			return f.bodyBlock(n, stack)
		}
	case *ast.CaseClause:
		if slices.Contains(f.optional, RemoveBlocks) {
			return f.caseBlock(n, n.Body, f.caseLabel(n.List), stack)
		}
	case *ast.DeferStmt, *ast.GoStmt, *ast.SendStmt:
		if slices.Contains(f.optional, RemoveStatements) {
			return f.statement(n, stack)
		}
	case *ast.CommClause:
		if slices.Contains(f.optional, RemoveBlocks) {
			label := "default:"
			if n.Comm != nil {
				label = "case " + shorten(f.source(n.Comm)) + ":"
			}
			return f.caseBlock(n, n.Body, label, stack)
		}
	}
	return Site{}, false
}

func (f *finder) mapElement(x ast.Expr) bool {
	index, ok := ast.Unparen(x).(*ast.IndexExpr)
	if !ok {
		return false
	}
	t := f.info.TypeOf(index.X)
	// A type parameter may stand for a map, as M ~map[string]int does.
	_, param := types.Unalias(t).(*types.TypeParam)
	_, isMap := t.Underlying().(*types.Map)
	return isMap || param
}

// callsRecover reports whether e calls the builtin recover outside a
// function literal of its own.
func (f *finder) callsRecover(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.CallExpr:
			if id, ok := ast.Unparen(n.Fun).(*ast.Ident); ok {
				if b, ok := f.info.Uses[id].(*types.Builtin); ok && b.Name() == "recover" {
					found = true
				}
			}
		}
		return !found
	})
	return found
}

func (f *finder) binary(n *ast.BinaryExpr, stack []ast.Node) (Site, bool) {
	// A union of a type constraint, such as int | float64, is no operation.
	if f.info.Types[n].IsType() {
		return Site{}, false
	}
	var s Site
	switch n.Op {
	case token.ADD, token.SUB, token.MUL, token.QUO, token.REM:
		if !arithmetic(f.info.TypeOf(n.X)) {
			return Site{}, false
		}
		s = f.newSite(ShapeArithmetic, n.Op, n.Pos(), n.End(), n.OpPos)
		s.Mutants = []Mutant{{Kind: ArithmeticBase, From: n.Op, To: arithmeticSwap[n.Op]}}
		// The compiler rejects a division by a constant zero, as x / 0 for
		// x * 0, which a helper would run and panic on.
		s.CheckEach = f.zeroInteger(n.Y)
	case token.LSS, token.LEQ, token.GTR, token.GEQ:
		s = f.newSite(ShapeOrdered, n.Op, n.Pos(), n.End(), n.OpPos)
		s.Mutants = []Mutant{
			{Kind: ConditionalsBoundary, From: n.Op, To: boundarySwap[n.Op]},
			{Kind: ConditionalsNegation, From: n.Op, To: negationSwap[n.Op]},
		}
	case token.EQL, token.NEQ:
		if f.orderedEquality(n) {
			s = f.newSite(ShapeOrdered, n.Op, n.Pos(), n.End(), n.OpPos)
			s.Mutants = []Mutant{{Kind: ConditionalsNegation, From: n.Op, To: negationSwap[n.Op]}}
			break
		}
		return f.boolean(n, stack, ShapeEquality, Mutant{Kind: ConditionalsNegation, From: n.Op, To: negationSwap[n.Op]}), true
	case token.LAND, token.LOR:
		return f.logical(n, stack)
	case token.AND, token.OR, token.XOR, token.AND_NOT, token.SHL, token.SHR:
		if !integer(f.info.TypeOf(n.X)) {
			return Site{}, false
		}
		s = f.newSite(ShapeBitwise, n.Op, n.Pos(), n.End(), n.OpPos)
		s.Mutants = []Mutant{{Kind: InvertBitwise, From: n.Op, To: bitwiseSwap[n.Op]}}
		s.UintCount = shift(n.Op) && f.uintCount(n.Y)
		if shift(n.Op) && f.info.Types[n.X].Value != nil && f.info.Types[n].Value == nil {
			// A constant shifted by a variable takes the type of its context,
			// which a helper call would not see: the count says nothing about
			// it, so the type is spelled out.
			f.nameResult(&s, n)
			return s, true
		}
	default:
		return Site{}, false
	}
	f.widenBinary(&s, n)
	f.dropSame(&s, n.X, n.Y, n.Op)
	f.dropTie(&s, n, stack)
	f.dropApart(&s, n, stack)
	f.constant(&s, n, stack)
	s.Fallback = s.Fallback || f.unfit(&s, n, stack)
	return s, len(s.Mutants) > 0
}

// unfit reports whether a helper cannot stand for the comparison n of site
// s though it compiles there.
func (f *finder) unfit(s *Site, n *ast.BinaryExpr, stack []ast.Node) bool {
	return f.definedBool(n, stack) || f.comparesBytes(s, n)
}

// comparesBytes reports whether s, the site of n, is an ordered comparison
// with a slice of bytes converted to a string on either side.
func (f *finder) comparesBytes(s *Site, n *ast.BinaryExpr) bool {
	return s.Shape == ShapeOrdered && (f.bytesAsString(n.X) || f.bytesAsString(n.Y))
}

// bytesAsString reports whether e converts a slice of bytes to a string.
// The compiler compares such a conversion without making the string, but
// makes it to pass it to a helper, so a test that counts allocations would
// fail with any mutant of the comparison.
func (f *finder) bytesAsString(e ast.Expr) bool {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok || len(call.Args) != 1 || !f.info.Types[call.Fun].IsType() {
		return false
	}
	to, isString := f.info.TypeOf(call.Fun).Underlying().(*types.Basic)
	from, isSlice := f.info.TypeOf(call.Args[0]).Underlying().(*types.Slice)
	return isString && to.Info()&types.IsString != 0 && isSlice && types.Identical(from.Elem().Underlying(), types.Typ[types.Byte])
}

// definedBool reports whether the comparison n takes a defined boolean
// type from the statement it stands in, as a < b does in a function that
// returns a type Flag bool, as a field of a struct literal or as an
// argument. A helper returns a bool, which is no Flag. An operand of && or
// || is converted with the expression around it.
func (f *finder) definedBool(n *ast.BinaryExpr, stack []ast.Node) bool {
	if !isComparison(n.Op) {
		return false
	}
	if b, ok := stack[len(stack)-1].(*ast.BinaryExpr); ok && (b.Op == token.LAND || b.Op == token.LOR) {
		return false
	}
	t := f.info.TypeOf(n)
	return t != nil && !untyped(t) && !types.Identical(types.Unalias(t), types.Typ[types.Bool])
}

// logical finds the mutant of an && or an ||.
func (f *finder) logical(n *ast.BinaryExpr, stack []ast.Node) (Site, bool) {
	if f.callsRecover(n.Y) {
		// The right operand runs inside a function literal once
		// rewritten, where recover returns nil.
		return Site{}, false
	}
	s := f.boolean(n, stack, ShapeLogical, Mutant{Kind: InvertLogical, From: n.Op, To: logicalSwap[n.Op]})
	if t := f.info.TypeOf(n); !s.Fallback && t != nil && !plainBool(t) {
		// The helper takes and returns bool: operands of a boolean type
		// of their own are converted to it, and the result back.
		f.nameResult(&s, n)
	}
	return s, true
}

// zeroInteger reports whether e is a constant zero of an integer type.
func (f *finder) zeroInteger(e ast.Expr) bool {
	tv := f.info.Types[e]
	if tv.Value == nil || tv.Type == nil {
		return false
	}
	// A type parameter of integers only divides by a constant zero no
	// more than an integer does.
	return integer(tv.Type) && zeroConstant(tv.Value)
}

// uintCount reports whether the shift count n is an untyped constant whose
// default type is no integer type or, where int has 32 bits, does not hold
// it.
func (f *finder) uintCount(n ast.Expr) bool {
	tv := f.info.Types[n]
	return tv.Value != nil && untyped(tv.Type) && (!integer(tv.Type) || !holdsValue(types.Typ[types.Int], tv.Value))
}

// boolean builds the site of an operator whose result is a boolean and
// whose rewriting names no type, so only a constant context stops it.
func (f *finder) boolean(n *ast.BinaryExpr, stack []ast.Node, shape Shape, m Mutant) Site {
	s := f.newSite(shape, n.Op, n.Pos(), n.End(), n.OpPos)
	s.Mutants = []Mutant{m}
	if constantContext(n, stack) {
		s.Fallback, s.Constant = true, true
	}
	return s
}

// nameResult spells the final type of n as the helper's type argument, or
// sends the site to the one-at-a-time path when the file cannot name it.
func (f *finder) nameResult(s *Site, n ast.Expr) {
	t := f.info.TypeOf(n)
	name, ok := f.typeName(t, n.Pos())
	if !ok || untyped(t) {
		s.Fallback = true
		return
	}
	s.TypeArg = name
}

// assignMutants returns the mutants that the assignment operator tok has
// on a variable of type t, nil when it has none.
func assignMutants(tok token.Token, t types.Type) []Mutant {
	remove := Mutant{Kind: RemoveSelfAssignments, From: tok, To: token.ASSIGN}
	switch {
	case tok == token.ADD_ASSIGN && (stringType(t) || joined(t)):
		return []Mutant{remove}
	case tok == token.REM_ASSIGN && integer(t):
		return []Mutant{remove}
	case assignSwap[tok] != token.ILLEGAL && arithmetic(t):
		return []Mutant{{Kind: InvertAssignments, From: tok, To: assignSwap[tok]}, remove}
	case bitwiseAssignSwap[tok] != token.ILLEGAL && integer(t):
		return []Mutant{{Kind: InvertBitwiseAssignments, From: tok, To: bitwiseAssignSwap[tok]}, remove}
	}
	return nil
}

// assign finds the mutants of an assignment with an operator, such as
// x += y: the inverted operator, and the plain assignment x = y.
func (f *finder) assign(n *ast.AssignStmt) (Site, bool) {
	if len(n.Lhs) != 1 {
		return Site{}, false
	}
	t := f.info.TypeOf(n.Lhs[0])
	ms := assignMutants(n.Tok, t)
	if ms == nil {
		return Site{}, false
	}
	ms = f.widenAssign(ms, n.Tok, t)
	s := f.newSite(ShapeAssign, n.Tok, n.Lhs[0].Pos(), n.End(), n.TokPos)
	s.Mutants = ms
	f.dropSame(&s, n.Lhs[0], n.Rhs[0], OperatorOf(n.Tok))
	s.Concat = n.Tok == token.ADD_ASSIGN && stringType(t)
	// x <<= n with n of another type has no x = n; the helper converts n,
	// which no source holds.
	shifts := n.Tok == token.SHL_ASSIGN || n.Tok == token.SHR_ASSIGN
	// x = y leaves an x that nothing else uses unused, and the switched
	// binary, which takes its address, would still compile; so would
	// x /= 0 for x *= 0.
	s.CheckEach = shifts || f.onlyUse(n.Lhs[0]) || f.zeroInteger(n.Rhs[0])
	s.UintCount = shifts && f.uintCount(n.Rhs[0])
	// The helper receives &x, and a map element has no address; no helper
	// takes a type parameter of numbers and strings.
	s.Fallback = f.mapElement(n.Lhs[0]) || joined(t)
	return s, true
}

// branch finds the mutant of an unlabeled break or continue. A break
// outside any loop has no continue to become, so it has no mutant.
func (f *finder) branch(n *ast.BranchStmt, stack []ast.Node) (Site, bool) {
	if n.Label != nil || (n.Tok != token.BREAK && n.Tok != token.CONTINUE) {
		return Site{}, false
	}
	if n.Tok == token.BREAK && !insideLoop(stack) {
		return Site{}, false
	}
	if n.Tok == token.CONTINUE && endsFunction(stack) {
		return Site{}, false
	}
	if endsIteration(stack) {
		return Site{}, false
	}
	if n.Tok == token.BREAK && f.onlyFlags(n, stack) {
		return Site{}, false
	}
	to := token.BREAK
	if n.Tok == token.BREAK {
		to = token.CONTINUE
	}
	s := f.newSite(ShapeBranch, n.Tok, n.Pos(), n.End(), n.TokPos)
	s.Mutants = []Mutant{{Kind: InvertLoopCtrl, From: n.Tok, To: to}}
	return s, true
}

// endsFunction reports whether the loop a continue in stack belongs to is
// a for without condition and without a break of its own, in a function
// with results. Such a loop ends the function, which needs no return after
// it; a break in it, mutated or switched, would make the function need one.
// A break inside a switch or a select of the loop leaves that statement
// and not the loop.
func endsFunction(stack []ast.Node) bool {
	for i, n := range slices.Backward(stack) {
		switch n := n.(type) {
		case *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
			return false
		case *ast.ForStmt:
			label := ""
			if i > 0 {
				if l, ok := stack[i-1].(*ast.LabeledStmt); ok && l.Stmt == n {
					label = l.Label.Name
				}
			}
			return n.Cond == nil && !breaks(n, label) && hasResults(stack[:i])
		case *ast.FuncLit, *ast.FuncDecl:
			return false
		}
	}
	return false
}

// breaks reports whether a break refers to loop, whose label is label or
// empty: an unlabeled break outside any nested loop, switch or select, or a
// break that names the label. A break that names an inner statement leaves
// loop running, so loop still ends its function.
func breaks(loop *ast.ForStmt, label string) bool {
	found := false
	var visit func(n ast.Node, nested bool)
	visit = func(n ast.Node, nested bool) {
		ast.Inspect(n, func(c ast.Node) bool {
			switch c := c.(type) {
			case *ast.BranchStmt:
				if c.Tok == token.BREAK && ((c.Label == nil && !nested) || (c.Label != nil && c.Label.Name == label)) {
					found = true
				}
			case *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
				if c != n {
					visit(c, true)
					return false
				}
			case *ast.FuncLit:
				return false
			}
			return true
		})
	}
	visit(loop.Body, false)
	return found
}

// hasResults reports whether the innermost function in stack returns values.
func hasResults(stack []ast.Node) bool {
	for _, n := range slices.Backward(stack) {
		switch n := n.(type) {
		case *ast.FuncLit:
			return n.Type.Results != nil && len(n.Type.Results.List) > 0
		case *ast.FuncDecl:
			return n.Type.Results != nil && len(n.Type.Results.List) > 0
		}
	}
	return false
}

// insideLoop reports whether the innermost function around the end of stack
// has a for statement around it.
func insideLoop(stack []ast.Node) bool {
	for _, n := range slices.Backward(stack) {
		switch n.(type) {
		case *ast.ForStmt, *ast.RangeStmt:
			return true
		case *ast.FuncLit, *ast.FuncDecl:
			return false
		}
	}
	return false
}

// folded reports whether a constant expression of type t that stack leads to
// must stay one the compiler works out, though a call could stand there.
// With a constant size the compiler can keep the array of a make off the
// heap, and a helper there would allocate with no mutant active; a size
// below zero does not compile. A type parameter may stand for a float
// type, whose operands a helper would round first.
func (f *finder) folded(t types.Type, stack []ast.Node) bool {
	_, param := types.Unalias(t).(*types.TypeParam)
	return param || f.sizesMake(stack)
}

// sizesMake reports whether the expression that stack leads to is, or is
// part of, a length or a capacity given to make.
func (f *finder) sizesMake(stack []ast.Node) bool {
	for _, node := range slices.Backward(stack) {
		switch p := node.(type) {
		case *ast.ParenExpr, *ast.BinaryExpr, *ast.UnaryExpr:
		case *ast.CallExpr:
			// A conversion of a constant is a constant too.
			if tv, ok := f.info.Types[p.Fun]; ok && tv.IsType() {
				continue
			}
			id, ok := ast.Unparen(p.Fun).(*ast.Ident)
			if !ok {
				return false
			}
			b, ok := f.info.Uses[id].(*types.Builtin)
			return ok && b.Name() == "make"
		default:
			return false
		}
	}
	return false
}

// constant decides how a site whose operands are all constants is handled:
// inside a constant context it cannot hold a call, elsewhere the helper needs
// the constant's final type spelled out.
func (f *finder) constant(s *Site, n ast.Expr, stack []ast.Node) {
	operand := n
	if b, ok := n.(*ast.BinaryExpr); ok && s.Shape == ShapeOrdered {
		operand = b.X
	}
	if tv, ok := f.info.Types[n]; !ok || tv.Value == nil {
		return
	}
	if constantContext(n, stack) || f.fixedAbove(n, stack) {
		s.Fallback, s.Constant = true, true
		return
	}
	t, ok := f.finalType(s, n, operand, stack)
	// A constant shift or bitwise operation may take a float type from its
	// context, as 1 << 10 does in a map[string]float64; only integers have
	// a helper for it.
	if !ok || untyped(t) || (s.Shape == ShapeBitwise && !integer(t)) {
		// An operand that does not fit its type may not fit under a
		// mutant either, as the 128 of -128 in an int8.
		s.Fallback, s.CheckEach = true, !ok
		return
	}
	if f.folded(t, stack) {
		s.Fallback, s.CheckEach = true, true
		return
	}
	// The compiler evaluates a constant expression exactly and rounds only
	// its result; a helper would round each float operand first, so 0.1 +
	// 0.2 would differ from 0.3 with no mutant active.
	if operable(t, types.IsFloat|types.IsComplex) {
		s.Fallback = true
		return
	}
	name, ok := f.typeName(t, n.Pos())
	if !ok {
		s.Fallback = true
		return
	}
	if !f.mutantsFit(s, n, t, stack) {
		// The expression around computes exactly, and only its result must
		// fit: (200 - 100) / 2 is a uint8 with + as well, though 300 is not.
		// The type check still sees each mutant: one whose whole expression
		// leaves the type does not compile.
		s.Fallback, s.CheckEach = true, true
		return
	}
	s.TypeArg = name
	s.CheckEach = true
}

// nested reports whether the node with parents stack is an operand of a
// larger constant expression.
func (f *finder) nested(stack []ast.Node) bool {
	if len(stack) == 0 {
		return false
	}
	e, ok := stack[len(stack)-1].(ast.Expr)
	return ok && f.info.Types[e].Value != nil
}

// mutantsFit reports whether the value of the constant expression n, with
// parents stack, under each mutant of s fits the integer type t, which the
// helper computes it in. It matters only inside a larger constant
// expression, whose value the compiler would still compute exactly. A type
// that is no integer has no range to leave, and a division by zero is left
// to the type check.
func (f *finder) mutantsFit(s *Site, n ast.Expr, t types.Type, stack []ast.Node) bool {
	if !f.nested(stack) {
		return true
	}
	basic, ok := t.Underlying().(*types.Basic)
	if !ok || basic.Info()&types.IsInteger == 0 {
		return true
	}
	values, ok := f.mutated(s, n)
	if !ok {
		return false
	}
	lo, hi := intRange(basic, true)
	in := span{lo: lo, hi: hi, unsigned: constant.Sign(lo) == 0}
	for _, v := range values {
		if v == nil || !in.holds(v) || !f.aboveFits(n, v, stack, in) {
			return false
		}
	}
	return true
}

// span is the range of an integer type.
type span struct {
	lo, hi   constant.Value
	unsigned bool
}

// holds reports whether v is an integer of the range.
func (r span) holds(v constant.Value) bool {
	return v.Kind() == constant.Int && !constant.Compare(v, token.LSS, r.lo) && !constant.Compare(v, token.GTR, r.hi)
}

// whole returns the integer constant of e, and nil for any other: a
// constant written as a float computes exactly in the source, where 5 / 2.0
// is 2.5, and as an integer in the helper's type.
func (f *finder) whole(e ast.Expr) constant.Value {
	if v := f.info.Types[e].Value; v != nil && v.Kind() == constant.Int {
		return v
	}
	return nil
}

// mutated returns the value of the constant n under each mutant of s, nil
// for one too large to compute, and false when an operand of n is no
// integer constant, so the helper has no value the source is sure to give.
func (f *finder) mutated(s *Site, n ast.Expr) ([]constant.Value, bool) {
	values := make([]constant.Value, len(s.Mutants))
	switch n := n.(type) {
	case *ast.UnaryExpr:
		x := f.whole(n.X)
		if x == nil {
			return nil, false
		}
		for i, m := range s.Mutants {
			values[i] = constant.UnaryOp(m.To, x, 0)
		}
	case *ast.BinaryExpr:
		x, y := f.whole(n.X), f.whole(n.Y)
		if x == nil || y == nil {
			return nil, false
		}
		for i, m := range s.Mutants {
			values[i], _ = folded(x, OperatorOf(m.To), y)
		}
	default:
		return nil, false
	}
	return values, true
}

// aboveFits reports whether, with the constant n holding v, every
// expression around n that takes its type from the same context still has
// a value of the range in. Those run in the helper's type once n is a
// helper call: ((50 - 10) * 5) / 5 is a uint8 with + as well, 60, and its
// product with 5 on the way, 300, is not.
func (f *finder) aboveFits(n ast.Expr, v constant.Value, stack []ast.Node, in span) bool {
	child := n
	for _, parent := range slices.Backward(stack) {
		e, ok := parent.(ast.Expr)
		if !ok || f.info.Types[e].Value == nil || !passesType(e, child) {
			return true
		}
		if v, ok = f.around(e, child, v, in); !ok || !in.holds(v) {
			return false
		}
		child = e
	}
	return true
}

// around returns the value of the constant e when its operand child holds
// v, and false when it has none that both the helper's result and the
// source give: a zero divisor panics in the one and does not compile in
// the other, and an operand written as a float divides exactly in the
// source alone.
func (f *finder) around(e ast.Expr, child ast.Expr, v constant.Value, in span) (constant.Value, bool) {
	switch p := e.(type) {
	case *ast.UnaryExpr:
		if p.Op == token.XOR && in.unsigned {
			// The complement of an unsigned value has the bits of its type.
			return constant.BinaryOp(in.hi, token.XOR, v), true
		}
		return constant.UnaryOp(p.Op, v, 0), true
	case *ast.BinaryExpr:
		x, y := v, v
		if child == p.X {
			y = f.whole(p.Y)
		} else {
			x = f.whole(p.X)
		}
		if x == nil || y == nil || (constant.Sign(y) == 0 && (p.Op == token.QUO || p.Op == token.REM)) {
			return nil, false
		}
		return folded(x, p.Op, y)
	}
	return v, true
}

// folded returns x op y for integer constants, and false for a shift by a
// count too large to compute. A division by zero and an operator that is
// no arithmetic give x: the type check sees to the one, and the other
// leaves the range as it was.
func folded(x constant.Value, op token.Token, y constant.Value) (constant.Value, bool) {
	switch op {
	case token.ADD, token.SUB, token.MUL, token.AND, token.OR, token.XOR, token.AND_NOT:
		return constant.BinaryOp(x, op, y), true
	case token.QUO, token.REM:
		if constant.Sign(y) == 0 {
			return x, true
		}
		if op == token.QUO {
			op = token.QUO_ASSIGN
		}
		return constant.BinaryOp(x, op, y), true
	case token.SHL, token.SHR:
		count, exact := constant.Uint64Val(y)
		if !exact || count > 512 {
			return nil, false
		}
		return constant.Shift(x, op, uint(count)), true
	default:
		return x, true
	}
}

// finalType returns the type the helper of the constant site s at n
// computes in, from operand or, for an operand nested in a larger constant
// expression, from that expression. It reports false when an operand does
// not fit that type: the helper takes the operands in it, and 1<<31 + 1<<31
// does not fit a uint32 that (1<<31 + 1<<31) >> 1 does.
func (f *finder) finalType(s *Site, n, operand ast.Expr, stack []ast.Node) (types.Type, bool) {
	t := f.info.TypeOf(operand)
	if s.Shape == ShapeOrdered {
		return t, true
	}
	if untyped(t) {
		return f.nestedType(n, stack), true
	}
	return t, !integer(t) || holds(n, t, f.info, false)
}

// nestedType returns the integer type that the constant n, an operand
// inside a larger constant expression, takes from that expression's context,
// or n's own untyped type when there is none. go/types records the final
// type only on the outermost node of a constant expression. Once n is a
// helper call, the expression around it is computed at run time in that
// type rather than exactly, so every value the expression holds, from the
// leaves up, must fit the type, and an int or uint must fit in 32 bits, as
// on 32-bit platforms; with one that does not, the result would wrap where
// the compiler's did not.
func (f *finder) nestedType(n ast.Expr, stack []ast.Node) types.Type {
	own := f.info.TypeOf(n)
	child := ast.Node(n)
	for _, parent := range slices.Backward(stack) {
		e, ok := parent.(ast.Expr)
		if !ok {
			return own
		}
		if !passesType(e, child) {
			return own
		}
		tv, ok := f.info.Types[e]
		if !ok || tv.Value == nil {
			return own
		}
		if !untyped(tv.Type) {
			if !integer(tv.Type) || !holds(e, tv.Type, f.info, true) {
				return own
			}
			return tv.Type
		}
		child = e
	}
	return own
}

// passesType reports whether parent hands the type it takes from its
// context down to its operand child, as arithmetic and bitwise operators do
// and a comparison or a shift count does not.
func passesType(parent ast.Expr, child ast.Node) bool {
	switch p := parent.(type) {
	case *ast.ParenExpr:
		return true
	case *ast.UnaryExpr:
		return p.Op == token.SUB || p.Op == token.ADD || p.Op == token.XOR
	case *ast.BinaryExpr:
		return !isComparison(p.Op) && (!shift(p.Op) || child == p.X)
	}
	return false
}

// holds reports whether the integer values of the constant expression root
// and of its operands, but a shift count, fit the integer type t; deep, at
// every level of root, with int, uint and uintptr taken as 32 bits wide.
func holds(root ast.Expr, t types.Type, info *types.Info, deep bool) bool {
	b, ok := t.Underlying().(*types.Basic)
	if !ok {
		return false
	}
	lo, hi := intRange(b, deep)
	fits := func(e ast.Expr) bool {
		v := info.Types[e].Value
		if v == nil {
			return true
		}
		v = constant.ToInt(v)
		return v.Kind() == constant.Int && !constant.Compare(v, token.LSS, lo) && !constant.Compare(v, token.GTR, hi)
	}
	var visit func(e ast.Expr, depth int) bool
	visit = func(e ast.Expr, depth int) bool {
		if !fits(e) {
			return false
		}
		if !deep && depth == 1 {
			return true
		}
		switch x := e.(type) {
		case *ast.ParenExpr:
			return visit(x.X, depth)
		case *ast.UnaryExpr:
			return visit(x.X, depth+1)
		case *ast.BinaryExpr:
			return visit(x.X, depth+1) && (shift(x.Op) || visit(x.Y, depth+1))
		}
		return true
	}
	return visit(root, 0)
}

// intRange returns the least and the greatest value of the integer type b,
// taking int, uint and uintptr as 32 bits wide when narrow is set and as 64
// otherwise.
func intRange(b *types.Basic, narrow bool) (lo, hi constant.Value) {
	bits := map[types.BasicKind]uint{types.Int8: 8, types.Uint8: 8, types.Int16: 16, types.Uint16: 16, types.Int32: 32, types.Uint32: 32, types.Int64: 64, types.Uint64: 64}[b.Kind()]
	if bits == 0 {
		bits = 64
		if narrow {
			bits = 32
		}
	}
	one := constant.MakeInt64(1)
	if b.Info()&types.IsUnsigned != 0 {
		return constant.MakeInt64(0), constant.BinaryOp(constant.Shift(one, token.SHL, bits), token.SUB, one)
	}
	half := constant.Shift(one, token.SHL, bits-1)
	return constant.UnaryOp(token.SUB, half, 0), constant.BinaryOp(half, token.SUB, one)
}

// typeName spells t as it must appear in this file, or reports false when the
// file cannot name it (an unexported type of another package, or a package
// the file does not import).
func (f *finder) typeName(t types.Type, pos token.Pos) (string, bool) {
	ok := f.visible(t, pos)
	name := types.TypeString(t, func(p *types.Package) string {
		if p == f.pkg {
			return ""
		}
		local, imported := f.names[p.Path()]
		if !imported {
			ok = false
		}
		return local
	})
	return name, ok
}

// visible reports whether every name that spells t means at pos what it
// means at package level: no local variable or type hides a type of the
// package, a predeclared type or the name of an imported package, as a
// range variable called index hides the type index in sergi/go-diff.
func (f *finder) visible(t types.Type, pos token.Pos) bool {
	scope := f.pkg.Scope().Innermost(pos)
	if scope == nil {
		return true
	}
	same := func(name string, want func(types.Object) bool) bool {
		_, obj := scope.LookupParent(name, pos)
		return obj != nil && want(obj)
	}
	ok := true
	seen := map[types.Type]bool{}
	var walk func(t types.Type)
	walk = func(t types.Type) {
		if !ok || t == nil || seen[t] {
			return
		}
		seen[t] = true
		switch t := t.(type) {
		case *types.Basic:
			ok = same(t.Name(), func(o types.Object) bool { return o == types.Universe.Lookup(t.Name()) })
		case *types.Named:
			ok = f.spelled(t.Obj(), same)
			for a := range t.TypeArgs().Types() {
				walk(a)
			}
		case *types.Alias:
			ok = f.spelled(t.Obj(), same)
			for a := range t.TypeArgs().Types() {
				walk(a)
			}
		case *types.TypeParam:
			ok = same(t.Obj().Name(), func(o types.Object) bool { return o == t.Obj() })
		case *types.Map:
			walk(t.Key())
			walk(t.Elem())
		case interface{ Elem() types.Type }:
			// A pointer, slice, array or channel.
			walk(t.Elem())
		}
	}
	walk(t)
	return ok
}

// spelled reports whether obj, a named type, is spelled at the position
// same looks from by its own name, or by the local name of its package.
func (f *finder) spelled(obj *types.TypeName, same func(string, func(types.Object) bool) bool) bool {
	switch {
	case obj.Pkg() == nil:
		return same(obj.Name(), func(o types.Object) bool { return o == obj })
	case obj.Pkg() == f.pkg:
		return same(obj.Name(), func(o types.Object) bool { return o == obj })
	case !obj.Exported():
		// A type another package does not export, which a result of its
		// function can have, has no name here.
		return false
	}
	local, imported := f.names[obj.Pkg().Path()]
	if !imported {
		return false
	}
	if local == "" {
		// A dot import spells the type by its own name.
		return same(obj.Name(), func(o types.Object) bool { return o == obj })
	}
	return same(local, func(o types.Object) bool {
		p, isPkg := o.(*types.PkgName)
		return isPkg && p.Imported() == obj.Pkg()
	})
}

// anchor returns the position of the innermost statement around n that sits
// directly in a statement list. A site outside any function, such as a
// package-level variable, anchors at itself.
func (f *finder) anchor(n ast.Node, stack []ast.Node) (int, int) {
	path := append(slices.Clip(stack), n)
	for i := len(path) - 1; i > 0; i-- {
		stmt, ok := path[i].(ast.Stmt)
		if !ok {
			continue
		}
		switch stmt.(type) {
		case *ast.CaseClause, *ast.CommClause:
			continue
		}
		switch parent := path[i-1].(type) {
		case *ast.CommClause:
			// The send or receive of a case is no statement of its body:
			// coverage counts the body alone, so the select is the anchor.
			if parent.Comm == stmt {
				continue
			}
			p := f.fset.Position(stmt.Pos())
			return p.Line, p.Column
		case *ast.BlockStmt, *ast.CaseClause:
			p := f.fset.Position(stmt.Pos())
			return p.Line, p.Column
		}
	}
	p := f.fset.Position(n.Pos())
	return p.Line, p.Column
}

// first returns, for n with parents stack, the node whose statement
// coverage marks it: the first statement of a block or a case clause,
// which runs only when the body does, and n itself otherwise.
func first(n ast.Node, stack []ast.Node) (ast.Node, []ast.Node) {
	switch b := n.(type) {
	case *ast.BlockStmt:
		if len(b.List) > 0 {
			return b.List[0], append(slices.Clip(stack), n)
		}
	case *ast.CaseClause:
		if len(b.Body) > 0 {
			return b.Body[0], append(slices.Clip(stack), n)
		}
	case *ast.CommClause:
		if len(b.Body) > 0 {
			return b.Body[0], append(slices.Clip(stack), n)
		}
	}
	return n, stack
}

// packageInit reports whether stack leads to a package variable's
// initializer without passing through a function literal.
func packageInit(stack []ast.Node) bool {
	if len(stack) < 2 {
		return false
	}
	decl, ok := stack[1].(*ast.GenDecl)
	if !ok || decl.Tok != token.VAR {
		return false
	}
	return !slices.ContainsFunc(stack[2:], func(n ast.Node) bool {
		_, ok := n.(*ast.FuncLit)
		return ok
	})
}

// loopBody returns the positions of the braces of the body of the for loop
// whose condition or post statement holds n, or zeros.
func (f *finder) loopBody(n ast.Node, stack []ast.Node) [4]int {
	path := append(slices.Clip(stack), n)
	for i := len(path) - 2; i >= 0; i-- {
		if _, ok := path[i].(*ast.FuncLit); ok {
			return [4]int{}
		}
		loop, ok := path[i].(*ast.ForStmt)
		if !ok {
			continue
		}
		if child := path[i+1]; child == loop.Cond || child == loop.Post {
			open, closing := f.fset.Position(loop.Body.Lbrace), f.fset.Position(loop.Body.Rbrace)
			return [4]int{open.Line, open.Column, closing.Line, closing.Column}
		}
		return [4]int{}
	}
	return [4]int{}
}

// JumpTarget reports whether only a goto can name the label of n: break
// and continue name the label of a for, switch or select statement, which
// a goto seldom does. The statement of such a label starts a block of its
// own in a coverage profile, so how often control came to it is known. A
// label without a statement has no block, and does not count.
func JumpTarget(n *ast.LabeledStmt) bool {
	switch n.Stmt.(type) {
	case *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
		return false
	case *ast.EmptyStmt:
		// A label before a closing brace: a profile has no block for it.
		return false
	}
	return true
}

// funcLoops returns the braces of the loop bodies of the top-level function
// declaration in stack, with the statements a goto can come back to, or
// nil.
func (f *finder) funcLoops(stack []ast.Node) [][4]int {
	for _, n := range stack {
		fn, ok := n.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if loops, ok := f.loops[fn]; ok {
			return loops
		}
		var loops [][4]int
		ast.Inspect(fn, func(n ast.Node) bool {
			var body *ast.BlockStmt
			switch n := n.(type) {
			case *ast.ForStmt:
				body = n.Body
			case *ast.RangeStmt:
				body = n.Body
			case *ast.LabeledStmt:
				// A goto to the label makes a loop of what follows it.
				if JumpTarget(n) {
					from, to := f.fset.Position(n.Stmt.Pos()), f.fset.Position(n.Stmt.End())
					loops = append(loops, [4]int{from.Line, from.Column, to.Line, to.Column})
				}
			}
			if body != nil {
				open, closing := f.fset.Position(body.Lbrace), f.fset.Position(body.Rbrace)
				loops = append(loops, [4]int{open.Line, open.Column, closing.Line, closing.Column})
			}
			return true
		})
		f.loops[fn] = loops
		return loops
	}
	return nil
}

// enclosingFunc returns the byte offsets of the top-level function
// declaration in stack, or zeros.
func (f *finder) enclosingFunc(stack []ast.Node) [2]int {
	for _, n := range stack {
		if fn, ok := n.(*ast.FuncDecl); ok {
			return [2]int{f.fset.Position(fn.Pos()).Offset, f.fset.Position(fn.End()).Offset}
		}
	}
	return [2]int{}
}

func (f *finder) newSite(shape Shape, op token.Token, start, end, opPos token.Pos) Site {
	p := f.fset.Position(opPos)
	last := f.fset.Position(end)
	return Site{
		Shape:     shape,
		Op:        op,
		File:      p.Filename,
		Line:      p.Line,
		Column:    p.Column,
		Start:     f.fset.Position(start).Offset,
		End:       last.Offset,
		EndLine:   last.Line,
		EndColumn: last.Column,
		OpOffset:  p.Offset,
	}
}

// constantContext reports whether n sits where Go requires a constant: a
// constant declaration or the length of an array type.
func constantContext(n ast.Node, stack []ast.Node) bool {
	for i, parent := range stack {
		switch p := parent.(type) {
		case *ast.GenDecl:
			if p.Tok == token.CONST {
				return true
			}
		case *ast.ArrayType:
			child := n
			if i+1 < len(stack) {
				child = stack[i+1]
			}
			if p.Len != nil && child == p.Len {
				return true
			}
		}
	}
	return false
}

// arithmetic reports whether t supports + - * / as numbers. Strings are
// excluded because only + is defined on them, and so is a type parameter
// whose constraint allows a string, as ~int | ~string does.
func arithmetic(t types.Type) bool {
	return operable(t, types.IsNumeric)
}

// integer reports whether t supports % and the bitwise operators: an
// integer type, or a type parameter whose constraint holds integer types
// only, which ~int | ~float64 does not.
func integer(t types.Type) bool {
	return operable(t, types.IsInteger)
}

// operable reports whether t is a basic type with the property want, or a
// type parameter whose constraint holds such types only.
func operable(t types.Type, want types.BasicInfo) bool {
	switch u := t.Underlying().(type) {
	case *types.Basic:
		return u.Info()&want != 0
	case *types.Interface:
		_, isParam := t.(*types.TypeParam)
		return isParam && holdsOnly(u, want)
	}
	return false
}

// holdsOnly reports whether the type set of the constraint iface holds
// types with the property want only. The set is the intersection of the
// embedded elements, so one element of such types only is enough.
func holdsOnly(iface *types.Interface, want types.BasicInfo) bool {
	for e := range iface.EmbeddedTypes() {
		if termsHold(e, want) {
			return true
		}
	}
	return false
}

// termsHold reports whether every type an element of a constraint allows,
// a union, a type or an interface, has the property want.
func termsHold(t types.Type, want types.BasicInfo) bool {
	if union, ok := t.(*types.Union); ok {
		for term := range union.Terms() {
			if !termsHold(term.Type(), want) {
				return false
			}
		}
		return union.Len() > 0
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		return u.Info()&want != 0
	case *types.Interface:
		return holdsOnly(u, want)
	}
	return false
}

// joined reports whether t is a type parameter whose constraint allows
// strings beside numbers, or strings alone: + joins them, and x += y has
// only the mutant x = y.
func joined(t types.Type) bool {
	_, param := t.(*types.TypeParam)
	return param && !operable(t, types.IsNumeric) && operable(t, types.IsNumeric|types.IsString)
}

func stringType(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsString != 0
}

func untyped(t types.Type) bool {
	b, ok := t.(*types.Basic)
	return ok && b.Info()&types.IsUntyped != 0
}

func shift(op token.Token) bool {
	return op == token.SHL || op == token.SHR
}

func importsC(file *ast.File) bool {
	for _, spec := range file.Imports {
		if spec.Path.Value == `"C"` {
			return true
		}
	}
	return false
}

// importNames maps each import path of file to the name the file uses for it.
func importNames(file *ast.File, info *types.Info) map[string]string {
	names := make(map[string]string, len(file.Imports))
	for _, spec := range file.Imports {
		pkgName := info.PkgNameOf(spec)
		if pkgName == nil || pkgName.Name() == "_" {
			continue
		}
		name := pkgName.Name()
		if name == "." {
			name = ""
		}
		names[pkgName.Imported().Path()] = name
	}
	return names
}

func opposite(t token.Token) token.Token {
	if t == token.INC {
		return token.DEC
	}
	return token.INC
}

var arithmeticSwap = map[token.Token]token.Token{
	token.ADD: token.SUB,
	token.SUB: token.ADD,
	token.MUL: token.QUO,
	token.QUO: token.MUL,
	token.REM: token.MUL,
}

var boundarySwap = map[token.Token]token.Token{
	token.LSS: token.LEQ,
	token.LEQ: token.LSS,
	token.GTR: token.GEQ,
	token.GEQ: token.GTR,
}

var negationSwap = map[token.Token]token.Token{
	token.LSS: token.GEQ,
	token.LEQ: token.GTR,
	token.GTR: token.LEQ,
	token.GEQ: token.LSS,
	token.EQL: token.NEQ,
	token.NEQ: token.EQL,
}

var logicalSwap = map[token.Token]token.Token{
	token.LAND: token.LOR,
	token.LOR:  token.LAND,
}

var bitwiseSwap = map[token.Token]token.Token{
	token.AND:     token.OR,
	token.OR:      token.AND,
	token.XOR:     token.AND,
	token.AND_NOT: token.AND,
	token.SHL:     token.SHR,
	token.SHR:     token.SHL,
}

var assignSwap = map[token.Token]token.Token{
	token.ADD_ASSIGN: token.SUB_ASSIGN,
	token.SUB_ASSIGN: token.ADD_ASSIGN,
	token.MUL_ASSIGN: token.QUO_ASSIGN,
	token.QUO_ASSIGN: token.MUL_ASSIGN,
}

var bitwiseAssignSwap = map[token.Token]token.Token{
	token.AND_ASSIGN:     token.OR_ASSIGN,
	token.OR_ASSIGN:      token.AND_ASSIGN,
	token.XOR_ASSIGN:     token.AND_ASSIGN,
	token.AND_NOT_ASSIGN: token.AND_ASSIGN,
	token.SHL_ASSIGN:     token.SHR_ASSIGN,
	token.SHR_ASSIGN:     token.SHL_ASSIGN,
}

// listed reports whether n, a statement whose parents are stack, is one of
// a list of statements, where another statement can go before it or a
// block around it: not the init or post statement of a for, if or switch.
func listed(n ast.Stmt, stack []ast.Node) bool {
	if len(stack) == 0 {
		return false
	}
	switch p := stack[len(stack)-1].(type) {
	case *ast.BlockStmt, *ast.CaseClause, *ast.LabeledStmt:
		return true
	case *ast.CommClause:
		return p.Comm != n
	}
	return false
}

// call finds the mutant that removes n, a statement that only calls a
// function. A call of the builtin panic keeps its place: the function may
// need it to end.
func (f *finder) call(n *ast.ExprStmt, stack []ast.Node) (Site, bool) {
	call, ok := ast.Unparen(n.X).(*ast.CallExpr)
	if !ok || !listed(n, stack) {
		return Site{}, false
	}
	if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok {
		if _, builtin := f.info.Uses[id].(*types.Builtin); builtin && id.Name == "panic" {
			return Site{}, false
		}
	}
	s := f.newSite(ShapeRemove, token.ILLEGAL, n.Pos(), n.End(), n.Pos())
	s.Text, s.Replacement = shorten(types.ExprString(call.Fun))+"()", "removed"
	if len(call.Args) > 0 {
		s.Text = shorten(types.ExprString(call.Fun)) + "(...)"
	}
	s.Mutants = []Mutant{{Kind: RemoveCalls}}
	return s, true
}

// bodyBlock finds the mutant that empties b, the body or the else of an if
// statement or the body of a loop. A loop ends its function, or does not,
// whatever its body holds, as the statements of the body stay in the
// source.
func (f *finder) bodyBlock(b *ast.BlockStmt, stack []ast.Node) (Site, bool) {
	if len(stack) == 0 {
		return Site{}, false
	}
	var head string
	mayEnd, loop := false, true
	switch p := stack[len(stack)-1].(type) {
	case *ast.IfStmt:
		mayEnd, loop = p.Else != nil, false
		head = "else"
		if p.Body == b {
			head = "if " + shorten(types.ExprString(p.Cond))
		}
	case *ast.ForStmt:
		head = "for"
		switch {
		case p.Init != nil || p.Post != nil:
			head = "for " + shorten(f.source(p.Init)+"; "+f.source(p.Cond)+"; "+f.source(p.Post))
		case p.Cond != nil:
			head = "for " + shorten(types.ExprString(p.Cond))
		}
	case *ast.RangeStmt:
		head = "for range " + shorten(types.ExprString(p.X))
		if p.Key != nil {
			vars := types.ExprString(p.Key)
			if p.Value != nil {
				vars += ", " + types.ExprString(p.Value)
			}
			head = "for " + shorten(vars+" "+p.Tok.String()+" range "+types.ExprString(p.X))
		}
	default:
		return Site{}, false
	}
	if !f.removable(b.List, append(slices.Clip(stack), b), mayEnd, stack) || (loop && onlyLoopControl(b.List)) {
		return Site{}, false
	}
	s := f.block(b.List)
	s.Text, s.Replacement = head+" { … }", head+" {}"
	return s, true
}

// assignment finds the mutant that removes n, an assignment or an increment
// or decrement statement in a list of statements. A short variable
// declaration declares what later statements use, and an assignment to
// blanks only changes nothing but by its calls, so both stay.
func (f *finder) assignment(n ast.Node, stack []ast.Node) (Site, bool) {
	if !slices.Contains(f.optional, RemoveAssignments) {
		return Site{}, false
	}
	stmt, ok := n.(ast.Stmt)
	if !ok || !removableAssignment(stmt) || !listed(stmt, stack) {
		return Site{}, false
	}
	s := f.newSite(ShapeRemove, token.ILLEGAL, stmt.Pos(), stmt.End(), stmt.Pos())
	s.Text, s.Replacement = shorten(f.source(stmt)), "removed"
	s.Mutants = []Mutant{{Kind: RemoveAssignments}}
	return s, true
}

// removableAssignment reports whether REMOVE_ASSIGNMENTS removes stmt: an
// increment, a decrement or an assignment that is not a short variable
// declaration and assigns to something other than _.
func removableAssignment(stmt ast.Stmt) bool {
	switch stmt := stmt.(type) {
	case *ast.IncDecStmt:
		return true
	case *ast.AssignStmt:
		if stmt.Tok == token.DEFINE {
			return false
		}
		return slices.ContainsFunc(stmt.Lhs, func(e ast.Expr) bool {
			id, ok := ast.Unparen(e).(*ast.Ident)
			return !ok || id.Name != "_"
		})
	}
	return false
}

// onlyLoopControl reports whether list, a loop body, holds only an
// unlabeled break or continue. INVERT_LOOPCTRL changes a break already,
// and an emptied body does what a continue does.
func onlyLoopControl(list []ast.Stmt) bool {
	if len(list) != 1 {
		return false
	}
	br, ok := list[0].(*ast.BranchStmt)
	return ok && br.Label == nil && (br.Tok == token.BREAK || br.Tok == token.CONTINUE)
}

// redeclaresHeader reports whether a short variable declaration listed in
// body names a variable that the header of clause declares: the receive of
// a select clause or the variable of a type switch. In the clause's own
// scope it assigns that variable; inside a block around body it would
// declare another.
func redeclaresHeader(clause ast.Node, body []ast.Stmt, stack []ast.Node) bool {
	names := map[string]bool{}
	var header ast.Stmt
	switch c := clause.(type) {
	case *ast.CommClause:
		header = c.Comm
	case *ast.CaseClause:
		if len(stack) >= 2 {
			if ts, ok := stack[len(stack)-2].(*ast.TypeSwitchStmt); ok {
				header = ts.Assign
			}
		}
	}
	if a, ok := header.(*ast.AssignStmt); ok && a.Tok == token.DEFINE {
		for _, e := range a.Lhs {
			if id, ok := e.(*ast.Ident); ok {
				names[id.Name] = true
			}
		}
	}
	return slices.ContainsFunc(body, func(st ast.Stmt) bool {
		for l, ok := st.(*ast.LabeledStmt); ok; l, ok = st.(*ast.LabeledStmt) {
			st = l.Stmt
		}
		a, ok := st.(*ast.AssignStmt)
		return ok && a.Tok == token.DEFINE && slices.ContainsFunc(a.Lhs, func(e ast.Expr) bool {
			id, ok := e.(*ast.Ident)
			return ok && names[id.Name]
		})
	})
}

// caseBlock finds the mutant that empties body, the statements of clause,
// a clause of a switch or a select shown as label.
func (f *finder) caseBlock(clause ast.Node, body []ast.Stmt, label string, stack []ast.Node) (Site, bool) {
	if len(body) == 0 || len(stack) < 2 || !f.removable(body, append(slices.Clip(stack), clause), true, stack[:len(stack)-1]) || redeclaresHeader(clause, body, stack) {
		return Site{}, false
	}
	last := body[len(body)-1]
	for {
		// A label on the fallthrough keeps it the last statement.
		l, ok := last.(*ast.LabeledStmt)
		if !ok {
			break
		}
		last = l.Stmt
	}
	if br, ok := last.(*ast.BranchStmt); ok && br.Tok == token.FALLTHROUGH {
		return Site{}, false
	}
	s := f.block(body)
	s.Text, s.Replacement = label+" …", label
	return s, true
}

// caseLabel shows the clause of a switch whose expressions are list.
func (f *finder) caseLabel(list []ast.Expr) string {
	if list == nil {
		return "default:"
	}
	exprs := make([]string, len(list))
	for i, e := range list {
		exprs[i] = types.ExprString(e)
	}
	return "case " + shorten(strings.Join(exprs, ", ")) + ":"
}

// source prints n, a statement of one line such as the init of a for
// loop, as Go source, or nothing for nil.
func (f *finder) source(n ast.Node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	if err := printer.Fprint(&b, f.fset, n); err != nil {
		return ""
	}
	return lineBreaks.ReplaceAllString(b.String(), " ")
}

// lineBreaks matches a line break and the indentation around it.
var lineBreaks = regexp.MustCompile(`[ \t]*\n\s*`)

// removable reports whether the statements list, with parents stack, can
// be removed. An empty list cannot, nor one call or one assignment, which
// REMOVE_CALLS or REMOVE_ASSIGNMENTS removes already. When the holder of list, the statement held ends in,
// may end its function (an if with an else, or a switch), a list that
// ends the way a function must end stays unless the holder is followed
// by another statement.
func (f *finder) removable(list []ast.Stmt, stack []ast.Node, mayEnd bool, held []ast.Node) bool {
	if len(list) == 0 {
		return false
	}
	if call, ok := list[0].(*ast.ExprStmt); ok && len(list) == 1 && slices.Contains(f.optional, RemoveCalls) {
		if _, ok := f.call(call, stack); ok {
			return false
		}
	}
	if len(list) == 1 && slices.Contains(f.optional, RemoveAssignments) && removableAssignment(list[0]) {
		return false
	}
	return !mayEnd || !terminates(list) || !lastInList(held)
}

// block makes the site that removes list. It sits at the first statement,
// so coverage counts the runs of the body and not of the statement around
// it, and a report points at the code the mutant removes.
func (f *finder) block(list []ast.Stmt) Site {
	s := f.newSite(ShapeRemove, token.ILLEGAL, list[0].Pos(), list[len(list)-1].End(), list[0].Pos())
	s.Mutants = []Mutant{{Kind: RemoveBlocks}}
	return s
}

// lastInList reports whether the statement stack ends in, with the if
// statements of an else chain and the labels around it, is the last of a
// list of statements. Outside a list it reports true.
func lastInList(stack []ast.Node) bool {
	i := len(stack) - 1
	for i > 0 {
		switch p := stack[i-1].(type) {
		case *ast.IfStmt:
			if p.Else != stack[i] {
				return true
			}
		case *ast.LabeledStmt:
		case *ast.BlockStmt:
			return lastStmt(p.List) == stack[i] && !loopBody(p, stack[:i-1])
		case *ast.CaseClause:
			return lastStmt(p.Body) == stack[i]
		case *ast.CommClause:
			return lastStmt(p.Body) == stack[i]
		default:
			return true
		}
		i--
	}
	return true
}

// loopBody reports whether block is the body of the loop that stack ends
// in. A function never ends in the last statement of such a body: a loop
// with a condition or a range is followed by another statement, and one
// without ends the function whatever it holds.
func loopBody(block *ast.BlockStmt, stack []ast.Node) bool {
	if len(stack) == 0 {
		return false
	}
	switch p := stack[len(stack)-1].(type) {
	case *ast.ForStmt:
		return p.Body == block
	case *ast.RangeStmt:
		return p.Body == block
	}
	return false
}

// terminates reports whether list may end in a terminating statement, as
// the Go specification defines it. A loop, a switch or a select counts,
// whatever it holds, so a doubt keeps the block.
func terminates(list []ast.Stmt) bool {
	last := lastStmt(list)
	if last == nil {
		return false
	}
	switch n := last.(type) {
	case *ast.LabeledStmt:
		return terminates([]ast.Stmt{n.Stmt})
	case *ast.ReturnStmt:
		return true
	case *ast.BranchStmt:
		return n.Tok == token.GOTO
	case *ast.ExprStmt:
		call, ok := ast.Unparen(n.X).(*ast.CallExpr)
		if !ok {
			return false
		}
		id, ok := ast.Unparen(call.Fun).(*ast.Ident)
		return ok && id.Name == "panic"
	case *ast.BlockStmt:
		return terminates(n.List)
	case *ast.IfStmt:
		return n.Else != nil && terminates(n.Body.List) && terminates([]ast.Stmt{n.Else})
	case *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
		return true
	}
	return false
}

// lastStmt returns the last statement of list that is not empty, as the Go
// specification counts it for a terminating statement, or nil.
func lastStmt(list []ast.Stmt) ast.Stmt {
	for _, st := range slices.Backward(list) {
		if _, empty := st.(*ast.EmptyStmt); !empty {
			return st
		}
	}
	return nil
}

// zeroReturn finds the mutant that makes n return the zero values of its
// function's results. A function without results has none, a return of
// zero values already would not change, and a result type the file cannot
// spell leaves the statement alone.
func (f *finder) zeroReturn(n *ast.ReturnStmt, stack []ast.Node) (Site, bool) {
	sig := f.signature(stack)
	if sig == nil || sig.Results().Len() == 0 || !listed(n, stack) || f.allZero(n.Results, sig.Results()) {
		return Site{}, false
	}
	if len(n.Results) == 0 && f.untouched(sig.Results()) {
		return Site{}, false
	}
	code := make([]string, 0, sig.Results().Len())
	shown := make([]string, 0, sig.Results().Len())
	for v := range sig.Results().Variables() {
		name, ok := f.typeName(v.Type(), n.Pos())
		if !ok {
			return Site{}, false
		}
		code = append(code, zeroOf(name))
		shown = append(shown, zeroText(v.Type(), name))
	}
	s := f.newSite(ShapeReturn, token.RETURN, n.Pos(), n.End(), n.Pos())
	s.Zero = strings.Join(code, ", ")
	s.Text, s.Replacement = "return", "return "+strings.Join(shown, ", ")
	if len(n.Results) > 0 {
		exprs := make([]string, len(n.Results))
		for i, e := range n.Results {
			exprs[i] = types.ExprString(e)
		}
		s.Text = "return " + shorten(strings.Join(exprs, ", "))
	}
	s.Mutants = []Mutant{{Kind: ZeroReturns}}
	return s, true
}

// signature returns the signature of the innermost function in stack, nil
// outside one.
func (f *finder) signature(stack []ast.Node) *types.Signature {
	for _, n := range slices.Backward(stack) {
		switch n := n.(type) {
		case *ast.FuncLit:
			if sig, ok := f.info.TypeOf(n).(*types.Signature); ok {
				return sig
			}
			return nil
		case *ast.FuncDecl:
			if fn, ok := f.info.Defs[n.Name].(*types.Func); ok {
				return fn.Signature()
			}
			return nil
		}
	}
	return nil
}

// untouched reports whether no statement writes the named results and
// nothing takes their address, so they hold their zero values at every
// return without values.
func (f *finder) untouched(results *types.Tuple) bool {
	l := f.facts()
	for v := range results.Variables() {
		if l.written[v] || l.exposed[v] {
			return false
		}
	}
	return true
}

// allZero reports whether results, one per result of the function, are
// each the zero value: a constant zero, false or empty string, nil, or an
// empty composite literal of a struct or array.
func (f *finder) allZero(results []ast.Expr, want *types.Tuple) bool {
	if len(results) != want.Len() {
		return false
	}
	for i, e := range results {
		if !f.zeroValue(e, want.At(i).Type()) {
			return false
		}
	}
	return true
}

// zeroValue reports whether assigning e to a value of type dst gives its zero.
func (f *finder) zeroValue(e ast.Expr, dst types.Type) bool {
	tv := f.info.Types[e]
	if tv.IsNil() || f.zeroVariable(e, dst) {
		return true
	}
	// Boxing a concrete zero gives the interface a dynamic type.
	if _, param := types.Unalias(dst).(*types.TypeParam); !param && types.IsInterface(dst) {
		return false
	}
	if tv.Value != nil {
		return zeroConstant(tv.Value)
	}
	lit, ok := ast.Unparen(e).(*ast.CompositeLit)
	if !ok || len(lit.Elts) != 0 || tv.Type == nil {
		return false
	}
	switch tv.Type.Underlying().(type) {
	case *types.Struct, *types.Array:
		return true
	default:
		return false
	}
}

// zeroConstant reports whether v is the zero value of its kind.
func zeroConstant(v constant.Value) bool {
	switch v.Kind() {
	case constant.Bool:
		return !constant.BoolVal(v)
	case constant.String:
		return constant.StringVal(v) == ""
	case constant.Int, constant.Float, constant.Complex:
		return constant.Sign(constant.Real(v)) == 0 && constant.Sign(constant.Imag(v)) == 0
	case constant.Unknown:
	}
	return false
}

// zeroOf is code for the zero value of the type spelled name: the element
// of an empty array of it. It names no builtin, as *new(T) does, which a
// parameter called new would take the place of, and adds no function
// literal, which would cost the inlining of the function it is in.
func zeroOf(name string) string {
	return "[1]" + name + "{}[0]"
}

// zeroText shows the zero value of t, spelled name, as a person writes it.
func zeroText(t types.Type, name string) string {
	switch u := t.Underlying().(type) {
	case *types.Basic:
		switch {
		case u.Info()&types.IsBoolean != 0:
			return "false"
		case u.Info()&types.IsString != 0:
			return `""`
		case u.Info()&types.IsNumeric != 0:
			return "0"
		}
		return "nil"
	case *types.Struct, *types.Array:
		return name + "{}"
	case *types.Interface:
		if _, param := t.(*types.TypeParam); param {
			return "*new(" + name + ")"
		}
	}
	return "nil"
}

// shorten cuts text that a report line shows to at most 40 characters.
func shorten(text string) string {
	if r := []rune(text); len(r) > 40 {
		return string(r[:39]) + "…"
	}
	return text
}

// yes and no are true and false as Apply writes them: a comparison of
// constants, which a parameter or a variable called true or false cannot
// take the place of.
const (
	yes = "(0 == 0)"
	no  = "(0 != 0)"
)

// Operand stands in Mutant.Forced for the site's expression, which Apply
// copies from the source byte for byte, line breaks and raw strings
// included.
const Operand = "\x00"

// Apply returns source with m applied at s, as one-at-a-time builds and
// type checks compile it: the operator token replaced by the mutant's. A
// binary expression is written as ((x) op (y)), since the new operator may
// bind more or less tightly than the old one: a || b && c is a || (b && c),
// not the (a || b) && c that mutating a && b && c means. A removed call,
// or the statements of a removed block, go inside an if that never runs,
// and a return of zero values goes in one that always does, before the
// return it replaces. A forced boolean x becomes ((x) || yes) or
// ((x) && no), so x still runs, and a removed ! becomes a space. No line
// moves.
func Apply(source []byte, s *Site, m Mutant) []byte {
	if s.Shape == ShapeRemove {
		return slices.Concat(source[:s.Start], []byte("if "+no+" { "), source[s.Start:s.End], []byte(" }"), source[s.End:])
	}
	if s.Shape == ShapeReturn {
		return slices.Concat(source[:s.Start], []byte("if "+yes+" { return "+s.Zero+" }; "), source[s.Start:])
	}
	if s.Shape == ShapeForce {
		// The condition still runs, as it does in the switched binary, and
		// what it declares stays used.
		if m.Forced == Negated {
			return slices.Concat(source[:s.Start], []byte("(!("), source[s.Start:s.End], []byte("))"), source[s.End:])
		}
		op := " && " + no + ")"
		if m.Forced == "true" {
			op = " || " + yes + ")"
		}
		return slices.Concat(source[:s.Start], []byte("(("), source[s.Start:s.End], []byte(")"+op), source[s.End:])
	}
	if s.Shape == ShapeNot {
		return slices.Concat(source[:s.OpOffset], []byte(" "), source[s.OpOffset+1:])
	}
	if out, ok := applyReplaced(source, s, m); ok {
		return out
	}
	if s.Shape == ShapeNumber && m.To == token.ILLEGAL {
		return slices.Concat(source[:s.Start], []byte("0.0"), source[s.End:])
	}
	if s.Shape == ShapeNumber {
		return slices.Concat(source[:s.Start], []byte("("), source[s.Start:s.End], []byte(" "+m.To.String()+" 1)"), source[s.End:])
	}
	from := s.Op.String()
	opEnd := s.OpOffset + len(from)
	out := make([]byte, 0, len(source)+8)
	if !binary(s.Shape) {
		out = append(out, source[:s.OpOffset]...)
		out = append(out, m.To.String()...)
		return append(out, source[opEnd:]...)
	}
	out = append(out, source[:s.Start]...)
	out = append(out, "(("...)
	out = append(out, source[s.Start:s.OpOffset]...)
	out = append(out, ")"+m.To.String()+"("...)
	out = append(out, source[opEnd:s.End]...)
	out = append(out, "))"...)
	return append(out, source[s.End:]...)
}

// applyReplaced returns source with m, a mutant of s, applied when s is of
// a shape that replaces a value, a call or a statement, and false for the
// shapes that change a number or an operator.
func applyReplaced(source []byte, s *Site, m Mutant) ([]byte, bool) {
	switch s.Shape {
	case ShapeString, ShapeNilError, ShapeZero, ShapeRepanic, ShapeContext, ShapeCall, ShapeEmpty:
		replacement := s.Replacement
		if m.Forced != "" {
			replacement = strings.Replace(m.Forced, Operand, string(source[s.Start:s.End]), 1)
		}
		// return(x) keeps a space between return and the func that
		// replaces (x).
		if s.Start > 0 && identByte(source[s.Start-1]) && replacement != "" && identByte(replacement[0]) {
			replacement = " " + replacement
		}
		return slices.Concat(source[:s.Start], []byte(replacement), source[s.End:]), true
	case ShapeRunNow:
		return slices.Concat(source[:s.Start], bytes.Repeat([]byte(" "), s.OpOffset-s.Start), source[s.OpOffset:]), true
	case ShapeBreak:
		return slices.Concat(source[:s.Split], []byte("break; "), source[s.Split:]), true
	case ShapeDefault:
		// A receive from a nil channel is never chosen, and the statements
		// of the default stay, with the variables, labels and imports that
		// only they use.
		return slices.Concat(source[:s.OpOffset], []byte(neverChosen), source[s.OpOffset+len("default"):]), true
	case ShapeMinMax:
		// min and max have the same length.
		return slices.Concat(source[:s.Start], []byte(m.Forced), source[s.Start+len(m.Forced):]), true
	case ShapeBuffer:
		return slices.Concat(source[:s.Split], []byte(", 1"), source[s.Split:]), true
	default:
		// Apply changes the shapes of numbers and operators itself.
		return nil, false
	}
}

// neverChosen is the case that takes the place of the default of a select
// in a separate build: a receive from the nil channel an array holds. It
// names nothing that the code around it could declare again, as nil is.
const neverChosen = "case <-([1]chan struct{}{}[0])"

// binary reports whether sites of shape are binary expressions.
func binary(shape Shape) bool {
	return slices.Contains([]Shape{ShapeOrdered, ShapeEquality, ShapeArithmetic, ShapeLogical, ShapeBitwise}, shape)
}

// isComparison reports whether op compares its operands.
func isComparison(op token.Token) bool {
	return slices.Contains([]token.Token{token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ}, op)
}

// identByte reports whether b can be part of an identifier or a keyword,
// so two such bytes side by side join into one token.
func identByte(b byte) bool {
	return b == '_' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}
