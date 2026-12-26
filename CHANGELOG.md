# Changelog

## v0.4.0 (unreleased)

- `pkg/schema`: `BootFacts` types the `disks` boot fact (PCI address, size,
  serial prefix, boot flag) with `BootFactsVersion` and its bounds. User data
  cannot set it.
- `pkg/schema`: `ParseBootFacts` reads a boot facts document and refuses the
  whole of it on anything ambiguous. The contract (missing boot disk,
  duplicates, PCI segments, freshness) is documented on `BootFacts`.

## v0.3.0 (unreleased)

- `pkg/schema`: `volume "name" { duid | size, mount, format, grow, owner, mode }`
  blocks describe attached data disks (`Config.Volumes`). User schema 0.3.0.

## v0.2.0

- `pkg/schema`: the `user` block takes `create`, `groups`, `shell` and `doas`
  (`"none"` or `"nopass"`). Without `create = true` only
  `ssh_authorized_keys` is accepted, so existing documents keep their meaning.
  User schema 0.2.0.
- `pkg/schema`: the user names `.` and `..` are refused (#12).

## v0.1.0

Initial release, extracted from `cloud-boot/guest-init` `internal/config` at
commit 771ee901b652026997d904144d99d24df1498268.

- `pkg/hcl2eval`: bounded evaluator, configurable `Limits`.
- `pkg/hcl2eval/isolate`: child-process isolation.
- `pkg/schema`: user-data schema 0.1.0 and the boot-facts skeleton.
