package application

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const storeCapabilityModule = "cyberagent-workbench"

// A probe compares the store with a capability interface at run time. Once the
// production store stops satisfying that interface, the probe quietly removes a
// tool or a path, because nothing else in this package mentions the interface.
type storeCapabilityProbe struct {
	file, expression string
	line             int
	methods          map[string]string
	// uncheckable is set when the scanner cannot read what the probe requires.
	uncheckable error
}

type declaredType struct {
	expr    ast.Expr
	imports map[string]string
}

type packageSources struct {
	path        string
	interfaces  map[string]declaredType
	aliases     map[string]declaredType
	typeTargets map[string]declaredType
	methods     map[string]map[string]string
}

// sourceReader parses the non-test Go sources of one package per directory.
type sourceReader struct {
	t     *testing.T
	root  string
	cache map[string]*packageSources
}

var predeclaredTypes = map[string]bool{
	"bool": true, "string": true, "int": true, "int8": true, "int16": true, "int32": true, "int64": true,
	"uint": true, "uint8": true, "uint16": true, "uint32": true, "uint64": true, "uintptr": true,
	"float32": true, "float64": true, "complex64": true, "complex128": true, "error": true,
	"any": true, "comparable": true,
}

// TestSQLiteStoreSatisfiesEveryProbedCapability fails as soon as a capability
// that this package discovers on the store by type assertion drifts away from
// the one production store. Renaming, removing, adding or changing a method on
// either side reports every probe that no longer holds.
func TestSQLiteStoreSatisfiesEveryProbedCapability(t *testing.T) {
	reader := newSourceReader(t)
	production := reader.load("internal/store").methods["SQLiteStore"]
	if len(production) == 0 {
		t.Fatal("no SQLiteStore methods were found")
	}
	probes, sites := storeCapabilityProbes(t, reader)
	if sites == 0 {
		t.Fatal("no store capability probes were found; this scanner or this test is stale")
	}
	files := map[string]bool{}
	for _, probe := range probes {
		files[probe.file] = true
		if probe.uncheckable != nil {
			t.Errorf("%s:%d: %s cannot be checked, so its capability could be lost silently: %v; "+
				"extend store_capability_conformance_test.go to read it",
				probe.file, probe.line, probe.expression, probe.uncheckable)
			continue
		}
		var broken []string
		for name, signature := range probe.methods {
			current, present := production[name]
			switch {
			case !present:
				broken = append(broken, name+" (absent from the store)")
			case current != signature:
				broken = append(broken, fmt.Sprintf("%s (probe wants %s; store has %s)", name, signature, current))
			}
		}
		if len(broken) == 0 {
			continue
		}
		sort.Strings(broken)
		t.Errorf("%s:%d: %s no longer holds for the production store: %s",
			probe.file, probe.line, probe.expression, strings.Join(broken, ", "))
	}
	t.Logf("checked %d store capability probes in %d files", len(probes), len(files))
}

// storeCapabilityProbes returns every capability probe and counts every probe
// site, including the ones that carry no capability.
func storeCapabilityProbes(t *testing.T, reader *sourceReader) ([]storeCapabilityProbe, int) {
	t.Helper()
	directory, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	packages, err := parser.ParseDir(fset, directory, nonTestGoFile, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	sources := reader.load("internal/application")
	var probes []storeCapabilityProbe
	sites := 0
	for _, pkg := range packages {
		for _, file := range pkg.Files {
			ast.Inspect(file, func(node ast.Node) bool {
				assertion, ok := node.(*ast.TypeAssertExpr)
				if !ok {
					return true
				}
				if !isStoreOperand(assertion.X) {
					if !mentionsStore(assertion.X) {
						return true
					}
					// Leaving with an unread probe is the failure this test exists for.
					probes = append(probes, storeCapabilityProbe{
						file: filepath.Base(fset.Position(assertion.Pos()).Filename), line: fset.Position(assertion.Pos()).Line,
						expression:  exprString(fset, assertion),
						uncheckable: errors.New("the store is asserted through an expression the scanner does not follow"),
					})
					return true
				}
				if !isCapabilityExpression(assertion.Type) {
					return true
				}
				sites++
				probe := storeCapabilityProbe{file: filepath.Base(fset.Position(assertion.Pos()).Filename),
					line: fset.Position(assertion.Pos()).Line}
				if assertion.Type == nil {
					probe.expression = exprString(fset, assertion.X) + ".(type)"
					probe.uncheckable = errors.New("a type switch over the store is not read; assert each capability interface")
				} else {
					probe.expression = exprString(fset, assertion.X) + ".(" + exprString(fset, assertion.Type) + ")"
					probe.methods, probe.uncheckable = capabilityMethods(assertion.Type, fileImports(file), sources, reader,
						map[string]bool{})
				}
				probes = append(probes, probe)
				return true
			})
		}
	}
	sort.Slice(probes, func(i, j int) bool {
		if probes[i].file != probes[j].file {
			return probes[i].file < probes[j].file
		}
		return probes[i].line < probes[j].line
	})
	return probes, sites
}

// isStoreOperand recognizes the store field or parameter, also behind a
// conversion to any, which is how a narrow interface is widened before a probe.
func isStoreOperand(expression ast.Expr) bool {
	for {
		conversion, ok := expression.(*ast.CallExpr)
		if !ok || len(conversion.Args) != 1 {
			break
		}
		switch converted := conversion.Fun.(type) {
		case *ast.Ident:
			if converted.Name != "any" {
				return false
			}
		case *ast.InterfaceType:
			if len(converted.Methods.List) != 0 {
				return false
			}
		default:
			return false
		}
		expression = conversion.Args[0]
	}
	switch operand := expression.(type) {
	case *ast.Ident:
		return operand.Name == "store"
	case *ast.SelectorExpr:
		return operand.Sel != nil && operand.Sel.Name == "store"
	}
	return false
}

// mentionsStore reports an operand that names the store in a shape
// isStoreOperand does not follow, such as a call or an index.
func mentionsStore(expression ast.Expr) bool {
	found := false
	ast.Inspect(expression, func(node ast.Node) bool {
		switch named := node.(type) {
		case *ast.Ident:
			found = found || named.Name == "store"
		case *ast.SelectorExpr:
			found = found || named.Sel.Name == "store"
		}
		return !found
	})
	return found
}

// An assertion to a pointer, a function or a literal value narrows a concrete
// type. Only an interface can be a capability that comes and goes.
func isCapabilityExpression(expression ast.Expr) bool {
	switch expression.(type) {
	case *ast.StarExpr, *ast.FuncType, *ast.ArrayType, *ast.MapType, *ast.StructType, *ast.BasicLit:
		return false
	}
	return true
}

// capabilityMethods returns the method names and signatures a probe requires.
// An assertion to any carries no capability and yields none.
func capabilityMethods(expression ast.Expr, imports map[string]string, sources *packageSources,
	reader *sourceReader, visiting map[string]bool,
) (map[string]string, error) {
	methods := map[string]string{}
	err := collectCapabilityMethods(expression, imports, sources, reader, visiting, methods)
	return methods, err
}

func collectCapabilityMethods(expression ast.Expr, imports map[string]string, sources *packageSources,
	reader *sourceReader, visiting map[string]bool, methods map[string]string,
) error {
	switch capability := expression.(type) {
	case *ast.ParenExpr:
		return collectCapabilityMethods(capability.X, imports, sources, reader, visiting, methods)
	case *ast.InterfaceType:
		for _, field := range capability.Methods.List {
			if len(field.Names) > 0 {
				signature := signatureString(field.Type.(*ast.FuncType), imports, sources)
				for _, name := range field.Names {
					methods[name.Name] = signature
				}
				continue
			}
			if err := collectCapabilityMethods(field.Type, imports, sources, reader, visiting, methods); err != nil {
				return err
			}
		}
		return nil
	case *ast.Ident:
		if capability.Name == "any" {
			return nil
		}
		if declared, ok := sources.interfaces[capability.Name]; ok {
			return collectCapabilityMethods(declared.expr, declared.imports, sources, reader, visiting, methods)
		}
		if declared, ok := sources.typeTargets[capability.Name]; ok {
			return collectCapabilityMethods(declared.expr, declared.imports, sources, reader, visiting, methods)
		}
		return fmt.Errorf("%s is not an interface declared in the same package", capability.Name)
	case *ast.SelectorExpr:
		qualifier, ok := capability.X.(*ast.Ident)
		if !ok {
			return fmt.Errorf("unsupported capability %s", exprString(nil, capability))
		}
		path, ok := imports[qualifier.Name]
		if !ok {
			return fmt.Errorf("%s is not a known import", qualifier.Name)
		}
		if !strings.HasPrefix(path, storeCapabilityModule+"/") {
			return fmt.Errorf("%s is imported from outside this module", qualifier.Name)
		}
		directory := strings.TrimPrefix(path, storeCapabilityModule+"/")
		key := path + "." + capability.Sel.Name
		if visiting[key] {
			return nil
		}
		visiting[key] = true
		target := reader.load(directory)
		declared, ok := target.interfaces[capability.Sel.Name]
		if !ok {
			return fmt.Errorf("%s is not an interface", exprString(nil, capability))
		}
		return collectCapabilityMethods(declared.expr, declared.imports, target, reader, visiting, methods)
	}
	return fmt.Errorf("unsupported capability %s", exprString(nil, expression))
}

func nonTestGoFile(info os.FileInfo) bool {
	return strings.HasSuffix(info.Name(), ".go") && !strings.HasSuffix(info.Name(), "_test.go")
}

// fileImports maps every import qualifier to its path.
func fileImports(file *ast.File) map[string]string {
	imports := map[string]string{}
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		name := filepath.Base(path)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		imports[name] = path
	}
	return imports
}

func newSourceReader(t *testing.T) *sourceReader {
	t.Helper()
	directory, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Clean(filepath.Join(directory, "..", ".."))
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil || !strings.Contains(string(data), "module "+storeCapabilityModule+"\n") {
		t.Fatalf("the module root was not found above %s", directory)
	}
	return &sourceReader{t: t, root: root, cache: map[string]*packageSources{}}
}

func (reader *sourceReader) load(directory string) *packageSources {
	t := reader.t
	t.Helper()
	if sources, ok := reader.cache[directory]; ok {
		return sources
	}
	packages, err := parser.ParseDir(token.NewFileSet(), filepath.Join(reader.root, filepath.FromSlash(directory)),
		nonTestGoFile, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	sources := newPackageSources(storeCapabilityModule + "/" + directory)
	for _, pkg := range packages {
		for _, file := range pkg.Files {
			indexFile(sources, file)
		}
	}
	reader.cache[directory] = sources
	return sources
}

func newPackageSources(path string) *packageSources {
	return &packageSources{path: path, interfaces: map[string]declaredType{}, aliases: map[string]declaredType{},
		typeTargets: map[string]declaredType{}, methods: map[string]map[string]string{}}
}

func indexFile(sources *packageSources, file *ast.File) {
	imports := fileImports(file)
	for _, declaration := range file.Decls {
		switch declaration := declaration.(type) {
		case *ast.GenDecl:
			if declaration.Tok != token.TYPE {
				continue
			}
			for _, spec := range declaration.Specs {
				spec := spec.(*ast.TypeSpec)
				declared := declaredType{expr: spec.Type, imports: imports}
				if _, ok := spec.Type.(*ast.InterfaceType); ok {
					sources.interfaces[spec.Name.Name] = declared
				} else {
					sources.typeTargets[spec.Name.Name] = declared
					if spec.Assign.IsValid() {
						sources.aliases[spec.Name.Name] = declared
					}
				}
			}
		case *ast.FuncDecl:
			if declaration.Recv == nil || len(declaration.Recv.List) != 1 {
				continue
			}
			receiver := declaration.Recv.List[0].Type
			if pointer, ok := receiver.(*ast.StarExpr); ok {
				receiver = pointer.X
			}
			name, ok := receiver.(*ast.Ident)
			if !ok {
				continue
			}
			if sources.methods[name.Name] == nil {
				sources.methods[name.Name] = map[string]string{}
			}
			sources.methods[name.Name][declaration.Name.Name] = signatureString(declaration.Type, imports, sources)
		}
	}
}

// signatureString prints a declaration without parameter names and with every
// type spelled as its import path, so an interface method declared in another
// package compares equal to its implementation.
func signatureString(declaration *ast.FuncType, imports map[string]string, sources *packageSources) string {
	list := func(fields *ast.FieldList) string {
		var types []string
		if fields != nil {
			for _, field := range fields.List {
				count := len(field.Names)
				if count == 0 {
					count = 1
				}
				for ; count > 0; count-- {
					types = append(types, typeString(field.Type, imports, sources))
				}
			}
		}
		return strings.Join(types, ", ")
	}
	results, count := "", 0
	if declaration.Results != nil {
		for _, field := range declaration.Results.List {
			count += max(len(field.Names), 1)
		}
	}
	if count == 1 {
		results = " " + list(declaration.Results)
	} else if count > 1 {
		results = " (" + list(declaration.Results) + ")"
	}
	return "func(" + list(declaration.Params) + ")" + results
}

func typeString(expression ast.Expr, imports map[string]string, sources *packageSources) string {
	switch typed := expression.(type) {
	case *ast.ParenExpr:
		return typeString(typed.X, imports, sources)
	case *ast.Ident:
		switch typed.Name {
		case "byte":
			return "uint8"
		case "rune":
			return "int32"
		case "any":
			return "interface{}"
		}
		if predeclaredTypes[typed.Name] {
			return typed.Name
		}
		if alias, ok := sources.aliases[typed.Name]; ok {
			return typeString(alias.expr, alias.imports, sources)
		}
		return sources.path + "." + typed.Name
	case *ast.SelectorExpr:
		if qualifier, ok := typed.X.(*ast.Ident); ok {
			if path, ok := imports[qualifier.Name]; ok {
				return path + "." + typed.Sel.Name
			}
		}
	case *ast.StarExpr:
		return "*" + typeString(typed.X, imports, sources)
	case *ast.Ellipsis:
		return "..." + typeString(typed.Elt, imports, sources)
	case *ast.ArrayType:
		if typed.Len == nil {
			return "[]" + typeString(typed.Elt, imports, sources)
		}
		return "[" + exprString(nil, typed.Len) + "]" + typeString(typed.Elt, imports, sources)
	case *ast.MapType:
		return "map[" + typeString(typed.Key, imports, sources) + "]" + typeString(typed.Value, imports, sources)
	case *ast.ChanType:
		switch typed.Dir {
		case ast.SEND:
			return "chan<- " + typeString(typed.Value, imports, sources)
		case ast.RECV:
			return "<-chan " + typeString(typed.Value, imports, sources)
		default:
			return "chan " + typeString(typed.Value, imports, sources)
		}
	case *ast.FuncType:
		return signatureString(typed, imports, sources)
	case *ast.IndexExpr:
		return typeString(typed.X, imports, sources) + "[" + typeString(typed.Index, imports, sources) + "]"
	case *ast.IndexListExpr:
		var indices []string
		for _, index := range typed.Indices {
			indices = append(indices, typeString(index, imports, sources))
		}
		return typeString(typed.X, imports, sources) + "[" + strings.Join(indices, ", ") + "]"
	}
	return exprString(nil, expression)
}

func exprString(fset *token.FileSet, expression ast.Expr) string {
	if fset == nil {
		fset = token.NewFileSet()
	}
	var buffer bytes.Buffer
	if err := printer.Fprint(&buffer, fset, expression); err != nil {
		return "<expression>"
	}
	return buffer.String()
}

// A capability declared in another package spells its types without a
// qualifier, and grouped parameters such as "runID, callID string" are one
// field. The comparison key must not depend on either spelling.
func TestStoreCapabilitySignatureSpelling(t *testing.T) {
	const source = `package fixture

import (
	"context"
	"time"

	thing "example.invalid/thing"
)

type Alias = thing.Value

type Callback func(first, second string, rest ...thing.Value) (time.Time, Alias)

type Capability interface {
	Lookup(context.Context, Callback,
		func(first, second string, rest ...thing.Value) (time.Time, Alias),
		map[string][]*thing.Value, chan<- int, []byte, any) (int, error)
}
`
	file, err := parser.ParseFile(token.NewFileSet(), "fixture.go", source, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	sources := newPackageSources("fixture")
	indexFile(sources, file)
	reader := &sourceReader{t: t, root: t.TempDir(), cache: map[string]*packageSources{}}
	methods, err := capabilityMethods(ast.NewIdent("Capability"), fileImports(file), sources, reader,
		map[string]bool{})
	if err != nil {
		t.Fatal(err)
	}
	// A defined type keeps its name; only an alias is replaced by its target.
	const want = "func(context.Context, fixture.Callback, " +
		"func(string, string, ...example.invalid/thing.Value) (time.Time, example.invalid/thing.Value), " +
		"map[string][]*example.invalid/thing.Value, chan<- int, []uint8, interface{}) (int, error)"
	if got := methods["Lookup"]; got != want {
		t.Fatalf("Lookup signature\n got %s\nwant %s", got, want)
	}
	if len(methods) != 1 {
		t.Fatalf("unexpected capability methods: %v", methods)
	}
}

// A probe the scanner cannot see is a capability that can be lost without a
// failure. Every assertion that names the store is either followed or reported.
func TestStoreCapabilityProbeShapes(t *testing.T) {
	const source = `package fixture

type Capability interface{ Lookup(string) error }

func shapes(s *service, store base) {
	_, _ = s.store.(Capability)
	_, _ = any(s.store).(Capability)
	_, _ = any(store).(Capability)
	_, _ = interface{}(s.store).(Capability)
	_, _ = widen(s.store).(Capability)
	_, _ = s.stores[0].(Capability)
	_, _ = other.store.(Capability)
	_, _ = value.(Capability)
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "shapes.go", source, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	var followed, unread int
	ast.Inspect(file, func(node ast.Node) bool {
		assertion, ok := node.(*ast.TypeAssertExpr)
		if !ok {
			return true
		}
		switch {
		case isStoreOperand(assertion.X):
			followed++
		case mentionsStore(assertion.X):
			unread++
			if expression := exprString(fset, assertion.X); expression != "widen(s.store)" {
				t.Fatalf("unexpected unread operand %q", expression)
			}
		}
		return true
	})
	if followed != 5 || unread != 1 {
		t.Fatalf("followed %d probes and left %d unread; want 5 and 1", followed, unread)
	}
}
