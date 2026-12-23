package uicc

import (
	"go/build"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const module = "github.com/gomaja-labs/go-uicc"

// Allowed direct production imports. Leave protocol layers independent
// of their consumers. Test helpers are listed but have no production users.
var allowed = map[string][]string{
	".":                 nil,
	"aid":               nil,
	"fs":                nil,
	"internal/tlv":      nil,
	"internal/testutil": nil,
	"internal/eftest":   {"ef", "fcp", "fs", "internal/testutil"},
	"apdu":              {"aid", "fs"},
	"bertlv":            {"internal/tlv"},
	"ctlv":              {"internal/tlv"},
	"fcp":               {"bertlv", "fs"},
	"ef":                {"fcp", "fs"},
	"ef/uicc":           {"aid", "bertlv", "ef", "fcp", "fs"},
	"ef/usim":           {"bertlv", "ef", "fs"},
	"ef/isim":           {"bertlv", "ef", "fs"},
	"ef/telecom":        {"ctlv", "ef", "fs", "internal/tlv"},
	"cat":               {"aid", "apdu", "bertlv", "ctlv", "ef/usim", "fs"},
	"card":              {"apdu"},
	"transport/at":      {"aid", "apdu", "card", "fs"},
	"sim":               {"aid", "apdu", "bertlv", "cat", "fcp", "fs"},
	"cmd/uicc":          {"aid", "apdu", "bertlv", "card", "cat", "ctlv", "ef", "ef/uicc", "ef/usim", "ef/isim", "ef/telecom", "fcp", "fs"},
}

func TestDependencies(t *testing.T) {
	raw, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(strings.Fields(string(raw)), " ") != "module "+module+" go 1.26" {
		t.Fatal("go.mod must contain only the module name and Go 1.26 directive")
	}
	list := exec.Command("go", "list", "std")
	list.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off", "CGO_ENABLED=0")
	output, err := list.Output()
	if err != nil {
		t.Fatal(err)
	}
	std := make(map[string]bool)
	for name := range strings.FieldsSeq(string(output)) {
		std[name] = true
	}

	// Inspect all source variants, including files with build constraints
	// that would normally hide imports from this host. Never resolve a
	// non-standard import on the network.
	ctx := build.Default
	ctx.UseAllFiles = true
	ctx.CgoEnabled = true
	graph := make(map[string][]string)
	err = filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != "." && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "testdata") {
				return fs.SkipDir
			}
			return nil
		}
		if name == "go.mod" && path != "go.mod" {
			t.Errorf("unexpected nested module %s", path)
		}
		if !strings.HasSuffix(name, ".go") || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
			return nil
		}
		dir := filepath.Dir(path)
		from := filepath.ToSlash(dir)
		if _, ok := graph[from]; ok {
			return nil
		}
		if _, ok := allowed[from]; !ok {
			t.Errorf("unclassified package %s", from)
		}
		pkg, err := ctx.ImportDir(dir, 0)
		if err != nil {
			return err
		}
		graph[from] = nil
		for i, imports := range [][]string{pkg.Imports, pkg.TestImports, pkg.XTestImports} {
			for _, imp := range imports {
				if std[imp] {
					continue
				}
				to, local := strings.CutPrefix(imp, module+"/")
				if imp == module {
					to, local = ".", true
				}
				if _, known := allowed[to]; !local || !known {
					t.Errorf("%s imports external or unknown package %q", from, imp)
					continue
				}
				if i == 0 {
					if !slices.Contains(allowed[from], to) {
						t.Errorf("forbidden layer dependency %s -> %s", from, to)
					}
					graph[from] = append(graph[from], to)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for name := range allowed {
		if _, ok := graph[name]; !ok {
			t.Errorf("missing package %s", name)
		}
	}
	state := make(map[string]byte)
	var visit func(string)
	visit = func(name string) {
		switch state[name] {
		case 1:
			t.Fatalf("dependency cycle through %s", name)
		case 2:
			return
		}
		state[name] = 1
		for _, dep := range graph[name] {
			visit(dep)
		}
		state[name] = 2
	}
	for name := range graph {
		visit(name)
	}
}
