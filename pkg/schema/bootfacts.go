package schema

// BootFacts is the cloudboot.* namespace: what cloud-boot learned about the
// machine and hands to the userland agent. It is input from outside that
// agent: read it with ParseBootFacts, which bounds it and checks every value.
//
// The contract of the document:
//
//   - A boot disk may be missing: the firmware stage lists it only when it
//     could read its size. A reader then treats the boot disk as unknown.
//   - Duplicates are refused: a repeated member name, two disks at one address,
//     two boot disks.
//   - Disks may be on several PCI segments. What to do then is the reader's
//     decision, and a guest that cannot map PCI segments to its devices must
//     refuse a disk on a segment other than 0.
//   - The document describes one boot. A reader copies it to volatile storage
//     and deletes it from the ESP before using it, and does not use it if the
//     deletion fails: a document left there would describe the disks of an
//     earlier boot to a later one.
//
// Only Version and Disks are defined. The other blocks are still SKELETONS:
// empty, typed placeholders that no document can set, each tracked by its own
// issue. The listed fields are the agreed intent of 2026-12-22, not a shape.
//
// No field has an `hcl` tag: a user data document cannot set a boot fact.
type BootFacts struct {
	// Version is the version of this document, BootFactsVersion. A reader
	// refuses a version it does not know.
	Version int `json:"version"`
	// Disks is cloudboot.disks: the disks the firmware stage could identify.
	// A disk that is not listed is unknown, not absent.
	Disks []Disk `json:"disks,omitempty"`

	Net      Net      `json:"-"` // cloudboot.net.*
	Host     Host     `json:"-"` // cloudboot.host.*
	Locale   Locale   `json:"-"` // cloudboot.locale.*
	Keyboard Keyboard `json:"-"` // cloudboot.keyboard.*
	Graphics Graphics `json:"-"` // cloudboot.graphics.*
	LLDP     LLDP     `json:"-"` // cloudboot.lldp.*
	Meta     Meta     `json:"-"` // cloudboot.meta.*
}

// Bounds of the boot facts document.
const (
	// BootFactsVersion is the document version described here.
	BootFactsVersion = 1
	// MaxBootDisks is the most entries Disks holds.
	MaxBootDisks = 32
	// SerialPrefixBytes is the most bytes a virtio-blk device reports as its
	// serial (VIRTIO_BLK_T_GET_ID).
	SerialPrefixBytes = 20
	// MaxBootFactsBytes is the largest encoded document.
	MaxBootFactsBytes = 8192
)

// Disk is one entry of cloudboot.disks, located by PCI address.
type Disk struct {
	Segment  uint16 `json:"segment"`
	Bus      uint8  `json:"bus"` // the firmware's bus number
	Device   uint8  `json:"device"`
	Function uint8  `json:"function"`
	// SizeBytes is the capacity the device reports.
	SizeBytes uint64 `json:"size_bytes"`
	// SerialPrefix is at most SerialPrefixBytes bytes of [A-Za-z0-9._:-]. It is
	// a prefix, never a whole volume UUID (36 characters), and two disks may
	// share one. It is empty for the boot disk, which is not queried.
	SerialPrefix string `json:"serial_prefix,omitempty"`
	// Boot marks the disk the firmware stage was started from.
	Boot bool `json:"boot,omitempty"`
}

// Net is cloudboot.net.*: dhcp lease, routes, dns, ntp, mtu.
//
// TODO: still undefined, see cloud-boot/hcl2eval#3.
type Net struct{}

// Host is cloudboot.host.*: hostname, domain, timezone.
//
// TODO: still undefined, see cloud-boot/hcl2eval#4.
type Host struct{}

// Locale is cloudboot.locale.*: locale, language.
//
// TODO: still undefined, see cloud-boot/hcl2eval#5.
type Locale struct{}

// Keyboard is cloudboot.keyboard.*: layout, variant, model.
//
// TODO: still undefined, see cloud-boot/hcl2eval#6.
type Keyboard struct{}

// Graphics is cloudboot.graphics.*: resolution, kms, driver.
//
// TODO: still undefined, see cloud-boot/hcl2eval#7.
type Graphics struct{}

// LLDP is cloudboot.lldp.*: chassis_id, port_id, system_name and the other TLVs.
//
// TODO: still undefined, see cloud-boot/hcl2eval#8.
type LLDP struct{}

// Meta is cloudboot.meta.*: schema_version, source, fetched_at.
//
// TODO: still undefined, see cloud-boot/hcl2eval#9.
type Meta struct{}
