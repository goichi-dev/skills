package tests

import (
	"encoding/json"
	"go/importer"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	inline = regexp.MustCompile("`[^`\n]+`")
	named  = regexp.MustCompile(`\b(c|app|goichi|middleware|websocket|session|httpclient|pubsub|mcp|grpc|workers)\.([A-Z]\w*)`)
	block  = regexp.MustCompile("(?ms)^```.*?^```$")
)

// TestNamesInTextExist looks up the names the text mentions outside the examples.
func TestNamesInTextExist(t *testing.T) {
	imp := importer.ForCompiler(token.NewFileSet(), "gc", exports(t, packages))
	scope := map[string]*types.Package{}
	for name, p := range map[string]string{
		"goichi": "", "middleware": "/middleware", "websocket": "/protocol/websocket", "session": "/session",
		"httpclient": "/httpclient", "pubsub": "/pubsub", "mcp": "/protocol/mcp", "grpc": "/protocol/grpc",
	} {
		pkg, err := imp.Import(module + p)
		if err != nil {
			t.Fatal(err)
		}
		scope[name] = pkg
	}
	workers, err := importer.ForCompiler(token.NewFileSet(), "gc", exports(t, workerPackages, "GOOS=js", "GOARCH=wasm")).Import(module + "/workers")
	if err != nil {
		t.Fatal(err)
	}
	scope["workers"] = workers
	exists := func(on, name string) bool {
		of := map[string]string{"c": "Context", "app": "App"}[on]
		if of == "" {
			return scope[on].Scope().Lookup(name) != nil
		}
		has := func(pkg, of string) bool {
			typ := types.Unalias(scope[pkg].Scope().Lookup(of).Type())
			if _, ok := typ.(*types.Pointer); !ok {
				typ = types.NewPointer(typ)
			}
			obj, _, _ := types.LookupFieldOrMethod(typ, true, scope[pkg], name)
			return obj != nil
		}
		return has("goichi", of) || on == "c" && has("websocket", "Conn")
	}
	if exists("c", "SendString") || !exists("c", "Param") {
		t.Fatal("the lookup does not work")
	}
	files, _ := filepath.Glob("../plugins/goichi/skills/*/SKILL.md")
	seen := 0
	for _, f := range append(files, "../README.md") {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		text := block.ReplaceAllString(strings.ReplaceAll(string(raw), "\r\n", "\n"), "")
		for _, code := range inline.FindAllString(text, -1) {
			if code == "`c.Next()`" {
				continue // named as what goichi does not have
			}
			for _, m := range named.FindAllStringSubmatch(code, -1) {
				seen++
				if !exists(m[1], m[2]) {
					t.Errorf("%s: goichi has no %s", f, m[0])
				}
			}
		}
	}
	if seen < 50 {
		t.Errorf("only %d names found", seen)
	}
}

func TestManifests(t *testing.T) {
	read := func(f string) (v map[string]any) {
		raw, err := os.ReadFile("../" + f)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if v["name"] != "goichi" {
			t.Errorf("%s: name %v", f, v["name"])
		}
		return v
	}
	read(".claude-plugin/marketplace.json")
	read(".agents/plugins/marketplace.json")
	claude, codex := read("plugins/goichi/.claude-plugin/plugin.json"), read("plugins/goichi/.codex-plugin/plugin.json")
	if v, _ := claude["version"].(string); v == "" || v != codex["version"] {
		t.Errorf("versions %v and %v", claude["version"], codex["version"])
	}
	dirs, _ := filepath.Glob("../plugins/goichi/skills/*")
	for _, d := range dirs {
		raw, err := os.ReadFile(filepath.Join(d, "SKILL.md"))
		if err != nil {
			t.Error(err)
			continue
		}
		lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
		if len(lines) < 4 || lines[0] != "---" || lines[1] != "name: "+filepath.Base(d) || !strings.HasPrefix(lines[2], "description: ") || lines[3] != "---" {
			t.Errorf("%s: the front matter is not name and description", d)
			continue
		}
		description := strings.TrimPrefix(lines[2], "description: ")
		if len(description) > 1024 || strings.Contains(description, ": ") || strings.Contains(description, " #") {
			t.Errorf("%s: the description is too long, or no plain YAML text", d)
		}
	}
}
