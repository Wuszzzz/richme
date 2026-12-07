// Command mcpcatalog derives the MCP wallet allowlist and parameter reference
// from the same Go routes and JSON types used by the H5 application.
package main

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

type source struct {
	types map[string]ast.Expr
	funcs map[string]*ast.FuncDecl
	pkg   string
}
type operation struct {
	ID         string   `json:"id"`
	Method     string   `json:"method"`
	Path       string   `json:"path"`
	Handler    string   `json:"handler"`
	ReadOnly   bool     `json:"read_only"`
	Parameters []string `json:"path_parameters"`
	Query      []string `json:"query_parameters,omitempty"`
	Body       any      `json:"body_schema,omitempty"`
	Encoding   string   `json:"body_encoding,omitempty"`
}

var packages = map[string]*source{}

func load(dir, pkg string) *source {
	s := &source{map[string]ast.Expr{}, map[string]*ast.FuncDecl{}, pkg}
	files, e := filepath.Glob(filepath.Join(dir, "*.go"))
	must(e)
	for _, p := range files {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		f, e := parser.ParseFile(token.NewFileSet(), p, nil, 0)
		must(e)
		for _, d := range f.Decls {
			switch x := d.(type) {
			case *ast.FuncDecl:
				s.funcs[x.Name.Name] = x
			case *ast.GenDecl:
				for _, sp := range x.Specs {
					if t, ok := sp.(*ast.TypeSpec); ok {
						s.types[t.Name.Name] = t.Type
					}
				}
			}
		}
	}
	packages[pkg] = s
	return s
}
func schema(expr ast.Expr, pkg string, depth int) map[string]any {
	if depth > 10 {
		return map[string]any{}
	}
	switch t := expr.(type) {
	case *ast.StarExpr:
		return schema(t.X, pkg, depth+1)
	case *ast.SelectorExpr:
		if p, ok := t.X.(*ast.Ident); ok {
			return schema(ast.NewIdent(t.Sel.Name), p.Name, depth+1)
		}
	case *ast.Ident:
		kind := ""
		switch t.Name {
		case "string":
			kind = "string"
		case "bool":
			kind = "boolean"
		case "int", "int64", "int32", "uint", "uint64":
			kind = "integer"
		case "float64", "float32":
			kind = "number"
		case "any":
			return map[string]any{}
		}
		if kind != "" {
			return map[string]any{"type": kind}
		}
		if s := packages[pkg]; s != nil {
			if e := s.types[t.Name]; e != nil {
				return schema(e, pkg, depth+1)
			}
		}
	case *ast.ArrayType:
		return map[string]any{"type": "array", "items": schema(t.Elt, pkg, depth+1)}
	case *ast.MapType:
		return map[string]any{"type": "object", "additionalProperties": schema(t.Value, pkg, depth+1)}
	case *ast.StructType:
		props := map[string]any{}
		for _, field := range t.Fields.List {
			if len(field.Names) == 0 {
				continue
			}
			name := field.Names[0].Name
			if !ast.IsExported(name) {
				continue
			}
			if field.Tag != nil {
				tag, _ := strconv.Unquote(field.Tag.Value)
				if j := reflect.StructTag(tag).Get("json"); j != "" {
					name = strings.Split(j, ",")[0]
				}
			}
			if name == "-" {
				continue
			}
			props[name] = schema(field.Type, pkg, depth+1)
		}
		return map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	}
	return map[string]any{}
}
func reference(fn string, seen map[string]bool) (any, []string, string) {
	if seen[fn] {
		return nil, nil, ""
	}
	seen[fn] = true
	f := packages["ledger"].funcs[fn]
	if f == nil {
		return nil, nil, ""
	}
	vars := map[string]ast.Expr{}
	var body any
	queries := map[string]bool{}
	encoding := ""
	helpers := []string{}
	ast.Inspect(f.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.ValueSpec:
			for _, name := range x.Names {
				vars[name.Name] = x.Type
			}
		case *ast.CallExpr:
			if sel, ok := x.Fun.(*ast.SelectorExpr); ok {
				if a, ok := sel.X.(*ast.Ident); ok && a.Name == "s" {
					helpers = append(helpers, sel.Sel.Name)
				}
				if sel.Sel.Name == "FormFile" {
					encoding = "multipart"
				}
				if sel.Sel.Name == "Get" || sel.Sel.Name == "FormValue" {
					if len(x.Args) > 0 {
						if lit, ok := x.Args[0].(*ast.BasicLit); ok {
							v, _ := strconv.Unquote(lit.Value)
							if v != "" && !strings.Contains(v, "-") {
								queries[v] = true
							}
						}
					}
				}
			}
			if ident, ok := x.Fun.(*ast.Ident); ok && (ident.Name == "decode" || ident.Name == "decodeLimit") && len(x.Args) > 2 {
				if ptr, ok := x.Args[2].(*ast.UnaryExpr); ok {
					if v, ok := ptr.X.(*ast.Ident); ok {
						if expr := vars[v.Name]; expr != nil {
							body = schema(expr, "ledger", 0)
							encoding = "json"
						}
					}
				}
			}
		}
		return true
	})
	for _, name := range helpers {
		if body == nil {
			b, q, e := reference(name, seen)
			if b != nil {
				body = b
			}
			if encoding == "" {
				encoding = e
			}
			for _, key := range q {
				queries[key] = true
			}
		}
	}
	q := []string{}
	for key := range queries {
		q = append(q, key)
	}
	sort.Strings(q)
	return body, q, encoding
}
func main() {
	ledger := load(".", "ledger")
	load("../pixiucore", "pixiucore")
	ops := []operation{}
	for _, f := range ledger.funcs {
		ast.Inspect(f.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) < 2 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "HandleFunc" {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok {
				return true
			}
			pattern, _ := strconv.Unquote(lit.Value)
			parts := strings.SplitN(pattern, " ", 2)
			if len(parts) != 2 {
				return true
			}
			method, path := parts[0], parts[1]
			allowed := strings.HasPrefix(path, "/api/books/{book}/") || pattern == "GET /api/books" || pattern == "GET /api/me" || pattern == "POST /api/full/books"
			if !allowed || (strings.Contains(path, "/members") && method != "GET") || strings.Contains(path, "/push") || strings.Contains(path, "/xiaobei/") || strings.HasSuffix(path, "/deletion-preview") {
				return true
			}
			handler := ""
			ast.Inspect(call.Args[1], func(n ast.Node) bool {
				if s, ok := n.(*ast.SelectorExpr); ok && s.Sel.Name != "protected" {
					handler = s.Sel.Name
				}
				return true
			})
			body, q, encoding := reference(handler, map[string]bool{})
			params := []string{}
			for _, p := range strings.Split(path, "/") {
				if strings.HasPrefix(p, "{") {
					params = append(params, strings.Trim(p, "{}"))
				}
			}
			read := method == "GET" || strings.Contains(path, "/preview") || path == "/api/books/{book}/native/reports/query" || path == "/api/books/{book}/native/reports/cashflow" || strings.HasSuffix(path, "/statements/inspect") || strings.HasSuffix(path, "/security-fee-preview")
			ops = append(ops, operation{pattern, method, path, handler, read, params, q, body, encoding})
			return true
		})
	}
	sort.Slice(ops, func(i, j int) bool { return ops[i].ID < ops[j].ID })
	b, e := json.MarshalIndent(ops, "", "  ")
	must(e)
	must(os.WriteFile("mcp_operations.json", append(b, '\n'), 0644))
}
func must(e error) {
	if e != nil {
		panic(e)
	}
}
