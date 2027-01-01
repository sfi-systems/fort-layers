package kit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var toolCall = regexp.MustCompile(`tools\.(?:Command|Runner)\("([^"]+)"`)

// Tools is the contract a consumer tests against, so it must be what
// the kit's source actually runs: no more, no less.
func TestToolsIsTheSource(t *testing.T) {
	var used []string
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		src, err := os.ReadFile(e.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range toolCall.FindAllStringSubmatch(string(src), -1) {
			if !slices.Contains(used, m[1]) {
				used = append(used, m[1])
			}
		}
	}
	slices.Sort(used)
	want := slices.Clone(Tools())
	slices.Sort(want)
	if !slices.Equal(used, want) {
		t.Errorf("kit.Tools() is %v, the source runs %v", want, used)
	}
}

// This module's own tools.json must carry the kit's tools — the same
// test every consumer writes against its file.
func TestToolsAreDeclaredHere(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "internal", "tools", "tools.json"))
	if err != nil {
		t.Fatal(err)
	}
	var set struct {
		Packaged map[string]string `json:"packaged"`
	}
	if err := json.Unmarshal(raw, &set); err != nil {
		t.Fatal(err)
	}
	for _, name := range Tools() {
		if _, ok := set.Packaged[name]; !ok {
			t.Errorf("%s: the kit runs it, tools.json does not carry it", name)
		}
	}
}
