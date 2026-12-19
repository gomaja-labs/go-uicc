package uicc

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func readText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Keep the published local checks and the hosted workflow in sync.
// actionlint checks the workflow syntax separately.
func TestVerificationWorkflow(t *testing.T) {
	workflow := readText(t, ".github/workflows/ci.yml")
	readme := readText(t, "README.md")
	commands := func(text string) map[string]bool {
		lines := make(map[string]bool)
		for line := range strings.Lines(text) {
			lines[strings.TrimPrefix(strings.TrimSpace(line), "run: ")] = true
		}
		return lines
	}
	ci, local := commands(workflow), commands(readme)
	for _, gate := range []string{
		"unformatted=$(gofmt -l .)", "go build ./...", "go test -count=1 ./...", "go test -race -count=1 ./...",
		"CGO_ENABLED=0 go build ./...", "CGO_ENABLED=0 go test -count=1 ./...",
		"go vet ./...", "GOOS=linux GOARCH=386 go vet ./...", "go mod tidy -diff",
	} {
		if !ci[gate] || !local[gate] {
			t.Errorf("missing from CI or README: %s", gate)
		}
	}
	if !ci["bash scripts/fuzz.sh 2s"] || !local["bash scripts/fuzz.sh 5s"] {
		t.Error("the smoke test and local run must use the shared fuzz script")
	}
	if !local["~/go/bin/staticcheck ./..."] || !local["~/go/bin/golangci-lint run ./..."] {
		t.Error("missing local linter instructions")
	}
	pinned := regexp.MustCompile("^[0-9a-f]{40}$")
	actions := map[string]bool{}
	for line := range strings.Lines(workflow) {
		if _, ref, ok := strings.Cut(line, "uses: "); ok {
			ref, _, _ = strings.Cut(ref, " ")
			name, hash, _ := strings.Cut(ref, "@")
			if !pinned.MatchString(hash) {
				t.Errorf("unpinned action %s", name)
			}
			actions[name] = true
		}
	}
	for _, name := range []string{"actions/checkout", "actions/setup-go", "dominikh/staticcheck-action", "golangci/golangci-lint-action"} {
		if !actions[name] {
			t.Errorf("missing %s", name)
		}
	}
	if !strings.Contains(workflow, "install-go: false") {
		t.Error("staticcheck must use the configured Go toolchain")
	}
}

func TestTARReferences(t *testing.T) {
	doc := readText(t, "docs/standards.md")
	_, block, found := strings.Cut(doc, "TS 101 220 table D.1 note 4")
	if !found {
		t.Fatal("missing ETSI source for the GSMA TAR allocations")
	}
	block, _, _ = strings.Cut(block, "\n* ")
	for _, s := range []string{"SGP.22", "SGP.32", "00000D", "00FFFF"} {
		if !strings.Contains(block, s) {
			t.Errorf("missing TAR reference %q", s)
		}
	}
}
