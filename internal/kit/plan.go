package kit

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"forge.streetfortress.cloud/oss/fort-layers/internal/tools"
)

// The marks every author verb reports in, the shape `fort scaffold`
// and `fort add` print and the deployments' golden-tree tests compare.
const (
	MarkNew      = '●' // a file this change creates
	MarkAppended = '○' // an existing file this change adds lines to; never a rewrite
	MarkSeeded   = '◆' // generated output a seeder will produce; never hand-edited
	MarkRemoved  = '✗' // a file or directory this change deletes
)

// Action is one planned change: a new file (Content), an append to an
// existing file (Edit), a seeded file the seeder will produce
// (neither), or a removal (MarkRemoved).
type Action struct {
	Path    string // repo-relative
	Mark    rune
	Note    string
	Content []byte
	Edit    func(string) (string, error)
}

// Plan is what an author verb applies, stages and prints: the actions, and the paths already as planned (Present), so
// a re-run is a no-op there and says so.
//
// Every planned file has a class (oss/forts#345), and the mark is the
// class: ◆ a default, whose content the layer keeps owning (Default);
// ○ an anchored file, whose lines the layer adds to (Append); ● a file
// the estate owns from the first commit (New). A default that exists
// and differs from the render is Drift: named, never rewritten, unless
// Refresh is set. Defaults records every default the plan rendered, so
// a check compares the committed tree with the render without applying.
type Plan struct {
	Root     string
	Refresh  bool
	Actions  []Action
	Present  []string
	Defaults []Rendered
	Drift    []string
}

// Rendered is a ◆ default as the plan rendered it.
type Rendered struct {
	Path    string
	Content []byte
}

// New plans a file, unless it exists: an author verb never overwrites
// a file that is there (the manifest seeds it, the estate refines it),
// so an existing path is Present, whatever it holds.
func (p *Plan) New(path, note string, content []byte) {
	if _, err := os.Stat(filepath.Join(p.Root, path)); err == nil {
		p.present(path)
		return
	}
	p.Actions = append(p.Actions, Action{Path: path, Mark: MarkNew, Note: note, Content: content})
}

// Default plans a ◆ default: a file whose content the layer keeps owning.
// Absent, it is written. Present and equal to the render, it is as
// planned. Present and different, it is drift — named in the report,
// left alone — unless the plan refreshes, when it is rewritten. A change
// of the estate's to a default is a kustomize patch beside it, never an
// edit of it; that is what keeps this rewrite safe.
func (p *Plan) Default(path, note string, content []byte) {
	p.Defaults = append(p.Defaults, Rendered{Path: path, Content: content})
	raw, err := os.ReadFile(filepath.Join(p.Root, path))
	if err != nil {
		p.Actions = append(p.Actions, Action{Path: path, Mark: MarkSeeded, Note: note, Content: content})
		return
	}
	if bytes.Equal(raw, content) {
		p.present(path)
		return
	}
	if p.Refresh {
		p.Actions = append(p.Actions, Action{Path: path, Mark: MarkSeeded, Note: "refreshed: " + note, Content: content})
		return
	}
	if !slices.Contains(p.Drift, path) {
		p.Drift = append(p.Drift, path)
	}
}

// Append plans an edit of an existing file, dry-run now: a file the
// edit leaves unchanged is Present, and an edit that fails on the file
// as it is fails here, before anything is written.
func (p *Plan) Append(path, note string, edit func(string) (string, error)) error {
	raw, err := os.ReadFile(filepath.Join(p.Root, path))
	if err != nil {
		return err
	}
	out, err := edit(string(raw))
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if out == string(raw) {
		p.present(path)
		return nil
	}
	p.Actions = append(p.Actions, Action{Path: path, Mark: MarkAppended, Note: note, Edit: edit})
	return nil
}

// Remove plans a removal; a path that is not there is Present.
func (p *Plan) Remove(path, note string) {
	if _, err := os.Stat(filepath.Join(p.Root, path)); err != nil {
		p.present(path)
		return
	}
	p.Actions = append(p.Actions, Action{Path: path, Mark: MarkRemoved, Note: note})
}

// present records a path as already as planned, once: two edits of one
// file that both find nothing to do are one line in the report.
func (p *Plan) present(path string) {
	if !slices.Contains(p.Present, path) {
		p.Present = append(p.Present, path)
	}
}

// Apply writes every action under Root, in order.
func (p *Plan) Apply() error {
	for _, a := range p.Actions {
		full := filepath.Join(p.Root, a.Path)
		switch a.Mark {
		case MarkNew, MarkSeeded:
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(full, a.Content, 0o644); err != nil {
				return err
			}
		case MarkAppended:
			raw, err := os.ReadFile(full)
			if err != nil {
				return err
			}
			out, err := a.Edit(string(raw))
			if err != nil {
				return fmt.Errorf("%s: %w", a.Path, err)
			}
			if err := os.WriteFile(full, []byte(out), 0o644); err != nil {
				return err
			}
		case MarkRemoved:
			if err := os.RemoveAll(full); err != nil {
				return err
			}
		}
	}
	return nil
}

// Stage runs git add -A on every path of the plan, so the operator's
// next step is the commit.
func (p *Plan) Stage() error {
	if len(p.Actions) == 0 {
		return nil
	}
	git, err := tools.Runner("git")
	if err != nil {
		return err
	}
	for _, a := range p.Actions {
		cmd := git("-C", p.Root, "add", "-A", "--", a.Path)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("git add %s: %s", a.Path, LastLine(string(out)))
		}
	}
	return nil
}

// Report prints the plan in the marked-tree shape: the title, then one
// line per action — mark and path, no note — and the present paths; with
// no action, it says so. The notes stay in the plan for the reader of
// the code: the report is the tree.
func (p *Plan) Report(w io.Writer, title string) {
	fmt.Fprintln(w, title)
	for _, a := range p.Actions {
		fmt.Fprintf(w, "%c %s\n", a.Mark, a.Path)
	}
	for _, f := range p.Present {
		fmt.Fprintf(w, "· %s  (already as planned)\n", f)
	}
	for _, f := range p.Drift {
		fmt.Fprintf(w, "○ %s  (differs from the render: a ◆ default — --refresh takes this release's, or move the change into a patch beside it)\n", f)
	}
	if len(p.Actions) == 0 {
		fmt.Fprintln(w, "\nNothing to write.")
	}
}

// DriftFindings is check's side of the defaults: a warning per ◆ default
// that exists and differs from the render, one ✓ when every default that
// exists matches, nothing when none exists yet (the structure findings
// say so). A warning, never an error: a bump PR's gate is where a
// release's changed default speaks first, and a file the verb refreshes
// must not turn an estate red. refresh names that verb in the message.
func DriftFindings(root string, defaults []Rendered, refresh string) []Finding {
	var out []Finding
	present := 0
	for _, d := range defaults {
		raw, err := os.ReadFile(filepath.Join(root, d.Path))
		if err != nil {
			continue
		}
		present++
		if !bytes.Equal(raw, d.Content) {
			out = append(out, Finding{Level: Warning, Dir: d.Path, Msg: "differs from what this release renders (a ◆ default) — " + refresh + " takes the release's; a change of your own belongs in a kustomize patch beside it, or upstream"})
		}
	}
	if present == 0 {
		return nil
	}
	if len(out) == 0 {
		out = append(out, Finding{Level: OK, Dir: "defaults", Msg: fmt.Sprintf("the %d ◆ defaults match this release's render", present)})
	}
	return out
}

// DriftDiff is the committed default against the render in unified
// shape, the committed side first so the render reads as the change.
func DriftDiff(root string, r Rendered) string {
	raw, err := os.ReadFile(filepath.Join(root, r.Path))
	if err != nil {
		return "  (" + err.Error() + ")\n"
	}
	return UnifiedDiff(r.Path+" (committed)", r.Path+" (this release's render)", string(raw), string(r.Content))
}

// UnifiedDiff is a line diff of a against b with three lines of context,
// in the shape every reader of `diff -u` knows, done here and not by a
// diff binary: the tool set is a declared, pinned list, and a
// presentation helper does not earn a place in it. A longest-common-
// subsequence table; the inputs are rendered files of a few hundred
// lines.
func UnifiedDiff(aName, bName, a, b string) string {
	al, bl := splitLines(a), splitLines(b)
	n, m := len(al), len(bl)
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			switch {
			case al[i] == bl[j]:
				lcs[i][j] = lcs[i+1][j+1] + 1
			case lcs[i+1][j] >= lcs[i][j+1]:
				lcs[i][j] = lcs[i+1][j]
			default:
				lcs[i][j] = lcs[i][j+1]
			}
		}
	}
	type op struct {
		kind byte
		line string
	}
	var ops []op
	for i, j := 0, 0; i < n || j < m; {
		switch {
		case i < n && j < m && al[i] == bl[j]:
			ops = append(ops, op{' ', al[i]})
			i++
			j++
		case i < n && (j >= m || lcs[i+1][j] >= lcs[i][j+1]):
			ops = append(ops, op{'-', al[i]})
			i++
		default:
			ops = append(ops, op{'+', bl[j]})
			j++
		}
	}
	const context = 3
	var out strings.Builder
	fmt.Fprintf(&out, "--- %s\n+++ %s\n", aName, bName)
	aLine, bLine := 1, 1
	for k := 0; k < len(ops); {
		if ops[k].kind == ' ' {
			aLine++
			bLine++
			k++
			continue
		}
		start := k - context
		if start < 0 {
			start = 0
		}
		stop, last := k, k
		for stop < len(ops) {
			if ops[stop].kind != ' ' {
				last = stop
			} else if stop-last > 2*context {
				break
			}
			stop++
		}
		if stop > last+1+context {
			stop = last + 1 + context
		}
		aStart, bStart := aLine-(k-start), bLine-(k-start)
		aCount, bCount := 0, 0
		for x := start; x < stop; x++ {
			switch ops[x].kind {
			case ' ':
				aCount++
				bCount++
			case '-':
				aCount++
			case '+':
				bCount++
			}
		}
		fmt.Fprintf(&out, "@@ -%d,%d +%d,%d @@\n", aStart, aCount, bStart, bCount)
		for x := start; x < stop; x++ {
			out.WriteByte(ops[x].kind)
			out.WriteString(ops[x].line)
			out.WriteByte('\n')
			switch ops[x].kind {
			case ' ':
				if x >= k {
					aLine++
					bLine++
				}
			case '-':
				aLine++
			case '+':
				bLine++
			}
		}
		k = stop
	}
	return out.String()
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}
