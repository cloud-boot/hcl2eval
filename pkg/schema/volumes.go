package schema

import (
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"
)

// Caps on data volumes.
const (
	// MaxVolumes bounds the volume blocks of one document.
	MaxVolumes = 16
	// MaxVolumeName is the size of the pack name of an OpenBSD disklabel, where
	// guest-init records the volume name to find the volume again.
	MaxVolumeName = 16
	// MaxMountPath keeps a mount path inside OpenBSD's MNAMELEN (90, with NUL).
	MaxMountPath = 89
	// MinVolumeSize and MaxVolumeSize bound the size selector.
	MinVolumeSize = 1 << 20
	MaxVolumeSize = 1 << 50
)

// Volume is an attached data disk to recognise, optionally format and grow, and
// mount. Exactly one of DUID and Size selects it.
type Volume struct {
	Name string
	// DUID is the disklabel UID of an already labelled volume, "" when unused.
	DUID string
	// Size is the exact size in bytes of the disk on first contact, 0 when
	// unused. Once labelled, the volume is found by its Name.
	Size  uint64
	Mount string
	// Format allows a fully blank disk of Size bytes to be labelled and given a
	// file system.
	Format bool
	// Grow allows the file system to be grown to the size of the disk.
	Grow bool
	// Owner is the account that owns the mounted root directory, "" to leave it.
	Owner string
	// Mode is the permission of the mounted root directory, nil to leave it.
	Mode *uint32
}

// VolumeBlock is the `volume "name" { ... }` block.
type VolumeBlock struct {
	Name   string  `hcl:"name,label"`
	DUID   *string `hcl:"duid,optional"`
	Size   *string `hcl:"size,optional"`
	Mount  string  `hcl:"mount"`
	Format bool    `hcl:"format,optional"`
	Grow   bool    `hcl:"grow,optional"`
	Owner  *string `hcl:"owner,optional"`
	Mode   *string `hcl:"mode,optional"`
}

// block is the inverse of newVolume.
func (v Volume) block() VolumeBlock {
	b := VolumeBlock{Name: v.Name, Mount: v.Mount, Format: v.Format, Grow: v.Grow}
	if v.DUID != "" {
		b.DUID = &v.DUID
	}
	if v.Size != 0 {
		s := strconv.FormatUint(v.Size>>10, 10) + "K"
		b.Size = &s
	}
	if v.Owner != "" {
		b.Owner = &v.Owner
	}
	if v.Mode != nil {
		m := strconv.FormatUint(uint64(*v.Mode), 8)
		b.Mode = &m
	}
	return b
}

// buildVolumes validates the volume blocks, alone and against each other.
func buildVolumes(blocks []VolumeBlock) ([]Volume, error) {
	if len(blocks) > MaxVolumes {
		return nil, fmt.Errorf("volume: more than %d", MaxVolumes)
	}
	var out []Volume
	for _, b := range blocks {
		v, err := newVolume(b)
		if err != nil {
			return nil, fmt.Errorf("volume %q: %w", b.Name, err)
		}
		for _, o := range out {
			switch {
			case o.Name == v.Name:
				return nil, fmt.Errorf("volume %q: defined twice", v.Name)
			case o.DUID != "" && o.DUID == v.DUID:
				return nil, fmt.Errorf("volume %q: same duid as volume %q", v.Name, o.Name)
			case o.Size != 0 && o.Size == v.Size:
				return nil, fmt.Errorf("volume %q: same size as volume %q: the disks could not be told apart", v.Name, o.Name)
			case within(o.Mount, v.Mount) || within(v.Mount, o.Mount):
				return nil, fmt.Errorf("volume %q: mount %q overlaps that of volume %q", v.Name, v.Mount, o.Name)
			}
		}
		out = append(out, v)
	}
	return out, nil
}

func newVolume(b VolumeBlock) (Volume, error) {
	v := Volume{Name: b.Name, Mount: b.Mount, Format: b.Format, Grow: b.Grow}
	if !ValidVolumeName(b.Name) {
		return v, fmt.Errorf("bad name: want a lower-case letter then up to %d of a-z 0-9 _ -", MaxVolumeName-1)
	}
	if (b.DUID == nil) == (b.Size == nil) {
		return v, errors.New("want exactly one of duid and size")
	}
	if b.DUID != nil {
		if !ValidDUID(*b.DUID) {
			return v, fmt.Errorf("duid %q: want 16 lower-case hex digits, not all zero", *b.DUID)
		}
		if b.Format {
			return v, errors.New("format needs size: a disk with a duid is already labelled and is never formatted")
		}
		v.DUID = *b.DUID
	}
	if b.Size != nil {
		n, err := ParseVolumeSize(*b.Size)
		if err != nil {
			return v, fmt.Errorf("size: %w", err)
		}
		v.Size = n
	}
	if err := ValidMountPath(b.Mount); err != nil {
		return v, fmt.Errorf("mount: %w", err)
	}
	if b.Owner != nil {
		if !ValidUserName(*b.Owner) || *b.Owner == "." || *b.Owner == ".." {
			return v, fmt.Errorf("owner %q: bad name", *b.Owner)
		}
		v.Owner = *b.Owner
	}
	if b.Mode != nil {
		m, err := strconv.ParseUint(*b.Mode, 8, 32)
		if err != nil || m > 0o777 {
			return v, fmt.Errorf("mode %q: want octal 0000-0777", *b.Mode)
		}
		m32 := uint32(m)
		v.Mode = &m32
	}
	return v, nil
}

// ValidVolumeName accepts a name that fits a disklabel pack name.
func ValidVolumeName(n string) bool {
	if n == "" || len(n) > MaxVolumeName || n[0] < 'a' || n[0] > 'z' {
		return false
	}
	for _, r := range n {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// ValidDUID accepts a disklabel UID as sysctl hw.disknames prints it. The zero
// UID means "no valid label" and selects nothing.
func ValidDUID(d string) bool {
	if len(d) != 16 || d == "0000000000000000" {
		return false
	}
	for _, r := range d {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// ParseVolumeSize reads a size such as "20G": digits and one of the binary
// suffixes K, M, G, T. The suffix is required, so that a byte count is never
// taken for a count of gigabytes.
func ParseVolumeSize(s string) (uint64, error) {
	if len(s) < 2 || len(s) > 20 {
		return 0, fmt.Errorf("%q: want a number and K, M, G or T", s)
	}
	shift := strings.IndexByte("KMGT", s[len(s)-1])
	if shift < 0 {
		return 0, fmt.Errorf("%q: want a number and K, M, G or T", s)
	}
	n, err := strconv.ParseUint(s[:len(s)-1], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q: want a number and K, M, G or T", s)
	}
	bits := 10 * (shift + 1)
	if n > MaxVolumeSize>>bits || n<<bits < MinVolumeSize {
		return 0, fmt.Errorf("%q: out of range", s)
	}
	return n << bits, nil
}

// systemTrees are refused together with everything under them: a data volume
// mounted there would hide part of the system (or guest-init's own state).
var systemTrees = []string{
	"/altroot", "/bin", "/boot", "/dev", "/etc", "/lib", "/libexec", "/mnt",
	"/proc", "/root", "/sbin", "/sys", "/tmp", "/usr",
	"/var/cron", "/var/db", "/var/empty", "/var/lib", "/var/log", "/var/run",
}

// systemDirs are refused themselves; a directory under them is allowed.
var systemDirs = []string{"/", "/home", "/opt", "/var"}

// ValidMountPath accepts a clean absolute path made of A-Z a-z 0-9 . _ - and /
// only (so no white space and nothing fstab(5) reads specially) that is not a
// system directory.
func ValidMountPath(p string) error {
	if p == "" || p[0] != '/' {
		return errors.New("path must be absolute")
	}
	if len(p) > MaxMountPath {
		return fmt.Errorf("path is longer than %d bytes", MaxMountPath)
	}
	for _, r := range p {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-' || r == '/') {
			return fmt.Errorf("path %q: character %q is not allowed", p, r)
		}
	}
	if path.Clean(p) != p {
		return fmt.Errorf("path %q is not clean", p)
	}
	for _, d := range systemDirs {
		if p == d {
			return fmt.Errorf("path %q is a system directory", p)
		}
	}
	for _, t := range systemTrees {
		if within(t, p) {
			return fmt.Errorf("path %q is in the system directory %s", p, t)
		}
	}
	return nil
}

// within reports whether p is dir or lies under it; both are clean.
func within(dir, p string) bool {
	return p == dir || strings.HasPrefix(p, dir+"/")
}
