// Package flowtranslate verifies Flow handlers against the
// AP1-D straight-line subset and extracts ordered site
// manifests (ADR-0019 (a′)). Default-deny: anything not
// explicitly accepted is rejected with a diagnostic (never a
// guess, never silent acceptance).
//
// Accepted (and ONLY this):
//
//   - Handler shape: `func(ctx <sdk>.Run, in I) (O, error)`
//     (named package-level func or registration literal; first
//     param is the ctx carrier, last result is error).
//   - Straight-line statements: assignments/decls with pure
//     RHS, inc/dec, blank assigns, type assertions/conversions.
//   - The single error pattern: `if IDENT != nil { return ... }`
//     (IDENT an in-scope error var; body ONLY returns; no else).
//   - Terminal `return ...` (pure values).
//   - Verb calls: Load/LoadAs/Tx/TxAs/TxApproval/TxApprovalAs/
//     Effect/Wait/Sleep under the sdk qualifier (ctx arg MUST
//     be the ctx param ident; site MUST be a string literal or
//     Site("...")); cap/signal args are idents or literals
//     (not resolved — runtime-bound).
//   - Verb-fn literals ONLY as direct Load/Tx-family fn args;
//     their bodies are straight-line + err-return with method
//     calls allowed ONLY on the callback's first param (the
//     provided DB/reader handle); no nested verbs, no nested
//     func literals.
//   - Same-file plain helper funcs (no methods): inlined
//     recursively (acyclic, depth ≤ 8); helper bodies satisfy
//     the full subset (verbs inside helpers extract IN ORDER).
//   - Calls to allowlisted pure builtins/stdlib (PureCalls):
//     builtins append/len/cap/copy/make/new/delete/complex/
//     real/imag/clear/min/max; fmt Sprintf/Errorf/Sprint;
//     encoding/json Marshal/Unmarshal; strings/strconv/time
//     PURE members (no Now/Since/Until/Sleep/Tick — time
//     reads are nondeterministic; durations + Parse/Format ok).
//   - Idents resolving to params/locals/predeclared/allowlisted
//     packages/the sdk qualifier. Package vars, methods (except
//     callback-handle methods), and cross-file helpers: REJECT.
//
// Rejected (each with a diagnostic + a fixture): if (beyond
// err-return), for/range, switch/select, goto/labels, go/defer,
// panic/recover, func literals (beyond verb-fn args),
// methods, map iteration is impossible (no range), unallowlisted
// calls, foreign ctx args, non-literal sites, duplicate sites,
// verbs inside verb-fns, recursive helpers, cross-file helpers.
//
// The manifest (flow + handler + ordered sites + fingerprint)
// is checked in / embedded; CI re-extraction must reproduce it
// byte-identically (fidelity gate). The runtime trusts the
// manifest for replay cursors (it cannot re-parse source).
package flowtranslate

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
)

// SubsetVersion pins the accepted-subset rules (a rule change
// bumps this and invalidates old manifests — never silently).
const SubsetVersion = "flowtranslate/v1"

// Site is one definition-ordered verb site. Cap pins the Effect
// capability ID, Signal pins the Wait signal name, Approval pins
// the TxApproval approval signal (all resolved to literals at
// build time; the runtime enforces the pins — a site can never
// switch capabilities/signals/approvals across turns, v3 §20.8).
type Site struct {
	Name     string `json:"name"`
	Verb     string `json:"verb"` // Load, Tx, Effect, Wait, Sleep
	Cap      string `json:"capability,omitempty"`
	Signal   string `json:"signal,omitempty"`
	Approval string `json:"approval,omitempty"`
}

// Manifest is the extracted order manifest for one Flow.
type Manifest struct {
	Flow        string `json:"flow"`
	Handler     string `json:"handler"` // func name or literal@file:line
	Sites       []Site `json:"sites"`
	Fingerprint string `json:"fingerprint"`
	Subset      string `json:"subset"`
}

// FingerprintOf hashes the canonical manifest content.
func FingerprintOf(flow, handler string, sites []Site) string {
	raw, _ := json.Marshal(struct {
		Subset  string `json:"subset"`
		Flow    string `json:"flow"`
		Handler string `json:"handler"`
		Sites   []Site `json:"sites"`
	}{SubsetVersion, flow, handler, sites})
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// Diagnostic is one subset rejection (fail closed, with fix).
type Diagnostic struct {
	File string
	Line int
	Rule string
	Msg  string
	Fix  string
}

func (d Diagnostic) Error() string {
	return fmt.Sprintf("%s:%d [%s] %s (fix: %s)", d.File, d.Line, d.Rule, d.Msg, d.Fix)
}

// PureCalls allowlists pure deterministic calls (package →
// member set; "" package = builtins). Anything called that is
// not here, a verb, or a same-file helper is rejected.
var PureCalls = map[string]map[string]bool{
	"": { // builtins
		"append": true, "len": true, "cap": true, "copy": true,
		"make": true, "new": true, "delete": true, "complex": true,
		"real": true, "imag": true, "clear": true, "min": true, "max": true,
	},
	"fmt":           {"Sprintf": true, "Errorf": true, "Sprint": true, "Sprintln": true},
	"encoding/json": {"Marshal": true, "Unmarshal": true},
	"strings":       {"Contains": true, "HasPrefix": true, "HasSuffix": true, "Split": true, "Join": true, "ToLower": true, "ToUpper": true, "TrimSpace": true, "Replace": true, "ReplaceAll": true, "Fields": true, "EqualFold": true},
	"strconv":       {"Itoa": true, "Atoi": true, "FormatInt": true, "FormatFloat": true, "ParseInt": true, "ParseFloat": true, "Quote": true},
	"time": {"Parse": true, "Date": true,
		"Nanosecond": true, "Microsecond": true, "Millisecond": true,
		"Second": true, "Minute": true, "Hour": true},
	"encoding/hex":    {"EncodeToString": true, "DecodeString": true},
	"encoding/base64": {"EncodeToString": true, "DecodeString": true},
}

// ConvTargets admits single-arg conversions inside allowlisted
// packages (time.Duration(x) — pure). Deliberately a CLOSED set:
// a TitleCase heuristic would admit time.Since(t) (reads the
// clock — nondeterministic) disguised as a conversion.
var ConvTargets = map[string]map[string]bool{
	"time": {"Duration": true, "Time": true, "Month": true, "Weekday": true},
}

// verbNames recognized under the sdk qualifier.
var verbNames = map[string]bool{
	"Load": true, "LoadAs": true, "Tx": true, "TxAs": true,
	"TxApproval": true, "TxApprovalAs": true,
	"Effect": true, "Wait": true, "Sleep": true,
}

// verbOf normalizes typed forms to base verbs.
func verbOf(name string) string {
	switch name {
	case "LoadAs":
		return "Load"
	case "TxAs":
		return "Tx"
	case "TxApproval", "TxApprovalAs":
		return "TxApproval"
	}
	return name
}

// sdkPath is the Miniapp SDK import path (qualifier-resolved).
const sdkPath = "github.com/PithomLabs/miniapp-studio/sdk"

// Translate finds Flow registrations in files under srcDir and
// verifies + extracts each handler (named func or literal).
func Translate(srcDir string, files []string) ([]Manifest, error) {
	var out []Manifest
	for _, rel := range files {
		if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, filepath.Join(srcDir, rel), nil, 0)
		if err != nil {
			return nil, Diagnostic{File: rel, Rule: "flow/parse",
				Msg: fmt.Sprintf("unparseable Go file: %v", err), Fix: "submit compiling source"}
		}
		qual := sdkQualifier(f)
		if qual == "" {
			continue // no sdk import → no Flow registrations
		}
		if qual == "." {
			return nil, Diagnostic{File: rel, Rule: "flow/import",
				Msg: "dot-imported sdk hides Flow registrations", Fix: "import the sdk qualified"}
		}
		ms, err := translateFile(fset, f, rel, qual)
		if err != nil {
			return nil, err
		}
		out = append(out, ms...)
	}
	return out, nil
}

// TranslateSource verifies one source string (tests + tooling
// that already holds the text).
func TranslateSource(rel, src string) ([]Manifest, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, rel, []byte(src), 0)
	if err != nil {
		return nil, Diagnostic{File: rel, Rule: "flow/parse",
			Msg: fmt.Sprintf("unparseable Go file: %v", err), Fix: "submit compiling source"}
	}
	qual := sdkQualifier(f)
	if qual == "" {
		return nil, nil
	}
	if qual == "." {
		return nil, Diagnostic{File: rel, Rule: "flow/import",
			Msg: "dot-imported sdk hides Flow registrations", Fix: "import the sdk qualified"}
	}
	return translateFile(fset, f, rel, qual)
}

// selectorOf unwraps IndexExpr/IndexListExpr (explicit type
// args: sdk.Flow[I, O](...) has the same meaning as the inferred
// form — unwrapping keeps one code path for both).
func selectorOf(e ast.Expr) *ast.SelectorExpr {
	for {
		switch t := e.(type) {
		case *ast.SelectorExpr:
			return t
		case *ast.IndexExpr:
			e = t.X
		case *ast.IndexListExpr:
			e = t.X
		default:
			return nil
		}
	}
}

// sdkQualifier resolves the local name of the sdk import (""
func sdkQualifier(f *ast.File) string {
	for _, imp := range f.Imports {
		if strings.Trim(imp.Path.Value, `"`) == sdkPath {
			if imp.Name != nil {
				return imp.Name.Name
			}
			return "sdk"
		}
	}
	return ""
}

// signalDecl is one statically-resolved NewSignal/Approval
// declaration (same-file doctrine — decls must live in the same
// file as the Flow that waits on them, like handlers/helpers).
type signalDecl struct {
	name       string
	isApproval bool
	hasMode    bool // signals: Once()/Repeat() present
	hasExp     bool // Expires(d) or NoExpiry() present
	hasFunc    bool // Authorize()/BindTo()/bare-func opt present
}

// collectSignalDecls scans the whole file for NewSignal/Approval
// calls (any placement — var initializers, init bodies). Kind of
// bare-func opts is NOT resolved statically (arity needs type
// info): presence-of-func satisfies the static binder rule and
// the runtime init-panic verifies the kind (sound layering).
func collectSignalDecls(f *ast.File, qual string) map[string]signalDecl {
	out := map[string]signalDecl{}
	var walk func(n ast.Node)
	walk = func(n ast.Node) {
		if n == nil {
			return
		}
		if call, ok := n.(*ast.CallExpr); ok {
			if sel := selectorOf(call.Fun); sel != nil {
				if id, ok := sel.X.(*ast.Ident); ok && id.Name == qual &&
					(sel.Sel.Name == "NewSignal" || sel.Sel.Name == "Approval") &&
					len(call.Args) >= 1 {
					if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
						d := signalDecl{name: strings.Trim(lit.Value, `"`),
							isApproval: sel.Sel.Name == "Approval"}
						for _, o := range call.Args[1:] {
							switch t := o.(type) {
							case *ast.CallExpr:
								s := selectorOf(t.Fun)
								if s == nil {
									continue
								}
								x, ok := s.X.(*ast.Ident)
								if !ok || x.Name != qual {
									continue
								}
								switch s.Sel.Name {
								case "Once", "Repeat":
									d.hasMode = true
								case "Expires", "NoExpiry":
									d.hasExp = true
								case "Authorize", "BindTo":
									d.hasFunc = true
								}
							case *ast.FuncLit, *ast.Ident:
								// Bare-func opt (BindTo(fn) unwraps
								// to this at runtime) — kind
								// verified at init.
								d.hasFunc = true
							}
						}
						out[d.name] = d
					}
				}
			}
		}
		switch t := n.(type) {
		case *ast.File:
			for _, d := range t.Decls {
				walk(d)
			}
		case *ast.GenDecl:
			for _, s := range t.Specs {
				walk(s)
			}
		case *ast.ValueSpec:
			for _, v := range t.Values {
				walk(v)
			}
		case *ast.FuncDecl:
			walk(t.Body)
		case *ast.BlockStmt:
			for _, s := range t.List {
				walk(s)
			}
		case *ast.ExprStmt:
			walk(t.X)
		case *ast.AssignStmt:
			for _, v := range t.Rhs {
				walk(v)
			}
		}
	}
	walk(f)
	return out
}

// translateFile extracts Flow registrations from one file.
func translateFile(fset *token.FileSet, f *ast.File, rel, qual string) ([]Manifest, error) {
	decls := collectSignalDecls(f, qual)
	var out []Manifest
	for _, decl := range f.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for _, val := range vs.Values {
				call, ok := val.(*ast.CallExpr)
				if !ok {
					continue
				}
				sel := selectorOf(call.Fun)
				if sel == nil {
					continue
				}
				id, ok := sel.X.(*ast.Ident)
				if !ok || id.Name != qual || sel.Sel.Name != "Flow" {
					continue
				}
				m, err := translateFlowCall(fset, f, rel, qual, call, decls)
				if err != nil {
					return nil, err
				}
				out = append(out, *m)
			}
		}
	}
	return out, nil
}

// translateFlowCall verifies one Flow(...) registration.
func translateFlowCall(fset *token.FileSet, f *ast.File, rel, qual string, call *ast.CallExpr, decls map[string]signalDecl) (*Manifest, error) {
	fail := func(pos token.Pos, rule, msg, fix string) (*Manifest, error) {
		return nil, Diagnostic{File: rel, Line: fset.Position(pos).Line, Rule: rule, Msg: msg, Fix: fix}
	}
	if len(call.Args) < 3 {
		return fail(call.Pos(), "flow/shape", "Flow registration has <3 args", "follow Flow(app, name, spec, handler)")
	}
	nameLit, ok := call.Args[1].(*ast.BasicLit)
	if !ok || nameLit.Kind != token.STRING {
		return fail(call.Pos(), "flow/shape", "Flow name is not a string literal", "name flows with a literal")
	}
	flow := strings.Trim(nameLit.Value, `"`)
	// Handler: last arg — func literal or same-file ident.
	last := call.Args[len(call.Args)-1]
	var body *ast.BlockStmt
	var handlerRef string
	var ftype *ast.FuncType
	switch h := last.(type) {
	case *ast.FuncLit:
		body, ftype = h.Body, h.Type
		handlerRef = fmt.Sprintf("literal@%s:%d", rel, fset.Position(h.Pos()).Line)
	case *ast.Ident:
		fn := sameFileFunc(f, h.Name)
		if fn == nil {
			return fail(h.Pos(), "flow/handler", fmt.Sprintf("handler %q is not a same-file func", h.Name),
				"define the handler in this file or inline it")
		}
		body, ftype = fn.Body, fn.Type
		handlerRef = h.Name
	default:
		return fail(last.Pos(), "flow/handler", "Flow handler is neither a func literal nor an ident",
			"pass a func literal or a same-file func name")
	}
	if body == nil {
		return fail(last.Pos(), "flow/handler", "handler has no body", "submit compiling source")
	}
	if err := checkHandlerSig(fset, rel, ftype, last.Pos()); err != nil {
		return nil, err
	}
	v := &verifier{fset: fset, file: f, rel: rel, qual: qual,
		locals: map[string]bool{}, funcs: map[string]*ast.FuncDecl{}, stack: map[string]bool{},
		pendingErr: map[string]bool{}, tainted: map[string]bool{}, capIDs: map[string]string{}}
	ctxName := ftype.Params.List[0].Names[0].Name
	v.locals[ctxName] = true
	v.ctxName = ctxName
	if len(ftype.Params.List) > 1 {
		for _, n := range ftype.Params.List[1].Names {
			v.locals[n.Name] = true
		}
	}
	// Collect same-file helper funcs (plain funcs only — methods rejected).
	for _, decl := range f.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Body != nil {
			v.funcs[fn.Name.Name] = fn
		}
	}
	sites, err := v.verifyBody(body, ctxName, "", 0)
	if err != nil {
		return nil, err
	}
	// Duplicate sites rejected (§8.2 distinct-site rule, statically).
	// "return" is reserved (D-04 return-marker site).
	seen := map[string]string{}
	for _, s := range sites {
		if s.Name == "return" {
			return fail(last.Pos(), "flow/reserved-site",
				`site name "return" is reserved (output truth)`, "rename the site")
		}
		if prev, dup := seen[s.Name]; dup {
			return fail(last.Pos(), "flow/dup-site",
				fmt.Sprintf("site %q used twice (%s then %s)", s.Name, prev, s.Verb),
				"use a distinct stable site per occurrence (typically SiteFor)")
		}
		seen[s.Name] = s.Verb
	}
	// D-03 decl-resolution: every Wait pin must be subscribed
	// (WithSignals) + declared (NewSignal/Approval, same file)
	// with a valid disposition (mode for signals, binder for
	// approvals, expiry disposition for both — markers inline).
	subscribed := map[string]bool{}
	for _, a := range call.Args[1 : len(call.Args)-1] {
		c, ok := a.(*ast.CallExpr)
		if !ok {
			continue
		}
		sel := selectorOf(c.Fun)
		if sel == nil {
			continue
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok || id.Name != qual || sel.Sel.Name != "WithSignals" {
			continue
		}
		for _, n := range c.Args {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return fail(n.Pos(), "flow/signal-sub",
					"WithSignals names must be string literals", "list literal signal names")
			}
			subscribed[strings.Trim(lit.Value, `"`)] = true
		}
	}
	for _, s := range sites {
		if s.Verb != "Wait" {
			continue
		}
		if !subscribed[s.Signal] {
			return fail(last.Pos(), "flow/signal-unsubscribed",
				fmt.Sprintf("site %q waits on unsubscribed signal %q", s.Name, s.Signal),
				"add WithSignals(...) to the Flow registration")
		}
		d, ok := decls[s.Signal]
		if !ok {
			return fail(last.Pos(), "flow/signal-nodecl",
				fmt.Sprintf("signal %q has no NewSignal/Approval declaration in this file", s.Signal),
				"declare it with NewSignal/Approval (same-file doctrine)")
		}
		if !d.isApproval && !d.hasMode {
			return fail(last.Pos(), "flow/signal-baddecl",
				fmt.Sprintf("signal %q needs Once() or Repeat()", s.Signal),
				"add the mode marker inline")
		}
		if !d.hasExp {
			return fail(last.Pos(), "flow/signal-baddecl",
				fmt.Sprintf("signal %q needs Expires(d) or NoExpiry()", s.Signal),
				"add the expiry disposition inline")
		}
		if d.isApproval && !d.hasFunc {
			return fail(last.Pos(), "flow/signal-baddecl",
				fmt.Sprintf("approval %q needs BindTo (subject binder)", s.Signal),
				"add BindTo(...) to the Approval declaration")
		}
	}
	return &Manifest{Flow: flow, Handler: handlerRef, Sites: sites,
		Subset: SubsetVersion, Fingerprint: FingerprintOf(flow, handlerRef, sites)}, nil
}

// sameFileFunc resolves a package-level plain func by name.
func sameFileFunc(f *ast.File, name string) *ast.FuncDecl {
	for _, decl := range f.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == name {
			return fn
		}
	}
	return nil
}

// checkHandlerSig enforces func(ctx, in) (O, error)-ish shape:
// ≥1 param, ≥1 result, last result mentions error.
func checkHandlerSig(fset *token.FileSet, rel string, ft *ast.FuncType, pos token.Pos) error {
	if ft == nil || ft.Params == nil || len(ft.Params.List) == 0 ||
		len(ft.Params.List[0].Names) == 0 {
		return Diagnostic{File: rel, Line: fset.Position(pos).Line, Rule: "flow/sig",
			Msg: "Flow handler needs a named ctx first param", Fix: "func(ctx miniapp.Run, in I) (O, error)"}
	}
	if ft.Results == nil || len(ft.Results.List) == 0 {
		return Diagnostic{File: rel, Line: fset.Position(pos).Line, Rule: "flow/sig",
			Msg: "Flow handler needs results ending in error", Fix: "func(ctx miniapp.Run, in I) (O, error)"}
	}
	last := ft.Results.List[len(ft.Results.List)-1].Type
	var buf bytes.Buffer
	_ = format.Node(&buf, token.NewFileSet(), last)
	if !strings.Contains(buf.String(), "error") {
		return Diagnostic{File: rel, Line: fset.Position(pos).Line, Rule: "flow/sig",
			Msg: "Flow handler's last result must be error", Fix: "func(ctx miniapp.Run, in I) (O, error)"}
	}
	return nil
}

// verifier walks one handler body (default-deny).
type verifier struct {
	fset   *token.FileSet
	file   *ast.File
	rel    string
	qual   string
	locals map[string]bool
	funcs  map[string]*ast.FuncDecl
	stack  map[string]bool
	// pendingErr tracks verb-error vars not yet consumed by an
	// if-err check (a later verb/helper/callback/return with a
	// pending error is garbage-forward — rejected).
	pendingErr map[string]bool
	// tainted tracks locals derived from the verb-fn handle
	// (handle methods may be called on them — e.g. row.Scan
	// after row := w.DB().QueryRow(...)).
	tainted map[string]bool
	// capIDs pins locals assigned CapabilityRef/Signal literals
	// (single-assignment: any other assign clears the pin).
	capIDs map[string]string
	// ctxName is the handler ctx param name (.Context() allowed
	// on it — the invocation context accessor; Load callbacks
	// need it since LoadReader carries no ctx).
	ctxName string
	// inHelper marks helper bodies (verb-free: site order must
	// stay visible at the handler top level for auditability).
	inHelper bool
}

func (v *verifier) fail(pos token.Pos, rule, msg, fix string) error {
	return Diagnostic{File: v.rel, Line: v.fset.Position(pos).Line, Rule: rule, Msg: msg, Fix: fix}
}

// verifyBody checks straight-line statements, returning encountered
// sites IN ORDER. handle is the callback-handle param name when
// inside a verb-fn body (methods allowed only on it); depth bounds
// helper inlining.
func (v *verifier) verifyBody(body *ast.BlockStmt, ctx, handle string, depth int) ([]Site, error) {
	var sites []Site
	for i, stmt := range body.List {
		last := i == len(body.List)-1
		switch s := stmt.(type) {
		case *ast.AssignStmt:
			for _, lhs := range s.Lhs {
				v.declare(lhs)
			}
			for _, rhs := range s.Rhs {
				ss, err := v.verifyExpr(rhs, ctx, handle, depth)
				if err != nil {
					return nil, err
				}
				sites = append(sites, ss...)
			}
			if err := v.trackAssign(s, handle); err != nil {
				return nil, err
			}
		case *ast.DeclStmt:
			gd, ok := s.Decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				return nil, v.fail(s.Pos(), "flow/stmt", fmt.Sprintf("decl %T not in subset", s.Decl), "use var decls, assigns, err-returns")
			}
			for _, spec := range gd.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					return nil, v.fail(s.Pos(), "flow/stmt", "non-value spec not in subset", "use var decls")
				}
				for _, n := range vs.Names {
					v.locals[n.Name] = true
				}
				for _, val := range vs.Values {
					ss, err := v.verifyExpr(val, ctx, handle, depth)
					if err != nil {
						return nil, err
					}
					sites = append(sites, ss...)
				}
				// var x, err = verb(...) tracks pending exactly
				// like := (same garbage-forward rule).
				if len(vs.Values) == 1 {
					if call, ok := vs.Values[0].(*ast.CallExpr); ok &&
						(v.isVerbCall(call) || v.isHelperCall(call)) && len(vs.Names) > 0 {
						last := vs.Names[len(vs.Names)-1].Name
						if last == "_" {
							return nil, v.fail(call.Pos(), "flow/unchecked", "blank verb error",
								"name the error and check it (if err != nil { return ... })")
						}
						v.pendingErr[last] = true
					}
				}
			}
		case *ast.ExprStmt:
			ss, err := v.verifyExpr(s.X, ctx, handle, depth)
			if err != nil {
				return nil, err
			}
			sites = append(sites, ss...)
		case *ast.IncDecStmt:
			if id, ok := s.X.(*ast.Ident); !ok || !v.locals[id.Name] {
				return nil, v.fail(s.Pos(), "flow/stmt", "inc/dec on non-local", "locals only (no package state)")
			}
		case *ast.DeferStmt:
			// Cleanup-only defer: a tainted-handle (or handle)
			// method with pure args (typically rows.Close()).
			// Runs at func exit (deterministic position); no
			// closures, no verbs (cleanup must not mutate).
			if err := v.verifyDefer(s.Call, ctx, handle, depth); err != nil {
				return nil, err
			}
		case *ast.ReturnStmt:
			if !last {
				return nil, v.fail(s.Pos(), "flow/return", "non-terminal return", "return only at the end (or via if err != nil)")
			}
			for _, res := range s.Results {
				ss, err := v.verifyExpr(res, ctx, handle, depth)
				if err != nil {
					return nil, err
				}
				sites = append(sites, ss...)
				v.clearReturned(res)
			}
		case *ast.IfStmt:
			ss, err := v.verifyErrReturn(s, ctx, handle, depth)
			if err != nil {
				return nil, err
			}
			sites = append(sites, ss...)
		default:
			return nil, v.fail(s.Pos(), "flow/control", fmt.Sprintf("%T not in the straight-line subset", s),
				"straight-line code + if err != nil returns only (branches need the future Branch verb)")
		}
	}
	for name := range v.pendingErr {
		return nil, v.fail(body.Pos(), "flow/unchecked",
			fmt.Sprintf("verb error %q never checked", name),
			"if err != nil { return ... } after every verb (unchecked errors forward garbage)")
	}
	return sites, nil
}

// clearReturned clears pending vars referenced by a terminal
// return (explicit error propagation counts as checked).
func (v *verifier) clearReturned(e ast.Expr) {
	ast.Inspect(e, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			delete(v.pendingErr, id.Name)
		}
		return true
	})
}

// verifyDefer accepts cleanup-only defers (handle-derived
// method, pure args).
func (v *verifier) verifyDefer(c *ast.CallExpr, ctx, handle string, depth int) error {
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok {
		return v.fail(c.Pos(), "flow/defer", "defer of non-method", "defer handle-derived cleanup calls only (e.g. rows.Close())")
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok || (id.Name != handle && !v.tainted[id.Name]) {
		return v.fail(c.Pos(), "flow/defer", "defer on non-handle receiver", "defer handle-derived cleanup calls only")
	}
	if _, err := v.verifyExpr(c, ctx, handle, depth); err != nil {
		return err
	}
	// No verbs under a defer (cleanup must not mutate): re-scan
	// args for verb calls (verifyExpr would extract their sites —
	// reject any extraction here).
	for _, a := range c.Args {
		found := false
		ast.Inspect(a, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				if s2, ok := call.Fun.(*ast.SelectorExpr); ok {
					if q, ok := s2.X.(*ast.Ident); ok && q.Name == v.qual && verbNames[s2.Sel.Name] {
						found = true
					}
				}
			}
			return true
		})
		if found {
			return v.fail(c.Pos(), "flow/defer", "verb under defer", "verbs run inline, never deferred")
		}
	}
	return nil
}

// verifyErrReturn accepts ONLY `if IDENT != nil { return ... }`
// (either nil side; init allowed iff a single assignment whose
// declared names stay if-scoped). A passing check CLEARS the
// named var from pending verb errors (checked errors never
// execute later verbs with garbage).
func (v *verifier) verifyErrReturn(s *ast.IfStmt, ctx, handle string, depth int) ([]Site, error) {
	if s.Else != nil {
		return nil, v.fail(s.Pos(), "flow/control", "if with else", "if err != nil { return ... } only")
	}
	var initSites []Site
	if s.Init != nil {
		as, ok := s.Init.(*ast.AssignStmt)
		if !ok {
			return nil, v.fail(s.Pos(), "flow/control", "if init is not an assignment", "if x, err := ...; err != nil { return ... }")
		}
		snap := map[string]bool{}
		for k := range v.locals {
			snap[k] = true
		}
		for _, lhs := range as.Lhs {
			v.declare(lhs)
		}
		for _, rhs := range as.Rhs {
			ss, err := v.verifyExpr(rhs, ctx, handle, depth)
			if err != nil {
				return nil, err
			}
			initSites = append(initSites, ss...)
		}
		if err := v.trackAssign(as, handle); err != nil {
			return nil, err
		}
		v.locals = snap // init decls stay if-scoped (Go scoping, no leaks)
	}
	be, ok := s.Cond.(*ast.BinaryExpr)
	if !ok || be.Op != token.NEQ {
		return nil, v.fail(s.Pos(), "flow/control", "non-nil-comparison if", "if err != nil { return ... } only")
	}
	varName := ""
	if isNil(be.Y) {
		if id, ok := be.X.(*ast.Ident); ok {
			varName = id.Name
		}
	} else if isNil(be.X) {
		if id, ok := be.Y.(*ast.Ident); ok {
			varName = id.Name
		}
	}
	if varName == "" || !v.locals[varName] {
		return nil, v.fail(s.Pos(), "flow/control", "if condition is not an in-scope var compared to nil",
			"if err != nil { return ... } only")
	}
	for _, st := range s.Body.List {
		rs, ok := st.(*ast.ReturnStmt)
		if !ok {
			return nil, v.fail(st.Pos(), "flow/control", "if-err body must be only returns", "if err != nil { return ... } only")
		}
		for _, res := range rs.Results {
			if _, err := v.verifyExpr(res, ctx, handle, depth); err != nil {
				return nil, err
			}
		}
	}
	delete(v.pendingErr, varName)
	return initSites, nil
}

// isNil reports the nil ident (nil is an Ident in go/ast, not
// a literal — checking BasicLit would silently never match).
func isNil(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == "nil"
}

// trackAssign records error/taint/cap discipline for one
// assignment AFTER its RHS exprs verify (verbs check OLD pending
// at entry; this records the NEW pending + overwrite/taint/pins).
func (v *verifier) trackAssign(s *ast.AssignStmt, handle string) error {
	if len(s.Rhs) != 1 {
		// Multi-RHS assigns cannot hold verbs (would not
		// compile); reject verb/helper calls here outright
		// (the pending mapping would be ambiguous).
		for _, rhs := range s.Rhs {
			if call, ok := rhs.(*ast.CallExpr); ok {
				if v.isVerbCall(call) || v.isHelperCall(call) {
					return v.fail(call.Pos(), "flow/unchecked", "verb call in multi-RHS assign",
						"one call per assignment (name the error var)")
				}
			}
		}
		return nil
	}
	rhs := s.Rhs[0]
	if call, ok := rhs.(*ast.CallExpr); ok && (v.isVerbCall(call) || v.isHelperCall(call)) {
		// The call's error var (last LHS) goes pending — but
		// ONLY if the call returns an error: verbs always do
		// (Sleep: the single value); helpers only when their
		// signature ends in error (single-result helpers like
		// label() return pure values — nothing pending).
		// Blank errors from error-returning calls are rejected
		// outright.
		returnsErr := v.isVerbCall(call)
		if !returnsErr {
			if hid, ok := call.Fun.(*ast.Ident); ok {
				returnsErr = funcReturnsErr(v.funcs[hid.Name])
			}
		}
		if !returnsErr {
			return nil
		}
		if len(s.Lhs) > 0 {
			if id, ok := s.Lhs[len(s.Lhs)-1].(*ast.Ident); ok {
				if id.Name == "_" {
					return v.fail(call.Pos(), "flow/unchecked", "blank verb error",
						"name the error and check it (if err != nil { return ... })")
				}
				v.pendingErr[id.Name] = true
				return nil
			}
		}
		return nil
	}
	// Taint spread: handle-derived RHS taints LHS idents.
	if v.yieldsTaint(rhs, handle) {
		for _, lhs := range s.Lhs {
			if id, ok := lhs.(*ast.Ident); ok && id.Name != "_" {
				v.tainted[id.Name] = true
			}
		}
		// Tainted assigns still drop pending on overwrite.
	}
	// Cap/signal literal pin (single-assignment).
	if v.pinCapLocal(s, 0) != "" {
		return nil
	}
	// Pure overwrite of a pending var drops a verb error.
	for _, lhs := range s.Lhs {
		if id, ok := lhs.(*ast.Ident); ok && v.pendingErr[id.Name] {
			return v.fail(s.Pos(), "flow/unchecked",
				fmt.Sprintf("verb error %q overwritten unchecked", id.Name),
				"if err != nil { return ... } before reusing the var")
		}
	}
	return nil
}

// isVerbCall reports sdk verb/Start calls (error-tracked).
func (v *verifier) isVerbCall(c *ast.CallExpr) bool {
	sel := selectorOf(c.Fun)
	if sel == nil {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok || id.Name != v.qual {
		return false
	}
	return verbNames[sel.Sel.Name] || sel.Sel.Name == "Start"
}

// isHelperCall reports same-file helper calls (may contain verbs).
func (v *verifier) isHelperCall(c *ast.CallExpr) bool {
	id, ok := c.Fun.(*ast.Ident)
	return ok && v.funcs[id.Name] != nil
}

// yieldsTaint reports handle-derived values (handle methods,
// one-chain results, tainted idents).
func (v *verifier) yieldsTaint(e ast.Expr, handle string) bool {
	switch t := e.(type) {
	case *ast.Ident:
		return v.tainted[t.Name]
	case *ast.CallExpr:
		sel, ok := t.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		if id, ok := sel.X.(*ast.Ident); ok {
			return (handle != "" && id.Name == handle) || v.tainted[id.Name]
		}
		if inner, ok := sel.X.(*ast.CallExpr); ok {
			return v.yieldsTaint(inner, handle)
		}
	}
	return false
}

// pinCapLocal records CapabilityRef/Signal literal pins for
// locals (single-assignment: other assigns clear via the pure
// path — a cleared pin fails resolution at use).
func (v *verifier) pinCapLocal(s *ast.AssignStmt, rhsIdx int) string {
	if len(s.Lhs) != 1 || len(s.Rhs) != 1 || rhsIdx != 0 {
		return ""
	}
	id, ok := s.Lhs[0].(*ast.Ident)
	if !ok || id.Name == "_" {
		return ""
	}
	cl, ok := s.Rhs[0].(*ast.CompositeLit)
	if !ok {
		// Non-literal assign clears any pin (conservative).
		delete(v.capIDs, id.Name)
		return ""
	}
	if pin, ok := compositeID(cl); ok {
		v.capIDs[id.Name] = pin
		return id.Name
	}
	delete(v.capIDs, id.Name)
	return ""
}

// compositeID extracts the ID/Name string literal from a
// CapabilityRef{ID: ...} / Signal[T]{Name: ...} literal.
func compositeID(cl *ast.CompositeLit) (string, bool) {
	for _, el := range cl.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok || (key.Name != "ID" && key.Name != "Name") {
			continue
		}
		if lit, ok := kv.Value.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			if s := strings.Trim(lit.Value, `"`); s != "" {
				return s, true
			}
		}
	}
	return "", false
}

// declare records assigned idents as locals.
func (v *verifier) declare(e ast.Expr) {
	switch t := e.(type) {
	case *ast.Ident:
		if t.Name != "_" {
			v.locals[t.Name] = true
		}
	case *ast.SelectorExpr:
		// field assign (x.F = ...): x must already be local (checked at use).
	case *ast.IndexExpr:
		// index assign: checked at use.
	}
}

// verifyExpr checks one expression, returning sites encountered
// (verb calls, in order). Pure expressions return none.
func (v *verifier) verifyExpr(e ast.Expr, ctx, handle string, depth int) ([]Site, error) {
	switch t := e.(type) {
	case *ast.BasicLit, *ast.Ident:
		if id, ok := e.(*ast.Ident); ok {
			if err := v.checkIdent(id); err != nil {
				return nil, err
			}
		}
		return nil, nil
	case *ast.BinaryExpr:
		if _, err := v.verifyExpr(t.X, ctx, handle, depth); err != nil {
			return nil, err
		}
		return v.verifyExpr(t.Y, ctx, handle, depth)
	case *ast.UnaryExpr:
		if t.Op == token.AND {
			if id, ok := t.X.(*ast.Ident); !ok || !v.locals[id.Name] {
				return nil, v.fail(e.Pos(), "flow/expr", "address-of non-local", "locals only (no global addresses)")
			}
			return nil, nil
		}
		return v.verifyExpr(t.X, ctx, handle, depth)
	case *ast.ParenExpr:
		return v.verifyExpr(t.X, ctx, handle, depth)
	case *ast.SelectorExpr:
		if id, ok := t.X.(*ast.Ident); ok {
			if members, ok := PureCalls[id.Name]; ok {
				if !members[t.Sel.Name] {
					return nil, v.fail(e.Pos(), "flow/member",
						fmt.Sprintf("%s.%s not in the pure allowlist", id.Name, t.Sel.Name),
						"allowlisted constants/funcs only (no time.Local, no mutable globals)")
				}
				return nil, nil
			}
		}
		return v.verifyExpr(t.X, ctx, handle, depth)
	case *ast.IndexExpr:
		if _, err := v.verifyExpr(t.X, ctx, handle, depth); err != nil {
			return nil, err
		}
		return v.verifyExpr(t.Index, ctx, handle, depth)
	case *ast.IndexListExpr:
		if _, err := v.verifyExpr(t.X, ctx, handle, depth); err != nil {
			return nil, err
		}
		for _, idx := range t.Indices {
			if _, err := v.verifyExpr(idx, ctx, handle, depth); err != nil {
				return nil, err
			}
		}
		return nil, nil
	case *ast.CallExpr:
		return v.verifyCall(t, ctx, handle, depth)
	case *ast.CompositeLit:
		for _, el := range t.Elts {
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				if _, err := v.verifyExpr(kv.Value, ctx, handle, depth); err != nil {
					return nil, err
				}
				continue
			}
			if _, err := v.verifyExpr(el, ctx, handle, depth); err != nil {
				return nil, err
			}
		}
		return nil, nil
	case *ast.FuncLit:
		return nil, v.fail(e.Pos(), "flow/closure", "func literal outside a verb-fn arg", "inline the logic or use a same-file helper")
	case *ast.TypeAssertExpr:
		return v.verifyExpr(t.X, ctx, handle, depth)
	case *ast.StarExpr:
		return v.verifyExpr(t.X, ctx, handle, depth)
	default:
		return nil, v.fail(e.Pos(), "flow/expr", fmt.Sprintf("%T not in subset", e), "pure expressions only")
	}
}

// checkIdent enforces ident resolution (locals/params, sdk or
// allowlisted package qualifiers, predeclared).
func (v *verifier) checkIdent(id *ast.Ident) error {
	if v.locals[id.Name] {
		return nil
	}
	switch id.Name {
	case "nil", "true", "false", "iota", "error", "any", "comparable":
		return nil
	}
	if id.Name == v.qual {
		return nil
	}
	// Allowlisted package names (qualifier position only — but a
	// bare ident here is a VALUE use; packages never stand alone
	// as values in accepted code... except as selectors below).
	// Package VAR reads (miniapp-local or stdlib) are rejected:
	// mutable cross-turn state would silently diverge inputs.
	if _, ok := PureCalls[id.Name]; ok {
		return nil // qualifier use (verified at the call)
	}
	return v.fail(id.Pos(), "flow/ident", fmt.Sprintf("ident %q is not a local, param, or allowlisted package", id.Name),
		"derive values from params, locals, and recorded results only (no package vars)")
}

// verifyCall checks one call: verbs, verb-fn args, same-file
// helpers, allowlisted pure calls, conversions/assertions.
func (v *verifier) verifyCall(c *ast.CallExpr, ctx, handle string, depth int) ([]Site, error) {
	// Selector calls: pkg.Fn / x.Method / qualifier.Verb
	// (explicit type args unwrap to the same meaning).
	if sel := selectorOf(c.Fun); sel != nil {
		if id, ok := sel.X.(*ast.Ident); ok {
			// .Context() on the ctx param (pure accessor).
			if sel.Sel.Name == "Context" && len(c.Args) == 0 && v.ctxName != "" && id.Name == v.ctxName {
				return nil, nil
			}
			// sdk verb?
			if id.Name == v.qual {
				return v.verifyVerb(c, sel.Sel.Name, ctx, handle, depth)
			}
			// Callback-handle method (inside verb-fn bodies)?
			if handle != "" && id.Name == handle {
				for _, a := range c.Args {
					if _, err := v.verifyExpr(a, ctx, handle, depth); err != nil {
						return nil, err
					}
				}
				return nil, nil
			}
			// Nested handle (w.DB().Exec — method on a call)?
			// Reject nesting beyond one level (auditability).
			// Allowlisted package call?
			if members, ok := PureCalls[id.Name]; ok {
				if !members[sel.Sel.Name] {
					if len(c.Args) == 1 && ConvTargets[id.Name][sel.Sel.Name] {
						return v.verifyExpr(c.Args[0], ctx, handle, depth)
					}
					return nil, v.fail(c.Pos(), "flow/call", fmt.Sprintf("%s.%s not in the pure allowlist", id.Name, sel.Sel.Name),
						"allowlisted pure calls only (no time.Now, no randomness, no I/O)")
				}
				for _, a := range c.Args {
					if _, err := v.verifyExpr(a, ctx, handle, depth); err != nil {
						return nil, err
					}
				}
				return nil, nil
			}
			// Tainted-local method (db-result handle): allowed.
			if v.tainted[id.Name] {
				for _, a := range c.Args {
					if _, err := v.verifyExpr(a, ctx, handle, depth); err != nil {
						return nil, err
					}
				}
				return nil, nil
			}
			return nil, v.fail(c.Pos(), "flow/call", fmt.Sprintf("method/package call %s.%s not in subset", id.Name, sel.Sel.Name),
				"same-file plain helpers, allowlisted pure calls, or verb-fn handle methods only")
		}
		// Method on non-ident (w.DB().Exec chains): allow ONE chain
		// level on the callback handle (w.DB().Exec/Query/QueryRow).
		if inner, ok := sel.X.(*ast.CallExpr); ok && handle != "" {
			ifisel, ok := inner.Fun.(*ast.SelectorExpr)
			if ok {
				if hid, ok := ifisel.X.(*ast.Ident); ok && hid.Name == handle {
					for _, a := range inner.Args {
						if _, err := v.verifyExpr(a, ctx, handle, depth); err != nil {
							return nil, err
						}
					}
					for _, a := range c.Args {
						if _, err := v.verifyExpr(a, ctx, handle, depth); err != nil {
							return nil, err
						}
					}
					return nil, nil
				}
			}
		}
		return nil, v.fail(c.Pos(), "flow/call", "method call on non-local receiver", "methods only on the verb-fn handle")
	}
	// Bare calls: builtins, conversions, same-file helpers.
	if id, ok := c.Fun.(*ast.Ident); ok {
		if PureCalls[""][id.Name] {
			for _, a := range c.Args {
				if _, err := v.verifyExpr(a, ctx, handle, depth); err != nil {
					return nil, err
				}
			}
			return nil, nil
		}
		if id.Name == "panic" || id.Name == "recover" {
			return nil, v.fail(c.Pos(), "flow/call", id.Name+" not in subset", "return errors instead of panicking")
		}
		// Conversion (Type(...))? A same-file TYPE name with one
		// arg is a conversion — allow if the arg checks (pure).
		// Helper func? Inline-check (acyclic, depth-bounded).
		if fn := v.funcs[id.Name]; fn != nil {
			if depth >= 8 {
				return nil, v.fail(c.Pos(), "flow/depth", "helper nesting exceeds 8", "flatten the helpers")
			}
			if v.stack[id.Name] {
				return nil, v.fail(c.Pos(), "flow/recursion", fmt.Sprintf("recursive helper %q", id.Name), "no recursion in flows")
			}
			for pname := range v.pendingErr {
				return nil, v.fail(c.Pos(), "flow/unchecked",
					fmt.Sprintf("helper call with unchecked error %q", pname),
					"if err != nil { return ... } before the call")
			}
			for _, a := range c.Args {
				if _, err := v.verifyExpr(a, ctx, handle, depth); err != nil {
					return nil, err
				}
			}
			// Check the helper body with params as locals (fresh
			// maps: taint/pins/pending never leak across the call).
			saved, savedPending, savedTaint, savedCap := v.locals, v.pendingErr, v.tainted, v.capIDs
			v.locals = map[string]bool{}
			if fn.Type.Params != nil {
				for _, p := range fn.Type.Params.List {
					for _, n := range p.Names {
						v.locals[n.Name] = true
					}
				}
			}
			v.pendingErr, v.tainted, v.capIDs = map[string]bool{}, map[string]bool{}, map[string]string{}
			v.stack[id.Name] = true
			wasHelper := v.inHelper
			v.inHelper = true
			sites, err := v.verifyBody(fn.Body, "", "", depth+1)
			v.inHelper = wasHelper
			delete(v.stack, id.Name)
			v.locals, v.pendingErr, v.tainted, v.capIDs = saved, savedPending, savedTaint, savedCap
			if err != nil {
				return nil, err
			}
			return sites, nil
		}
		// Unknown ident call: conversion or undefined — check args
		// for purity, then reject the callee (default-deny: an
		// unverified callee could do anything).
		for _, a := range c.Args {
			if _, err := v.verifyExpr(a, ctx, handle, depth); err != nil {
				return nil, err
			}
		}
		// Type conversion heuristic: single arg + known type-ish
		// name (starts uppercase or a predeclared type). Hmm —
		// default-deny says reject; conversions are genuinely
		// needed (string(b), int64(x)). Rule: single-arg calls to
		// idents that are NOT known funcs AND are not locals are
		// treated as conversions IFF the name is a predeclared
		// type or TitleCase (exported type). Unexported unknown
		// idents are rejected (probably package vars/funcs).
		if len(c.Args) == 1 && !v.locals[id.Name] {
			if isTypeName(id.Name) {
				return nil, nil
			}
		}
		return nil, v.fail(c.Pos(), "flow/call", fmt.Sprintf("call %q is not a builtin, conversion, or same-file helper", id.Name),
			"same-file helpers, allowlisted pure calls, or conversions only")
	}
	return nil, v.fail(c.Pos(), "flow/call", "computed callee not in subset", "direct calls only")
}

// funcReturnsErr reports whether a helper signature ends in error.
func funcReturnsErr(fn *ast.FuncDecl) bool {
	if fn == nil || fn.Type.Results == nil || len(fn.Type.Results.List) == 0 {
		return false
	}
	last := fn.Type.Results.List[len(fn.Type.Results.List)-1].Type
	var buf bytes.Buffer
	_ = format.Node(&buf, token.NewFileSet(), last)
	return strings.Contains(buf.String(), "error")
}

// isTypeName admits predeclared types + TitleCase names as
// conversion targets (single-arg calls only).
func isTypeName(name string) bool {
	switch name {
	case "string", "int", "int8", "int16", "int32", "int64",
		"uint", "uint8", "uint16", "uint32", "uint64",
		"float32", "float64", "bool", "byte", "rune", "uintptr", "any":
		return true
	}
	if name == "" {
		return false
	}
	c := name[0]
	return c >= 'A' && c <= 'Z'
}

// verifyVerb checks one sdk verb call (ctx/site/arity) and
// extracts its site. Verb-fn args (Load/Tx family) are checked
// as callback bodies (handle methods allowed, no nested verbs).
func (v *verifier) verifyVerb(c *ast.CallExpr, name, ctx, handle string, depth int) ([]Site, error) {
	if v.inHelper {
		return nil, v.fail(c.Pos(), "flow/nesting", fmt.Sprintf("verb %s inside a helper", name),
			"helpers are pure factoring only — verbs stay at the handler top level (visible order)")
	}
	if !verbNames[name] {
		// Non-verb sdk calls: Site() name ctor allowed; Start?
		// (Flows Start via Tx callbacks — the callback check
		// below rejects verbs inside verb-fns... Start inside
		// a Tx callback IS the supported path! Handle it.)
		if name == "Site" {
			if len(c.Args) != 1 {
				return nil, v.fail(c.Pos(), "flow/verb", "Site() takes one arg", "Site(\"name\")")
			}
			if _, err := v.verifyExpr(c.Args[0], ctx, handle, depth); err != nil {
				return nil, err
			}
			return nil, nil
		}
		if name == "Start" && handle != "" {
			// Start inside a Tx callback (Writer-owned): allowed
			// shape — NOT a site (continuations aren't replay
			// sites; the enclosing Tx marker covers them).
			return v.verifyStartInTx(c, ctx, handle, depth)
		}
		return nil, v.fail(c.Pos(), "flow/verb", fmt.Sprintf("sdk.%s not in the Flow subset", name),
			"Load/Tx/Effect/Wait/Sleep (+Site); Deliver/Start only via Tx callbacks")
	}
	if handle != "" {
		return nil, v.fail(c.Pos(), "flow/nesting", fmt.Sprintf("verb %s inside a verb-fn body", name),
			"one verb per site; nested verbs break the site model")
	}
	for pname := range v.pendingErr {
		return nil, v.fail(c.Pos(), "flow/unchecked",
			fmt.Sprintf("verb %s with unchecked error %q", name, pname),
			"if err != nil { return ... } before the next verb")
	}
	// Arity + ctx-first check.
	want := 4 // Effect(ctx, site, cap, in)
	switch verbOf(name) {
	case "Load", "Tx":
		want = 3 // (ctx, site, fn)
	case "TxApproval":
		want = 4 // (ctx, site, signal, fn)
	case "Wait":
		want = 3 // (ctx, site, signal)
	case "Sleep":
		want = 3 // (ctx, site, duration)
	}
	if len(c.Args) != want {
		return nil, v.fail(c.Pos(), "flow/verb", fmt.Sprintf("%s takes %d args, got %d", name, want, len(c.Args)),
			"follow the frozen verb shapes")
	}
	ctxArg, ok := c.Args[0].(*ast.Ident)
	if !ok || ctxArg.Name != ctx {
		return nil, v.fail(c.Pos(), "flow/verb", fmt.Sprintf("%s ctx arg must be the handler ctx %q", name, ctx),
			"pass the handler ctx (never a foreign context)")
	}
	site, err := v.siteName(c.Args[1])
	if err != nil {
		return nil, err
	}
	// Remaining args by verb.
	var capPin, sigPin, apprPin string
	switch verbOf(name) {
	case "Load", "Tx":
		fn, ok := c.Args[2].(*ast.FuncLit)
		if !ok {
			return nil, v.fail(c.Args[2].Pos(), "flow/verb", fmt.Sprintf("%s fn arg must be a func literal", name),
				"inline the Load/Tx callback")
		}
		if err := v.verifyVerbFn(fn, ctx, depth); err != nil {
			return nil, err
		}
	case "TxApproval":
		pin, err := v.resolvePin(c.Args[2], "signal")
		if err != nil {
			return nil, err
		}
		apprPin = pin
		fn, ok := c.Args[3].(*ast.FuncLit)
		if !ok {
			return nil, v.fail(c.Args[3].Pos(), "flow/verb", fmt.Sprintf("%s fn arg must be a func literal", name),
				"inline the TxApproval callback")
		}
		if err := v.verifyVerbFn(fn, ctx, depth); err != nil {
			return nil, err
		}
	case "Effect":
		pin, err := v.resolvePin(c.Args[2], "capability")
		if err != nil {
			return nil, err
		}
		capPin = pin
		if _, err := v.verifyExpr(c.Args[3], ctx, handle, depth); err != nil {
			return nil, err
		}
	case "Wait":
		pin, err := v.resolvePin(c.Args[2], "signal")
		if err != nil {
			return nil, err
		}
		sigPin = pin
	case "Sleep":
		if _, err := v.verifyExpr(c.Args[2], ctx, handle, depth); err != nil {
			return nil, err
		}
	}
	verb := verbOf(name)
	if verb == "TxApproval" {
		verb = "Tx" // applying Tx reuses Tx machinery; the Approval pin carries the mark
	}
	return []Site{{Name: site, Verb: verb, Cap: capPin, Signal: sigPin, Approval: apprPin}}, nil
}

// verifyStartInTx checks Start(w, site, target, in) inside a Tx
// callback (the supported continuation path — not a site).
func (v *verifier) verifyStartInTx(c *ast.CallExpr, ctx, handle string, depth int) ([]Site, error) {
	if len(c.Args) != 4 {
		return nil, v.fail(c.Pos(), "flow/verb", "Start takes 4 args", "Start(w, site, target, in)")
	}
	warg, ok := c.Args[0].(*ast.Ident)
	if !ok || warg.Name != handle {
		return nil, v.fail(c.Pos(), "flow/verb", "Start's Writer must be the callback handle", "Start(w, site, target, in)")
	}
	if _, err := v.siteName(c.Args[1]); err != nil {
		return nil, err
	}
	// Target: any ident/selector/pure expr (the runtime resolves
	// the ref and fails closed on unbound; intake convergence
	// makes duplicate Starts safe, so dynamic targets are sound).
	switch c.Args[2].(type) {
	case *ast.Ident, *ast.SelectorExpr:
		// Accepted blindly (runtime-resolved).
	default:
		if _, err := v.verifyExpr(c.Args[2], ctx, handle, depth); err != nil {
			return nil, err
		}
	}
	if _, err := v.verifyExpr(c.Args[3], ctx, handle, depth); err != nil {
		return nil, err
	}
	return nil, nil
}

// verifyVerbFn checks a Load/Tx callback literal: straight-line
// + err-return, methods only on the first param (the handle),
// no nested verbs, no nested literals, no helpers-with-verbs
// (helpers inside callbacks must be verb-free: pass a flag? —
// simpler: helpers ARE allowed (same rules) but any site they
// emit fails here as nesting).
func (v *verifier) verifyVerbFn(fn *ast.FuncLit, ctx string, depth int) error {
	if fn.Type.Params == nil || len(fn.Type.Params.List) == 0 ||
		len(fn.Type.Params.List[0].Names) == 0 {
		return v.fail(fn.Pos(), "flow/verbfn", "verb callback needs a named handle param", "func(w miniapp.Writer) (T, error)")
	}
	handle := fn.Type.Params.List[0].Names[0].Name
	for pname := range v.pendingErr {
		return v.fail(fn.Pos(), "flow/unchecked",
			fmt.Sprintf("verb callback with unchecked error %q", pname),
			"if err != nil { return ... } before the callback (no garbage into DB work)")
	}
	saved, savedPending, savedTaint, savedCap := v.locals, v.pendingErr, v.tainted, v.capIDs
	v.locals = map[string]bool{}
	for k := range saved {
		v.locals[k] = true // read-only inherit (writes stay local: restored below)
	}
	for _, p := range fn.Type.Params.List {
		for _, n := range p.Names {
			v.locals[n.Name] = true
		}
	}
	v.pendingErr, v.tainted, v.capIDs = map[string]bool{}, map[string]bool{}, map[string]string{}
	sites, err := v.verifyBody(fn.Body, ctx, handle, depth+1)
	v.locals, v.pendingErr, v.tainted, v.capIDs = saved, savedPending, savedTaint, savedCap
	if err != nil {
		return err
	}
	if len(sites) != 0 {
		return v.fail(fn.Pos(), "flow/nesting", "verb inside a verb-fn body", "one verb per site")
	}
	return nil
}

// resolvePin resolves a cap/signal argument to its literal ID:
// a composite literal with ID/Name, a pinned local, a string
// literal (signals), or a same-file package var holding a
// composite literal. Anything else is rejected (unresolvable
// bindings cannot be pinned — v3 §20.8 needs static pins).
func (v *verifier) resolvePin(e ast.Expr, what string) (string, error) {
	if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.STRING {
		if s := strings.Trim(lit.Value, `"`); s != "" {
			return s, nil
		}
		return "", v.fail(e.Pos(), "flow/pin", fmt.Sprintf("empty %s literal", what), "name every binding")
	}
	if cl, ok := e.(*ast.CompositeLit); ok {
		if pin, ok := compositeID(cl); ok {
			return pin, nil
		}
		return "", v.fail(e.Pos(), "flow/pin", fmt.Sprintf("%s literal without ID/Name", what), "CapabilityRef{ID: ...} / Signal[T]{Name: ...}")
	}
	if id, ok := e.(*ast.Ident); ok {
		if pin, ok := v.capIDs[id.Name]; ok {
			return pin, nil
		}
		if pin, ok := sameFileCapVar(v.file, id.Name); ok {
			return pin, nil
		}
		return "", v.fail(e.Pos(), "flow/pin", fmt.Sprintf("%s %q does not resolve to a literal ID", what, id.Name),
			"package var with literal ID, pinned local, or direct literal (dynamic bindings break §20.8 pins)")
	}
	return "", v.fail(e.Pos(), "flow/pin", fmt.Sprintf("%s binding is not statically resolvable", what),
		"package var with literal ID, pinned local, or direct literal")
}

// sameFileCapVar resolves a package-level var holding a
// CapabilityRef/Signal composite literal (single ValueSpec,
// single composite value — mirrors the Spec-var doctrine).
func sameFileCapVar(f *ast.File, name string) (string, bool) {
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok || len(vs.Names) != 1 || len(vs.Values) != 1 {
				continue
			}
			if vs.Names[0].Name != name {
				continue
			}
			if cl, ok := vs.Values[0].(*ast.CompositeLit); ok {
				return compositeID(cl)
			}
		}
	}
	return "", false
}

// siteName resolves the site argument (literal or Site("...")).
func (v *verifier) siteName(e ast.Expr) (string, error) {
	if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.STRING {
		s := strings.Trim(lit.Value, `"`)
		if s == "" {
			return "", v.fail(e.Pos(), "flow/site", "empty site literal", "name every site")
		}
		return s, nil
	}
	if call, ok := e.(*ast.CallExpr); ok {
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == v.qual && sel.Sel.Name == "Site" && len(call.Args) == 1 {
				if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
					s := strings.Trim(lit.Value, `"`)
					if s == "" {
						return "", v.fail(e.Pos(), "flow/site", "empty Site()", "name every site")
					}
					return s, nil
				}
			}
		}
	}
	return "", v.fail(e.Pos(), "flow/site", "site must be a string literal or Site(\"...\")", "statically-known sites only")
}
