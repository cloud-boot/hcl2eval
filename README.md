# hcl2eval

A bounded HCL2 evaluator for untrusted documents, extracted from
`cloud-boot/guest-init` (`internal/config`). It parses a document with
`hclsyntax`, evaluates `local` values and function calls under explicit
budgets, decodes the result into a Go struct, and can run the whole thing in a
resource-limited child process.

Bibliography: the [hclsyntax spec](https://github.com/hashicorp/hcl/blob/main/hclsyntax/spec.md).
Dependencies: hcl/v2 v2.26.0, go-cty v1.20.1, go-cty-funcs v0.1.0.

## Packages

| Package | Purpose |
| --- | --- |
| `pkg/hcl2eval` | `Load(src, target, Options) error`, `Functions()`, `Limits` |
| `pkg/hcl2eval/isolate` | run an evaluation in a child process with CPU, data and wall limits |
| `pkg/schema` | the user-data schema (`Config`, `Document`, `Build`) and the boot facts (`BootFacts`, `ParseBootFacts`) |

## Use

```go
var doc schema.Document
err := hcl2eval.Load(src, &doc, hcl2eval.Options{
    Filename:    "user-data",
    ErrorPrefix: "config",
    Variables:   map[string]cty.Value{"meta": meta},
    Limits:      hcl2eval.Limits{MaxInput: 64 << 10}, // zero fields mean the defaults
})
cfg, err := schema.Build(doc)
```

Errors are `*hcl2eval.Error` (a prefix and the `hcl.Diagnostics`). The name
`local` is reserved: a variable called `local` is refused.

## The `user` block

```hcl
user "ops" {
  create = true                       # create the account when it is missing
  ssh_authorized_keys = ["ssh-ed25519 AAAA... me@host"]
  groups = ["wheel"]                  # secondary groups
  shell  = "/bin/ksh"                 # default: the system's
  doas   = "nopass"                   # or "none" (the default)
}
```

- Without `create = true` the account must already exist and only
  `ssh_authorized_keys` is accepted; `groups`, `shell` and `doas` are errors,
  so that a mistyped name fails instead of changing something.
- There is no password attribute. A created account is meant to be reached by
  key.
- With `create = true`, `root` and names made only of digits are refused.
- Names and group names are `[A-Za-z0-9_.-]`, at most 32, not starting with
  `-`, and never `.` or `..`. At most 16 groups, none listed twice.
- `shell` is a clean absolute path of printable ASCII without space or colon.
  Whether it exists and is a login shell is checked by the consumer.
- `doas` is a closed set: there is no free-form rule text.

Lower limits of one system (OpenBSD allows 31 characters) are the consumer's.

## Boot facts

`schema.ParseBootFacts(data)` reads the JSON document the firmware stage
leaves for the guest. A guest may choose a disk to format from it, so anything
ambiguous refuses the whole document: more than 8192 bytes, a version other
than 1, unknown, repeated or wrongly cased names, `null`, trailing data, a
missing address or size, more than 32 disks, two disks at one PCI address, two
boot disks, a boot disk with a serial or another disk without a usable one.

- The boot disk may be missing; it is then unknown.
- Two disks may share a serial prefix: refuse a prefix that matches both.
- A guest that cannot map PCI segments must refuse a segment other than 0.
- The document describes one boot. Copy it to volatile storage and delete it
  from the ESP before using it; do not use it if the deletion fails.

## Data volumes

```hcl
volume "data" {
  size   = "20G"    # or duid = "0123456789abcdef", exactly one
  mount  = "/data"
  format = true     # default false; needs size
  grow   = true
  owner  = "www"
  mode   = "0750"
}
```

The name (at most 16 characters of `a-z 0-9 _ -`, a letter first) is what a
consumer records as the disklabel pack name, so a volume first selected by
`size` is found again by name once labelled. The mount path is clean and
absolute, holds only `A-Z a-z 0-9 . _ - /`, and is not a system directory. Two
volumes may not share a name, a duid, a size or overlapping mount paths.

## Limits (all overridable, zero means the default)

`MaxInput` 65535 bytes, `MaxEvalBytes` 16 MiB of values produced in total,
`MaxValueBytes` 2 MiB for one value, `MaxProduct` 4096 for repeat-style
products, `MaxFormatWidth` 4096, `MaxNumberExp` 1100, `MaxPattern` 512,
`MaxSubject` 64 KiB, `MaxRegexWork` 64 Mi steps.

## Bomb tests

`TestBombsAreRefused` asserts a refusal for a matrix of seven resource bombs
(the sources are in `pkg/hcl2eval/testdata/fuzz/FuzzLoad` and are the fuzz
seeds too). CI also runs them under
`GOMEMLIMIT=512MiB` and `ulimit -v`. The fuzz corpora are committed
(`pkg/hcl2eval/testdata/fuzz/FuzzLoad`, `pkg/schema/testdata/fuzz/FuzzBuild` and `FuzzParseBootFacts`).

## Status

- Process isolation uses kernel limits on linux, darwin, netbsd and openbsd.
  Other platforms keep only the wall timeout and the soft memory limit.
- `schema.BootFacts` types one fact, `disks`. The other sub-blocks (net, host, locale,
  keyboard, graphics, lldp, meta) are empty skeletons, tracked in issues.

## License

BSD-3-Clause, see `LICENSE`.
