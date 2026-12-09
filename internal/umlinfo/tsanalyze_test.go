package umlinfo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTSFixture(t *testing.T, root, rel, src string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

func symbolsByName(t *testing.T, idx *Index) map[string]Symbol {
	t.Helper()
	m := map[string]Symbol{}
	for _, s := range idx.Symbols {
		m[s.Name] = s
	}
	return m
}

const tsFixture = `import { helper } from "./dep";
import { readFile } from "node:fs";

/** A greeter service. */
export abstract class Greeter<T> implements Disposable {
  /** The display name. */
  abstract name: string;
  private readonly secret: string = "x";
  greet(who?: string): string {
    return "hi " + (who ?? "you");
  }
  protected build(): void {}
  get label(): string { return this.name; }
  onEvent = (e: Event) => { this.greet(); };
}

export interface Options {
  verbose?: boolean;
  limit: number;
}

export type Pair<T> = { left: T; right: T };

export type Alias = string | number;

export enum Color { Red, Green }

export function makeGreeter(opts: Options): Greeter<string> {
  const re = /[{][a-z]+[}]/g;
  const tpl = ` + "`a${`nested ${re}`}b`" + `;
  return new GreeterImpl();
}

export const arrowFn = (x: number) => x * 2;

export default class DefaultThing {}
`

const tsxFixture = `// JSX text with an apostrophe must not swallow the file.
export function Panel() {
  return <div>don't show this</div>;
}

export class AfterPanel {
  render(): string { return "ok"; }
}
`

func TestBuildIndexTS(t *testing.T) {
	root := t.TempDir()
	writeTSFixture(t, root, "src/greeter.ts", tsFixture)
	writeTSFixture(t, root, "src/panel.tsx", tsxFixture)
	writeTSFixture(t, root, "src/dep.ts", "export const helper = 1;\n")
	writeTSFixture(t, root, "src/types.d.ts", "export interface DeclaredOnly { x: number }\n")

	idx, err := BuildIndex(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	byName := symbolsByName(t, idx)

	greeter, ok := byName["Greeter"]
	if !ok {
		t.Fatalf("Greeter not indexed; symbols=%v", keys(byName))
	}
	if greeter.Kind != "class" || greeter.Lang != "TS" {
		t.Errorf("Greeter = %+v, want class/TS", greeter)
	}
	if !strings.Contains(greeter.Doc, "A greeter service") {
		t.Errorf("Greeter doc = %q, want JSDoc attached past export/abstract", greeter.Doc)
	}
	members := map[string]Member{}
	for _, m := range greeter.Members {
		members[m.Name] = m
	}
	if m, ok := members["name"]; !ok || m.Kind != "field" {
		t.Errorf("member name = %+v ok=%v, want field", m, ok)
	}
	if m, ok := members["secret"]; !ok || m.Vis != "private" || m.Kind != "field" {
		t.Errorf("member secret = %+v ok=%v, want private field", m, ok)
	}
	if m, ok := members["onEvent"]; !ok || m.Kind != "method" {
		t.Errorf("member onEvent = %+v ok=%v, want method (arrow field)", m, ok)
	}
	if _, ok := members["greet"]; !ok {
		t.Errorf("member greet missing; members=%v", keys2(greeter.Members))
	}
	// Methods also ride as method symbols with Receiver set (mirrors Go),
	// so a focus request for the method resolves to the class node.
	foundMethod := false
	for _, s := range idx.Symbols {
		if s.Kind == "method" && s.Name == "greet" && s.Receiver == "Greeter" && s.Pkg == greeter.Pkg {
			foundMethod = true
		}
	}
	if !foundMethod {
		t.Errorf("no method symbol greet with Receiver=Greeter in pkg %q", greeter.Pkg)
	}

	if s, ok := byName["Options"]; !ok || s.Kind != "interface" {
		t.Errorf("Options = %+v ok=%v, want interface", s, ok)
	} else {
		found := false
		for _, m := range s.Members {
			if m.Name == "verbose" {
				found = true
			}
		}
		if !found {
			t.Errorf("Options members missing verbose: %+v", s.Members)
		}
	}
	if s, ok := byName["Pair"]; !ok || s.Kind != "interface" {
		t.Errorf("Pair = %+v ok=%v, want interface (object type alias)", s, ok)
	}
	if s, ok := byName["Alias"]; !ok || s.Kind != "type" {
		t.Errorf("Alias = %+v ok=%v, want type", s, ok)
	}
	if s, ok := byName["Color"]; !ok || s.Kind != "enum" {
		t.Errorf("Color = %+v ok=%v, want enum", s, ok)
	}
	if s, ok := byName["makeGreeter"]; !ok || s.Kind != "func" {
		t.Errorf("makeGreeter = %+v ok=%v, want func after regex/template literals", s, ok)
	}
	if s, ok := byName["arrowFn"]; !ok || s.Kind != "func" {
		t.Errorf("arrowFn = %+v ok=%v, want func", s, ok)
	}
	if s, ok := byName["DefaultThing"]; !ok || s.Kind != "class" {
		t.Errorf("DefaultThing = %+v ok=%v, want class (export default)", s, ok)
	}
	if s, ok := byName["Panel"]; !ok || s.Kind != "func" {
		t.Errorf("Panel = %+v ok=%v, want func (JSX apostrophe file)", s, ok)
	}
	if s, ok := byName["AfterPanel"]; !ok || s.Kind != "class" {
		t.Errorf("AfterPanel = %+v ok=%v, want class after JSX apostrophe", s, ok)
	}
	if _, ok := byName["DeclaredOnly"]; ok {
		t.Errorf(".d.ts symbol DeclaredOnly must not be indexed")
	}

	// Relative import edge src -> src (same dir) is a self-edge and dropped;
	// cross-dir relative imports produce an edge.
	foundTS := false
	for _, p := range idx.Packages {
		if p.Lang == "TS" {
			foundTS = true
		}
	}
	if !foundTS {
		t.Errorf("no TS packages in index: %+v", idx.Packages)
	}
}

// Regression: a function whose return type is an object literal made
// findBodyBrace land inside the type, matchBrace returned -1, and -1+1
// restarted the scan at token 0 forever. Also covers a truncated file
// (unclosed class body) terminating.
func TestAnalyzeTSObjectReturnTypeNoHang(t *testing.T) {
	src := "export function Kbd(props: { children: string }): { ok: boolean } {\n  return { ok: true };\n}\n\nexport class After {\n"
	syms, _, err := analyzeTSFile("x.tsx", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	byName := symbolsByName(t, &Index{Symbols: syms})
	if _, ok := byName["Kbd"]; !ok {
		t.Errorf("Kbd missing: %v", keys(byName))
	}
	if _, ok := byName["After"]; !ok {
		t.Errorf("After missing (truncated class must still index): %v", keys(byName))
	}
}

// Regression cases for the review fixes: each shape previously dropped or
// misattributed a symbol.
func TestAnalyzeTSReviewFixes(t *testing.T) {
	cases := []struct {
		name    string
		src     string
		want    string
		notWant string
	}{
		{"nested generic", "export function f<T extends Array<Array<string>>>(x: T) {}\n", "f", ""},
		{"object constraint", "export function g<T extends {len: number}>(x: T) {}\n", "g", ""},
		{"async arrow paren", "export const f = async (x: number) => x;\n", "f", ""},
		{"async arrow single", "export const f = async x => x;\n", "f", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			syms, _, err := analyzeTSFile("x.ts", []byte(tc.src))
			if err != nil {
				t.Fatal(err)
			}
			byName := symbolsByName(t, &Index{Symbols: syms})
			if _, ok := byName[tc.want]; !ok {
				t.Errorf("%s: %s missing: %v", tc.name, tc.want, keys(byName))
			}
		})
	}

	// Heritage object type: real members win, the type's members do not leak.
	syms, _, err := analyzeTSFile("x.ts", []byte("export interface I extends Record<string, {a: number}> {\n  b: string\n}\n"))
	if err != nil {
		t.Fatal(err)
	}
	byName := symbolsByName(t, &Index{Symbols: syms})
	iv, ok := byName["I"]
	if !ok {
		t.Fatalf("I missing: %v", keys(byName))
	}
	names := keys2(iv.Members)
	if len(names) != 1 || names[0] != "b" {
		t.Errorf("I members = %v, want [b]", names)
	}

	// Constructor parameter properties: swallowed whole, neighbours intact.
	syms, _, err = analyzeTSFile("x.ts", []byte("export class C {\n  constructor(private x: string) {}\n  bar() {}\n  baz: number;\n}\n"))
	if err != nil {
		t.Fatal(err)
	}
	byName = symbolsByName(t, &Index{Symbols: syms})
	cv, ok := byName["C"]
	if !ok {
		t.Fatalf("C missing: %v", keys(byName))
	}
	names = keys2(cv.Members)
	if len(names) != 2 || names[0] != "bar" || names[1] != "baz" {
		t.Errorf("C members = %v, want [bar baz] (no phantom x)", names)
	}

	// Enum EndLine is the closing-brace line.
	syms, _, err = analyzeTSFile("x.ts", []byte("export enum E {\n  A,\n  B,\n}\n"))
	if err != nil {
		t.Fatal(err)
	}
	byName = symbolsByName(t, &Index{Symbols: syms})
	ev, ok := byName["E"]
	if !ok {
		t.Fatalf("E missing: %v", keys(byName))
	}
	if ev.EndLine != 4 {
		t.Errorf("E EndLine = %d, want 4 (closing brace)", ev.EndLine)
	}

	// Get/set pair: one method symbol (IDs stay unique), both members kept.
	syms, _, err = analyzeTSFile("x.ts", []byte("export class C {\n  get x() { return 1; }\n  set x(v: number) {}\n}\n"))
	if err != nil {
		t.Fatal(err)
	}
	byName = symbolsByName(t, &Index{Symbols: syms})
	methodCount := 0
	for _, s := range syms {
		if s.Kind == "method" && s.Name == "x" {
			methodCount++
		}
	}
	if methodCount != 1 {
		t.Errorf("method symbols for x = %d, want 1", methodCount)
	}
	if cv2, ok := byName["C"]; !ok || len(keys2(cv2.Members)) != 2 {
		t.Errorf("C members = %v, want both accessor members", keys2(cv2.Members))
	}

	// Arrow sig keeps its last token.
	syms, _, err = analyzeTSFile("x.ts", []byte("export const f = (x: number) => x + 1;\n"))
	if err != nil {
		t.Fatal(err)
	}
	byName = symbolsByName(t, &Index{Symbols: syms})
	if fv, ok := byName["f"]; !ok || !strings.HasSuffix(strings.TrimSpace(fv.Sig), "1") {
		t.Errorf("f sig = %q, want it to end with the last expression token", fv.Sig)
	}

	// Modifier words used as member names (Map-style get/set, a field
	// named readonly) must register as members, not be eaten as modifiers.
	syms, _, err = analyzeTSFile("x.ts", []byte("export class Dict {\n  get(key: string): string { return \"\"; }\n  set(key: string, v: string) {}\n  readonly: boolean;\n  static() {}\n}\n"))
	if err != nil {
		t.Fatal(err)
	}
	byName = symbolsByName(t, &Index{Symbols: syms})
	dv, ok := byName["Dict"]
	if !ok {
		t.Fatalf("Dict missing: %v", keys(byName))
	}
	names = keys2(dv.Members)
	for _, want := range []string{"get", "set", "readonly", "static"} {
		found := false
		for _, n := range names {
			if n == want {
				found = true
			}
		}
		if !found {
			t.Errorf("Dict members = %v, want member %q present", names, want)
		}
	}

	// String literals are redacted from signatures.
	syms, _, err = analyzeTSFile("x.ts", []byte("export const login = () => fetch(\"/api\", { headers: { Authorization: \"Bearer SUPERSECRETTOKEN123\" } });\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range syms {
		if strings.Contains(s.Sig, "SUPERSECRETTOKEN123") || strings.Contains(s.Sig, "/api") {
			t.Errorf("sig leaked a string literal: %q", s.Sig)
		}
	}
}

// Import specifiers with many names (barrel files) must still resolve.
func TestBuildIndexTSLongImportEdge(t *testing.T) {
	root := t.TempDir()
	names := make([]string, 0, 40)
	for i := 0; i < 40; i++ {
		names = append(names, "N"+string(rune('a'+i%26))+string(rune('0'+i/26)))
	}
	src := "import {\n  " + strings.Join(names, ",\n  ") + "\n} from \"../lib/b\";\nexport class A {}\n"
	writeTSFixture(t, root, "web/a.ts", src)
	writeTSFixture(t, root, "lib/b.ts", "export class B {}\n")

	idx, err := BuildIndex(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range idx.Edges {
		if e.From == "web" && e.To == "lib" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected web->lib edge past the old 24-token cap, edges=%v", idx.Edges)
	}
}

// Folder imports (`from "./components"`) edge to the folder itself.
func TestBuildIndexTSFolderImportEdge(t *testing.T) {
	root := t.TempDir()
	writeTSFixture(t, root, "web/a.ts", "import { C } from \"./components\";\nexport class A {}\n")
	writeTSFixture(t, root, "web/components/index.ts", "export class C {}\n")

	idx, err := BuildIndex(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range idx.Edges {
		if e.From == "web" && e.To == "web/components" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected web->web/components folder edge, edges=%v", idx.Edges)
	}
}

// Declaration files .d.mts/.d.cts are excluded like .d.ts.
func TestBuildIndexTSDeclarationExclusion(t *testing.T) {
	root := t.TempDir()
	writeTSFixture(t, root, "src/types.d.mts", "export interface DeclMts { x: number }\n")
	writeTSFixture(t, root, "src/types.d.cts", "export interface DeclCts { x: number }\n")
	writeTSFixture(t, root, "src/real.mts", "export interface Real { x: number }\n")

	idx, err := BuildIndex(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	byName := symbolsByName(t, idx)
	if _, ok := byName["DeclMts"]; ok {
		t.Errorf(".d.mts symbol must not be indexed")
	}
	if _, ok := byName["DeclCts"]; ok {
		t.Errorf(".d.cts symbol must not be indexed")
	}
	if _, ok := byName["Real"]; !ok {
		t.Errorf("real .mts symbol missing: %v", keys(byName))
	}
}

// File-level .gitignore patterns exclude files, not just directories.
func TestBuildIndexTSGitignoredFiles(t *testing.T) {
	root := t.TempDir()
	writeTSFixture(t, root, ".gitignore", "secret.js\n*.min.js\n")
	writeTSFixture(t, root, "src/secret.js", "export class Secret {}\n")
	writeTSFixture(t, root, "src/x.min.js", "export class Min {}\n")
	writeTSFixture(t, root, "src/kept.js", "export class Kept {}\n")

	idx, err := BuildIndex(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	byName := symbolsByName(t, idx)
	if _, ok := byName["Secret"]; ok {
		t.Errorf("gitignored secret.js symbol must not be indexed")
	}
	if _, ok := byName["Min"]; ok {
		t.Errorf("gitignored *.min.js symbol must not be indexed")
	}
	if _, ok := byName["Kept"]; !ok {
		t.Errorf("kept.js symbol missing: %v", keys(byName))
	}
}

// A mixed Go+TS folder labels its package Mixed; symbol langs stay exact.
func TestBuildIndexMixedDirLang(t *testing.T) {
	root := t.TempDir()
	writeTSFixture(t, root, "pkg/a.go", "package pkg\n\ntype Thing struct{}\n")
	writeTSFixture(t, root, "pkg/b.ts", "export class Widget {}\n")

	idx, err := BuildIndex(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range idx.Packages {
		if p.ID == "pkg" && p.Lang != "Mixed" {
			t.Errorf("pkg lang = %q, want Mixed", p.Lang)
		}
	}
	byName := symbolsByName(t, idx)
	if s, ok := byName["Widget"]; !ok || s.Lang != "TS" {
		t.Errorf("Widget = %+v ok=%v, want TS symbol", s, ok)
	}
}

func TestBuildIndexTSImportEdge(t *testing.T) {
	root := t.TempDir()
	writeTSFixture(t, root, "web/a.ts", "import { b } from \"../lib/b\";\nexport class A {}\n")
	writeTSFixture(t, root, "lib/b.ts", "export class B {}\n")

	idx, err := BuildIndex(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range idx.Edges {
		if e.From == "web" && e.To == "lib" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected web->lib import edge, edges=%v", idx.Edges)
	}
}

// TS 4.9 auto-accessors (`accessor x: number = 0`) and generator methods
// carrying a visibility modifier (`private async *gen()`) each lost part of
// the member: `accessor` was missing from the modifier list, so the member
// name resolved wrong, and the punct reset dropped the visibility
// accumulator at the generator star.
func TestAnalyzeTSAutoAccessorAndGeneratorStar(t *testing.T) {
	// Auto-accessors: the member name is the declared property, not the
	// `accessor` keyword; a field genuinely named `accessor` still counts.
	syms, _, err := analyzeTSFile("x.ts", []byte("export class Store {\n"+
		"  accessor x: number = 0;\n"+
		"  private accessor label: string = \"\";\n"+
		"  accessor: string;\n"+
		"  plain: number;\n"+
		"}\n"))
	if err != nil {
		t.Fatal(err)
	}
	byName := symbolsByName(t, &Index{Symbols: syms})
	sv, ok := byName["Store"]
	if !ok {
		t.Fatalf("Store missing: %v", keys(byName))
	}
	members := map[string]Member{}
	for _, m := range sv.Members {
		members[m.Name] = m
	}
	if m, ok := members["x"]; !ok || m.Kind != "field" || m.Vis != "public" {
		t.Errorf("member x = %+v ok=%v, want public field (accessor is a modifier, not the name)", m, ok)
	}
	if m, ok := members["label"]; !ok || m.Kind != "field" || m.Vis != "private" {
		t.Errorf("member label = %+v ok=%v, want private field", m, ok)
	}
	if m, ok := members["accessor"]; !ok || m.Kind != "field" {
		t.Errorf("member accessor = %+v ok=%v, want the field named accessor", m, ok)
	}
	if _, ok := members["plain"]; !ok {
		t.Errorf("member plain missing: %v", keys2(sv.Members))
	}
	if _, ok := members["number"]; ok {
		t.Errorf("phantom member from the type name leaked: %v", keys2(sv.Members))
	}

	// Generator star keeps the visibility accumulator, in every modifier
	// ordering; a star alone adds no visibility.
	syms, _, err = analyzeTSFile("x.ts", []byte("export class Gen {\n"+
		"  private async *gen(): Generator<number> {\n    yield 1;\n  }\n"+
		"  private *other(): Generator<number> {\n    yield 2;\n  }\n"+
		"  async *plainGen(): Generator<number> {\n    yield 3;\n  }\n"+
		"  private async normal(): Generator<number> {\n    yield 4;\n  }\n"+
		"}\n"))
	if err != nil {
		t.Fatal(err)
	}
	byName = symbolsByName(t, &Index{Symbols: syms})
	gv, ok := byName["Gen"]
	if !ok {
		t.Fatalf("Gen missing: %v", keys(byName))
	}
	members = map[string]Member{}
	for _, m := range gv.Members {
		members[m.Name] = m
	}
	if m, ok := members["gen"]; !ok || m.Kind != "method" || m.Vis != "private" {
		t.Errorf("member gen = %+v ok=%v, want private method (visibility survives the star)", m, ok)
	}
	if m, ok := members["other"]; !ok || m.Kind != "method" || m.Vis != "private" {
		t.Errorf("member other = %+v ok=%v, want private method", m, ok)
	}
	if m, ok := members["plainGen"]; !ok || m.Kind != "method" || m.Vis != "public" {
		t.Errorf("member plainGen = %+v ok=%v, want public method (star alone adds no visibility)", m, ok)
	}
	if m, ok := members["normal"]; !ok || m.Kind != "method" || m.Vis != "private" {
		t.Errorf("member normal = %+v ok=%v, want private method", m, ok)
	}
}

func keys(m map[string]Symbol) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func keys2(ms []Member) []string {
	out := make([]string, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.Name)
	}
	return out
}
