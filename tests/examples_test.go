package tests

import (
	"bytes"
	"errors"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/goichi-dev/goichi"

var (
	fence   = regexp.MustCompile("(?ms)^```go\n(.*?)^```$")
	imports = regexp.MustCompile(`(?m)^import (\((?s:.*?)\n\)|"[^"]+")\n`)

	// packages an example may use without importing them.
	packages = []string{
		"context", "database/sql", "errors", "log", "log/slog", "net/http", "net/http/httptest", "os", "testing", "time",
		module, module + "/middleware", module + "/protocol/mcp", module + "/protocol/websocket", module + "/pubsub", module + "/session", module + "/httpclient", module + "/protocol/grpc",
	}
	// packages of the examples for a Worker, which are built for js/wasm.
	workerPackages = []string{
		"context", "errors", "log", "net/http", "slices", "syscall/js", "time", module, module + "/middleware", module + "/webpush", module + "/workers",
		module + "-orm", module + "-orm/d1js", "github.com/syumai/workers-go/cloudflare/d1", "github.com/syumai/workers-go/cloudflare/fetch",
	}
	// supplied declares the names an example leaves to the reader, unless it declares them itself.
	supplied = map[string]string{
		"app":         "var app *goichi.App",
		"Order":       "type Order struct{}",
		"Orders":      "type Orders struct{}\nfunc (*Orders) Create(context.Context, any) (Order, error) { panic(0) }\nfunc (*Orders) Find(context.Context, string) (Order, error) { panic(0) }",
		"orders":      "var orders *Orders",
		"jwtConfig":   "var jwtConfig middleware.JWTConfig",
		"login":       "var login goichi.Handler",
		"me":          "var me goichi.Handler",
		"pay":         "var pay goichi.Handler",
		"prices":      "var prices goichi.Handler",
		"report":      "var report goichi.Handler",
		"newApp":      "func newApp() *goichi.App { panic(0) }",
		"partners":    "var partners map[string]string",
		"partnerAuth": "func partnerAuth(map[string]string) goichi.Middleware { panic(0) }",
	}
)

type example struct {
	name, code string
}

func examples(t *testing.T) (all []example) {
	t.Helper()
	files, err := filepath.Glob("../plugins/goichi/skills/*/SKILL.md")
	if err != nil || len(files) == 0 {
		t.Fatalf("no skills found: %v", err)
	}
	files = append(files, "../README.md")
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		text := strings.ReplaceAll(string(raw), "\r\n", "\n")
		blocks := fence.FindAllStringSubmatchIndex(text, -1)
		if n := strings.Count(text, "```go\n"); n != len(blocks) {
			t.Fatalf("%s: %d Go examples, %d of them read", f, n, len(blocks))
		}
		for _, b := range blocks {
			line := 1 + strings.Count(text[:b[0]], "\n")
			all = append(all, example{path.Base(path.Dir(filepath.ToSlash(f))) + ":" + strconv.Itoa(line), text[b[2]:b[3]]})
		}
	}
	return all
}

// file makes a whole Go file of an example, which may be a program, declarations or statements.
func file(fset *token.FileSet, code string) (*ast.File, bool, error) {
	if strings.HasPrefix(strings.TrimPrefix(code, "//go:build js && wasm\n\n"), "package ") {
		f, err := parser.ParseFile(fset, "example.go", code, 0)
		return f, true, err
	}
	head := strings.Join(imports.FindAllString(code, -1), "")
	body := imports.ReplaceAllString(code, "")
	f, err := parser.ParseFile(fset, "example.go", "package p\n"+head+body, 0)
	if err != nil {
		f, err = parser.ParseFile(fset, "example.go", "package p\n"+head+"func _() {\n"+body+"\n}", 0)
	}
	if err != nil {
		return nil, false, err
	}
	known := map[string]bool{}
	for _, i := range f.Imports {
		p, _ := strconv.Unquote(i.Path.Value)
		known[p] = true
	}
	used := map[string]bool{}
	for _, id := range f.Unresolved {
		used[id.Name] = true
	}
	var add []ast.Spec
	for _, p := range packages {
		if used[path.Base(p)] && !known[p] {
			spec := &ast.ImportSpec{Path: &ast.BasicLit{Kind: token.STRING, Value: strconv.Quote(p)}}
			add = append(add, spec)
			f.Imports = append(f.Imports, spec)
		}
	}
	if len(add) > 0 {
		f.Decls = append([]ast.Decl{&ast.GenDecl{Tok: token.IMPORT, Lparen: 1, Specs: add}}, f.Decls...)
	}
	return f, false, nil
}

// exports finds the compiled export data of the packages the examples may import.
func exports(t *testing.T, packages []string, env ...string) importer.Lookup {
	t.Helper()
	cmd := exec.Command("go", append([]string{"list", "-export", "-deps", "-f", "{{if .Export}}{{.ImportPath}}\t{{.Export}}{{end}}"}, packages...)...)
	cmd.Env = append(os.Environ(), env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, stderr.String())
	}
	at := map[string]string{}
	for l := range strings.Lines(string(out)) {
		if p, f, ok := strings.Cut(strings.TrimSpace(l), "\t"); ok {
			at[p] = f
		}
	}
	return func(p string) (io.ReadCloser, error) {
		if at[p] == "" {
			return nil, errors.New("not in the list of packages an example may use: " + p)
		}
		return os.Open(at[p])
	}
}

func check(fset *token.FileSet, imp types.Importer, code string) (problems []string) {
	f, program, err := file(fset, code)
	if err != nil {
		return []string{err.Error()}
	}
	files := []*ast.File{f}
	if !program {
		rest := "package p\nimport (\n\"context\"\n\"" + module + "\"\n\"" + module + "/middleware\"\n)\nvar _ context.Context\nvar _ goichi.Map\nvar _ middleware.JWTConfig\n"
		for name, decl := range supplied {
			if f.Scope.Lookup(name) == nil {
				rest += decl + "\n"
			}
		}
		g, err := parser.ParseFile(fset, "supplied.go", rest, 0)
		if err != nil {
			return []string{err.Error()}
		}
		files = append(files, g)
	}
	conf := types.Config{Importer: imp, Error: func(err error) {
		var e types.Error
		if !errors.As(err, &e) {
			problems = append(problems, err.Error())
			return
		}
		if !program && strings.HasPrefix(e.Msg, "declared and not used") {
			return
		}
		problems = append(problems, e.Msg)
	}}
	_, _ = conf.Check("p", fset, files, nil)
	return problems
}

func TestExamplesCompile(t *testing.T) {
	fset := token.NewFileSet()
	imp := importer.ForCompiler(fset, "gc", exports(t, packages))
	worker := importer.ForCompiler(fset, "gc", exports(t, workerPackages, "GOOS=js", "GOARCH=wasm"))
	all := examples(t)
	if len(all) < 10 {
		t.Fatalf("only %d examples found", len(all))
	}
	for _, e := range all {
		t.Run(e.name, func(t *testing.T) {
			imp := imp
			if strings.HasPrefix(e.code, "//go:build js && wasm\n") {
				imp = worker
			}
			for _, p := range check(fset, imp, e.code) {
				t.Error(p)
			}
		})
	}

	for _, wrong := range []string{
		"app := goichi.New()\napp.Get(\"/\", nil)\n",
		"app := goichi.New()\napp.Use(middleware.Helmet())\n",
		"var c goichi.Context\n_ = c.SendString(\"x\")\n",
		"goichi.New(goichi.Config{Prefork: true})\n",
		"undeclared()\n",
		"app.Get(\"/\", nil)\n",
	} {
		if len(check(fset, imp, wrong)) == 0 {
			t.Errorf("the check lets this pass:\n%s", wrong)
		}
	}
	for _, body := range []string{"workers.Listen(workers.NewRouter())", "workers.Serve(goichi.New())"} {
		wrong := "//go:build js && wasm\n\npackage main\nimport (\n\"" + module + "\"\n\"" + module + "/workers\"\n)\nvar _ goichi.Map\nfunc main() { " + body + " }\n"
		if len(check(fset, worker, wrong)) == 0 {
			t.Errorf("the check lets this pass:\n%s", wrong)
		}
	}
}
