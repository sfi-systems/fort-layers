# The kit — the Go module every layer imports

`github.com/sfi-systems/fort-layers/kit` is the package a layer binary
builds on: the estate root, the role's files and their loaders, the plan
an author verb prints and applies, the findings a check reports, the
sops calls, and the text editors for the files a layer appends to. It
is one module, this one, and every layer imports it — the monitoring
role in this repo, SFI's internal layers, a layer in a tool repo of its
own, a layer outside SFI.

It began as a copy. forts#144 closed the core's `internal/` and put a
public Go API off until after v0.1, so the helpers were copied out of
forts' `cmd/fort` at `56ee5cd` and exported here, and each internal
layer repo copied them again. Three copies existed by 2027-01, no two
equal, and one change (forts#345) landed by hand in two of them. 0.1.0
is the decision forts#144 deferred: the core still has no Go API, and
the kit is this module's public package (#33).

## Import it

```go
import "github.com/sfi-systems/fort-layers/kit"
```

```sh
go get github.com/sfi-systems/fort-layers@v0.1.0
```

The module path is the GitHub path, because that is where the tags are
public: a consumer needs no private proxy, no extra CA and no
`GOPRIVATE`, and a nix `buildGoModule` fetches it like any other module.
A tag reaches GitHub when a maintainer cuts it (`just tag vX.Y.Z` here;
the mirror follows), so a consumer pins a version that exists there.

## What is in it

| file | what |
|---|---|
| `kit.go` | `Root()`: `FORT_ESTATE_ROOT` when the core execs the binary, else the nearest `.git` upward — and either way a directory with an `estate.toml` |
| `layer.go` | `Layer`, from `NewLayer(name, input)`: the role's paths under `layers/<name>/`, strict loaders for its `estate.toml` and `forts/<fort>.toml`, `InputName` (the flake input the estate holds the role under), `CoreForts` (the names the core declares), `CoreEstate` (the core's file, read loosely for the role's own entries) |
| `plan.go` | `Plan`: `New`, `Append`, `Default`, `Remove`, then `Apply`, `Stage`, `Report` in the marked-tree shape (● ○ ◆ ✗ ·): mark and path per line; `Defaults`, `Drift`, `Refresh`; `DriftFindings`, `DriftDiff`, `UnifiedDiff` |
| `finding.go` | `Finding`, `Report`: info lines first, then ✓ ! ✗ with the path on every line, the workflow commands under Gitea Actions, and an unknown level is an error |
| `tools.go` | `Tools()`: the binaries the kit itself runs (`git`, `sops`), for the consumer's test below |
| `sops.go` | `Secrets` and `Sops`: decrypt, encrypt in place, set, unset, updatekeys, under the estate's config or an explicit one |
| `yamledit.go` | append a list item, a map entry, a patch, a block — text edits that keep every comment |
| `tomledit.go` | set a key in a table, append a table, quote a string |
| `nixedit.go` | ensure an import, ensure a block, say whether a line sets an attribute |
| `corehub.go`, `repo.go`, `opsread.go`, `provisioning.go` | the core's hub entry for a role, the estate's forge and repo names, the labelled ops read rule, a provisioning secret |

Not in it: the core's verbs and their types (mint's plan, scaffold's
views, check's contract gate), the manifest's provider tables, the
estate's hub and link logic. A role reads the core's files for the few
keys it needs through `CoreEstate` and `CoreForts`, and writes none of
them. `internal/tools` stays internal: the kit starts its tools through
it, and a consumer declares its own set (below).

## How a role uses it

A role is `cmd/fort-<role>/main.go`: a verb switch over `init`,
`scaffold`, `mint`, `check`, `dismantle` (forts' docs/layers.md gives
the order against the core's verbs), each in the shape of the core's:

- the role is declared once, `var role = kit.NewLayer("backups", "my-layers")`
  — its name, and the flake input name `fort layer add` gives the
  repository it ships in, which is the repository's last path label;
- an **author verb** (`init`, `scaffold`, `mint`, `dismantle`) builds a
  `kit.Plan`, applies and stages it, and prints it;
- the **check** builds `kit.Finding`s per heading and exits non-zero on
  an error, with `GITEA_ACTIONS` turning errors and warnings into
  workflow commands;
- the role's files are `layers/<role>/estate.toml` and
  `layers/<role>/forts/<fort>.toml`, loaded strictly into the role's
  own structs — a key the struct lacks is a refusal, not a default.

[writing-a-layer.md](../writing-a-layer.md) is the guide; the monitoring
role in this repo is the worked example.

## The flake

`flake.nix` builds every `cmd/fort-*` directory as `packages.fort-<role>`,
wrapped with the tool set on PATH, and exports every
`modules/<role>/<name>.nix` as `nixosModules.<role>-<name>`. An estate
pins this flake once (`fort layer add <url>#<role>`), and the gate runs
`nix run ./nixos#fort-<role> -- check --all` at that pin. A consumer
repo takes the same shape; its flake reads its own `tools.json`.

## The classes on a plan

`Plan.New` plans a `●` file the estate owns: never overwritten.
`Plan.Append` plans an edit of a `○` file: the lines present, nothing
rewritten. `Plan.Default` plans a `◆` default (forts#345): written when
absent, as planned when equal to the render, drift when different
— `Plan.Drift`, named in the report, left alone — and rewritten when
`Plan.Refresh` is set. `Plan.Defaults` records every default the plan
rendered, so a role's `check` can call `kit.DriftFindings(root,
p.Defaults, "<the refresh verb>")` on a plan it built and did not apply:
a warning per drifted default, one ✓ when all match, nothing when none
exists. `kit.DriftDiff` and `kit.UnifiedDiff` print a difference in
`diff -u`'s shape without the binary.

## The contract

What the kit promises a consumer, and what it asks of one.

**The version.** Tags are semver, and the module is at 0.x: a patch
changes no exported name or shape; a minor can, and its tag message
names what moved. A consumer pins a tag, never a branch, and bumps on
purpose — the bump PR's gate is where a changed default or a changed
report line speaks first.

**The input name is the role's.** The kit has no default for the flake
input. `NewLayer` takes it, and `InputName` falls back to it when the
estate's flake has no re-export line yet. A message that names
`inputs.<x>.nixosModules…` is right in every consumer because of this.

**The tools.** The kit runs the binaries `Tools()` lists, and checks
each against this module's declared set before it runs one. A
consumer's wrapper carries the tools of its own verbs and the kit's, so
the consumer's `tools.json` is a superset of `Tools()`, and a test there
holds it:

```go
for _, name := range kit.Tools() {
	if _, ok := declared.Packaged[name]; !ok {
		t.Errorf("%s: the kit runs it, tools.json does not carry it", name)
	}
}
```

The same test lives here (`kit/tools_test.go`), against this repo's
file. A missing tool at run time names the wrapper route, not a
repository.

**One report shape.** `Plan.Report` prints the mark and the path, no
note (#16): the tree is what the operator reads, and the summary comes
after it. `Report` prints the path on every finding line, ✓ included,
so a message says what is true of the file and never repeats its name.
Until 0.1.0 SFI's internal copies printed a note per plan line and
`✓ <path> <message>`; the second is now the kit's, the first is not.

**How a change lands.** A helper changes here, by PR, with the
monitoring role as its first consumer. A maintainer tags. Each consumer
bumps the pin in a PR of its own, and its gate says what the bump
changed. A consumer that needs a helper the kit lacks adds it here
first; a consumer that keeps a copy of the kit is the state 0.1.0 ends.
