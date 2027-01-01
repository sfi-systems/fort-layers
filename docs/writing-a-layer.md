# Writing a layer

A layer is how an estate grows a capability the core of forts has no
opinion about: monitoring, backups, a certificate authority, an object
store, the accounts an automation uses. The core gives every estate the
same floor — NixOS hosts, k3s, a WireGuard mesh, flux — and then stops.
A layer is a standard someone keeps on top of that floor, shipped as one
binary and one directory in the estate, installed by the estates that
want it and unknown to the core by name.

This page is the guide to writing one. The rules a layer must follow are
forts' own reference, [layers.md](https://github.com/sfi-systems/forts/blob/main/docs/reference/layers.md);
this page is why those rules are shaped as they are and how a layer
meets them with the [kit](reference/kit.md). The monitoring role in this
repo is the worked example. SFI runs five more in the same shape — a
backups layer, a CA, an object store, a monitoring overlay on the role
here, and a layer that provisions the accounts its coding agents work
under — so the shape has been through enough hands to be described.

## Why a layer is shaped like the core

The core's own verbs render an estate from a few TOML files:
`fort scaffold <fort>` writes the fort's tree, `fort mint` its identity,
`fort check --all` gates the result, `fort dismantle` takes it back out.
A layer speaks the same five verbs — `init`, `scaffold`, `mint`,
`check`, `dismantle` — and for one reason: the operator then has one
model. Every capability of the estate is declared in TOML, rendered by a
verb, gated by a check and retired by a dismantle, whoever wrote it.
`fort <layer> <verb>` execs `fort-<layer> <verb>` with the estate root in
`FORT_ESTATE_ROOT`, so the layer's binary is a first-class verb of the
one CLI.

The cost of that uniformity falls on the layer author, which is where it
belongs: a layer is a small Go program with five verbs, not a plugin
with a schema. The core knows six things about layers in total — the
`layers/` directory, the binary name, what `fort layer add` edits, the
verb order, a label on a ClusterRole, a marker in `.sops.yaml` — and
every one of them is a convention the layer follows rather than a hook
the core calls. That is deliberate. A registry, a schema per layer or a
render hook would make each layer a feature of the core again.

## The anatomy

A layer is a repository with this shape. The flake of this repo builds
it; a repo of your own copies the flake's few rules.

```
cmd/fort-<role>/         the binary: main.go, one file per verb, templates/
kit (imported)           github.com/sfi-systems/fort-layers/kit
internal/tools/          tools.json: every binary the role execs, with its nixpkgs attribute
modules/<role>/          the NixOS modules the role ships, as nixosModules.<role>-<name>
docs/                    the guide, and a reference page per role
flake.nix                packages.fort-<role>, wrapped with the tool set; nixosModules.<role>-*
```

And in an estate that installs it:

```
layers/<role>/estate.toml        the layer's estate-wide declarations, written by init
layers/<role>/forts/<fort>.toml  one per fort the layer is on, written by scaffold
nixos/flake.nix                  the input and the re-export fort layer add wrote
.gitea/workflows/checks.yaml     the gate step: nix run ./nixos#fort-<role> -- check --all
```

The layer owns `layers/<role>/` and nothing else outright. Everything it
renders elsewhere — a flux app directory, a line in a host's
`default.nix`, a rule in `.sops.yaml` — it renders in one of three
classes, below, so the estate and the layer never fight over a file.

## One table, two readers

A layer's declarations are its `estate.toml`. The discipline that pays
off most is to make that file the **only** source of what the layer
knows, and to have every reader read it. The accounts layer is the
clearest case: its table lists the accounts an estate's agents work
under — the user, the verb it serves, its forge login, its token scopes,
its ssh alias. The Go verbs load it through the kit, strictly, so a typo
is a refusal and not a default. The NixOS module the layer ships loads
the same file with `builtins.fromTOML` and creates the accounts from it.
Before the layer existed that list was written twice, once in Go and
once in Nix, with a test as the only thing holding the copies together.
One table, two readers, no test needed.

The kit's loaders are strict on purpose. `Layer.LoadEstate` and
`Layer.LoadFort` refuse a key the role's struct does not carry, which
turns a misspelt knob into an error at the verb instead of a silent
default in the render. The core's files are read the other way:
`CoreEstate` and `CoreForts` decode loosely into a struct that names the
few keys the role needs, because those keys are someone else's.

## The five verbs

**`init`** writes `layers/<role>/estate.toml` and whatever the layer
needs once per estate — a `.sops.yaml` rule for a fleet-wide secret, a
labelled ops read rule. `fort layer add <url>#<role>` runs it after
pinning the flake, with every flag after `--` passed through unread.
Init never rewrites a file that exists: the estate refines the file from
the first commit.

**`scaffold <fort>`** declares the fort in the layer (`forts/<fort>.toml`)
and renders what the fort needs, in the three classes. Scaffold takes
`--refresh` and `--diff` (below). It refuses a fort the core has not
declared: the core declares a fort before a layer does.

**`mint <fort>`** writes the identities and credentials the fort needs
into `nixos/secrets/<fort>.yaml`, beside what the core's mint wrote,
under the estate's sops rule. A re-run restores from the file and fills
gaps only. Mint is the verb that speaks to outside systems — a forge, a
CA, an object store — so it is also where a layer must refuse rather than
guess: a credential the outside system holds that the file lacks, or the
reverse, is a state the operator resolves deliberately.

**`check [--all | <fort>]`** is the gate. It reads the tree first and
decrypts nothing — a sops file's key names stay plaintext, and that is
what the gate reads — then, with a credential at hand, checks what only
the outside system can confirm. Without the credential those rows are a
warning, not an error, because the estate's CI has no admin key and the
tree is what it can judge. Check exits non-zero on an error and emits
workflow commands under Gitea Actions. The estate's gate runs the core's
check and then each layer's.

**`dismantle <fort>`** is the layer's half of a retirement, and the one
verb the core calls: `fort dismantle <fort>` runs every installed layer's
dismantle before its own, and stops if one fails, so a fort never loses
its manifest while a layer still declares it. The layer revokes what it
minted, withdraws its keys from the secrets file, drops the fort's file
and re-renders what the fort's absence changes.

## Three classes of a rendered file

Every file a verb writes outside `layers/<role>/` has a class, and the
mark the report prints is the class. The kit's `Plan` has one method per
class.

| mark | class | method | the rule |
|---|---|---|---|
| `◆` | default | `Plan.Default` | the layer owns the content: written when absent, drift when different, rewritten only by `scaffold --refresh` |
| `○` | anchored | `Plan.Append` | the layer owns some lines: the render's lines present, the estate's lines kept, never rewritten |
| `●` | owned | `Plan.New` | the estate's from the first commit: seeded once, never compared, never rewritten |

The class is the answer to "who changes this file". A default is the
layer's: an estate that wants it different puts a kustomize patch beside
it, and a change every estate wants goes upstream as the new default. An
anchored file is shared: a kustomization that lists the layer's
resources among the estate's, a host file that imports the layer's
module. An owned file is the estate's: a `release.yaml` whose chart pin
renovate moves, an Alertmanager config the operator edits by hand.

Two consequences follow. A re-run of scaffold writes nothing to a
default that differs from the render; it names the file and leaves it,
`scaffold --diff` shows the difference, `scaffold --refresh` takes the
render. And check carries the same comparison (`kit.DriftFindings`) as
a **warning**: a bump of the layer's pin is where a release's changed
default speaks first, and a file the verb can refresh must not turn an
estate red. A layer can choose error for a default whose drift is itself
a fault — the accounts layer does, for the ssh aliases file, because a
stale alias dials a fort that no longer claims it — and says so in its
docs.

The mark a verb prints is also the shape every author verb of the core
prints and the shape a change description uses, so an operator reads a
scaffold's output, a PR's description and the core's `fort add` report
as one language.

## The kit, and why it is a module

The kit is what a layer's verbs would otherwise each reinvent: finding
the estate root, loading the role's files, building and applying a plan,
printing findings, calling sops, editing a YAML list or a Nix import
without disturbing the comments around it. It is one Go module,
`github.com/sfi-systems/fort-layers/kit`, and every layer imports it at a
tag.

It was a copy first. forts closed its `internal/` and deferred a public
Go API, so this repo copied the helpers out of the core, and each
internal layer repo copied them again. Within weeks three copies
existed, no two equal, and a change to the plan's classes had to land by
hand in each. A copy is cheap on the day and expensive every week after;
the module is the reverse, and 0.1.0 of this repo made the trade. What a
consumer owes the kit is small and written down in
[reference/kit.md](reference/kit.md), "The contract": declare the
role's flake input name, carry the kit's two tools in your own
`tools.json` with a test that says so, and pin a tag.

## The flake

The flake is the layer's build and its distribution. Three rules of this
repo's `flake.nix` carry over to a repo of your own:

- every `cmd/fort-<role>` directory is a package, `packages.fort-<role>`,
  built by one `buildGoModule` and wrapped so the declared tools are on
  its PATH ahead of the machine's;
- every `modules/<role>/<name>.nix` is `nixosModules.<role>-<name>`,
  which a host file imports as `inputs.<input>.nixosModules.<role>-<name>`;
- `internal/tools/tools.json` is read by the flake and by the Go code,
  so the wrapper's PATH and the run-time check can never name different
  tools, and a test reads the source for an `exec.Command` that went
  around the set.

An estate pins the flake once per repository with `fort layer add`,
which writes the input, the re-export of the binary into the estate's
`layers` set, and the gate step. The pin is a tag. A bump is a PR whose
gate shows what the release changed.

## Things that go wrong

**A re-render path instead of a default.** The first version of the
accounts layer rewrote its aliases file on every scaffold and marked the
rewrite `○`, a mark that promises never to rewrite. The fix was the
class: the file is a `◆` default, drift is named, `--refresh` takes the
render. If a verb rewrites a file whenever its inputs change, that file
is a default and wants the method that says so.

**A constant where the estate's name belongs.** The flake input name is
the estate's to choose, and a layer that hard-codes its repository's
name prints `inputs.fort-layers.nixosModules…` in an estate that named
the input otherwise. `kit.NewLayer` takes the name; `InputName` reads
the estate's flake and falls back to it.

**A tool the wrapper lacks.** The kit runs `git` and `sops`. A consumer
whose `tools.json` forgot one builds a wrapper that fails on the first
`Stage`. The contract's test catches it at `go test`.

**A gate that is red on a bump.** A check that errors on every default
that differs from the render makes a layer release unmergeable in every
estate at once. Drift is a warning; the exceptions are named.

**A copy of the kit.** It compiles today and diverges by next week. Pin
the module.

## References

- forts [layers.md](https://github.com/sfi-systems/forts/blob/main/docs/reference/layers.md) — the protocol: the six things the core knows
- forts [rendered-tree.md](https://github.com/sfi-systems/forts/blob/main/docs/reference/rendered-tree.md) — the three classes in full
- [reference/kit.md](reference/kit.md) — the kit's API and contract
- [reference/monitoring.md](reference/monitoring.md) — the worked example, verb by verb
- forts#144 — the decision that closed the core's `internal/` and deferred a Go API; #33 here — the decision that ended the deferral
