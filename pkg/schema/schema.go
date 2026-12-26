// Package schema is the versioned shape of the cloud-boot boot-facts handoff:
// what cloud-boot/init (producer) writes and cloud-boot/guest-init (consumer)
// reads.
//
// It holds two things:
//
//   - the user-data schema, an HCL2 document evaluated by package hcl2eval
//     (Document, Config, Build and the validators in userdata.go);
//   - the boot facts, a JSON document read with ParseBootFacts (bootfacts.go).
//     Only the disks fact is defined; the other cloudboot.* blocks are empty
//     placeholders, tracked by
//     https://github.com/cloud-boot/guest-init/issues/11.
package schema

// SchemaVersion is the version of the schema in this module. It changes with the
// module: a field added or a rule tightened is a new MINOR below v1.
const SchemaVersion = "0.4.0"
