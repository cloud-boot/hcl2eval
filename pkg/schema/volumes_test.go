package schema

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

const goodDUID = "0123456789abcdef"

// checkVolumes asserts what every accepted volume list guarantees, and that it
// survives the round trip unchanged.
func checkVolumes(t *testing.T, c *Config) {
	t.Helper()
	for i, v := range c.Volumes {
		if !ValidVolumeName(v.Name) || ValidMountPath(v.Mount) != nil {
			t.Fatalf("unsafe volume accepted: %+v", v)
		}
		if (v.DUID == "") == (v.Size == 0) {
			t.Fatalf("selector: %+v", v)
		}
		if v.Format && v.Size == 0 {
			t.Fatalf("format without size: %+v", v)
		}
		for _, o := range c.Volumes[:i] {
			if o.Name == v.Name || within(o.Mount, v.Mount) || within(v.Mount, o.Mount) ||
				(v.DUID != "" && o.DUID == v.DUID) || (v.Size != 0 && o.Size == v.Size) {
				t.Fatalf("ambiguous volumes: %+v %+v", o, v)
			}
		}
	}
	back, err := Build(c.Document())
	if err != nil {
		t.Fatalf("a built config does not survive its own round trip: %v", err)
	}
	if !reflect.DeepEqual(c.Volumes, back.Volumes) {
		t.Fatalf("round trip changed the volumes:\n%+v\n%+v", c.Volumes, back.Volumes)
	}
}

func TestVolumeRoundTrip(t *testing.T) {
	c, err := decode(t, `
volume "data" {
  size   = "20G"
  mount  = "/data"
  format = true
  grow   = true
  owner  = "www"
  mode   = "0750"
}
volume "pg" {
  duid  = "`+goodDUID+`"
  mount = "/var/postgresql"
}
`)
	if err != nil {
		t.Fatal(err)
	}
	m := uint32(0o750)
	want := []Volume{
		{Name: "data", Size: 20 << 30, Mount: "/data", Format: true, Grow: true, Owner: "www", Mode: &m},
		{Name: "pg", DUID: goodDUID, Mount: "/var/postgresql"},
	}
	if !reflect.DeepEqual(c.Volumes, want) {
		t.Fatalf("got %+v", c.Volumes)
	}
	checkVolumes(t, c)
}

// Each case differs from a valid block by the one thing its name says, and the
// error must be the one of that guard.
func TestVolumeRefusals(t *testing.T) {
	str := func(s string) *string { return &s }
	good := VolumeBlock{Name: "data", Size: str("1G"), Mount: "/data"}
	other := VolumeBlock{Name: "other", Size: str("2G"), Mount: "/other"}
	mod := func(f func(*VolumeBlock)) []VolumeBlock {
		b := good
		f(&b)
		return []VolumeBlock{b}
	}
	pair := func(f func(*VolumeBlock)) []VolumeBlock {
		b := other
		f(&b)
		return []VolumeBlock{good, b}
	}
	many := make([]VolumeBlock, MaxVolumes+1)
	for i := range many {
		many[i] = VolumeBlock{Name: fmt.Sprintf("v%d", i), Size: str(fmt.Sprintf("%dG", i+1)), Mount: fmt.Sprintf("/v%d", i)}
	}
	if _, err := Build(&Document{Volumes: []VolumeBlock{good, other}}); err != nil {
		t.Fatalf("the base blocks are refused: %v", err)
	}
	if _, err := Build(&Document{Volumes: many[:MaxVolumes]}); err != nil {
		t.Fatalf("%d volumes refused: %v", MaxVolumes, err)
	}
	for _, tc := range []struct {
		name, want string
		blocks     []VolumeBlock
	}{
		{"too many", "more than", many},
		{"empty name", "bad name", mod(func(b *VolumeBlock) { b.Name = "" })},
		{"long name", "bad name", mod(func(b *VolumeBlock) { b.Name = strings.Repeat("a", 17) })},
		{"name starts with digit", "bad name", mod(func(b *VolumeBlock) { b.Name = "1a" })},
		{"name with space", "bad name", mod(func(b *VolumeBlock) { b.Name = "a b" })},
		{"no selector", "exactly one", mod(func(b *VolumeBlock) { b.Size = nil })},
		{"two selectors", "exactly one", mod(func(b *VolumeBlock) { b.DUID = str(goodDUID) })},
		{"zero duid", "duid", mod(func(b *VolumeBlock) { b.Size, b.DUID = nil, str("0000000000000000") })},
		{"upper duid", "duid", mod(func(b *VolumeBlock) { b.Size, b.DUID = nil, str("0123456789ABCDEF") })},
		{"short duid", "duid", mod(func(b *VolumeBlock) { b.Size, b.DUID = nil, str("0123") })},
		{"format with duid", "never formatted", mod(func(b *VolumeBlock) { b.Size, b.DUID, b.Format = nil, str(goodDUID), true })},
		// Ahead of the empty size, which would panic without the length check.
		{"size too long", "want a number", mod(func(b *VolumeBlock) { b.Size = str("000000000000000000001G") })},
		{"size without suffix", "size", mod(func(b *VolumeBlock) { b.Size = str("20") })},
		{"size empty", "want a number", mod(func(b *VolumeBlock) { b.Size = str("") })},
		{"size letters", "want a number", mod(func(b *VolumeBlock) { b.Size = str("xG") })},
		// Without the suffix check this would be read as 2097152 bytes.
		{"size unknown suffix", "want a number", mod(func(b *VolumeBlock) { b.Size = str("2097152B") })},
		{"size too small", "out of range", mod(func(b *VolumeBlock) { b.Size = str("1K") })},
		{"size overflow", "out of range", mod(func(b *VolumeBlock) { b.Size = str("99999999999999999G") })},
		{"size wraps", "out of range", mod(func(b *VolumeBlock) { b.Size = str("16777217T") })},
		{"bad owner", "owner", mod(func(b *VolumeBlock) { b.Owner = str("a b") })},
		{"dotdot owner", "owner", mod(func(b *VolumeBlock) { b.Owner = str("..") })},
		{"setuid mode", "mode", mod(func(b *VolumeBlock) { b.Mode = str("4755") })},
		{"bad mode", "mode", mod(func(b *VolumeBlock) { b.Mode = str("rwx") })},
		{"same name", "defined twice", pair(func(b *VolumeBlock) { b.Name = "data" })},
		{"same size", "same size", pair(func(b *VolumeBlock) { b.Size = str("1024M") })},
		{"same duid", "same duid", []VolumeBlock{
			{Name: "a", DUID: str(goodDUID), Mount: "/a"}, {Name: "b", DUID: str(goodDUID), Mount: "/b"}}},
		{"same mount", "overlaps", pair(func(b *VolumeBlock) { b.Mount = "/data" })},
		{"mount under", "overlaps", pair(func(b *VolumeBlock) { b.Mount = "/data/sub" })},
		{"mount over", "overlaps", []VolumeBlock{
			{Name: "a", Size: str("1G"), Mount: "/d/sub"}, {Name: "b", Size: str("2G"), Mount: "/d"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Build(&Document{Volumes: tc.blocks})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestValidMountPath(t *testing.T) {
	for _, p := range []string{"/data", "/data/a.b_c-d", "/var/www/data", "/var/postgresql", "/home/shared", "/opt/x", "/usrdata", "/etcetera"} {
		if err := ValidMountPath(p); err != nil {
			t.Errorf("ValidMountPath(%q): %v", p, err)
		}
	}
	bad := []string{"", "data", "/", "/var", "/home", "/opt", "/data/", "//data", "/data/../etc", "/./data",
		"/da ta", "/da\tta", "/da\nta", "/da#ta", "/da\\ta", "/da:ta", "/da,ta", "/dat\x00a", "/dat\u00e9",
		"/" + strings.Repeat("a", MaxMountPath)}
	for _, d := range systemTrees {
		bad = append(bad, d, d+"/x")
	}
	for _, d := range []string{"/etc", "/usr", "/bin", "/sbin", "/dev"} {
		bad = append(bad, d)
	}
	for _, p := range bad {
		if ValidMountPath(p) == nil {
			t.Errorf("ValidMountPath(%q) accepted", p)
		}
	}
}
