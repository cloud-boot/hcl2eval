package schema

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

const (
	bootEntry = `{"segment":0,"bus":0,"device":1,"function":0,"size_bytes":1,"boot":true}`
	dataEntry = `{"segment":0,"bus":1,"device":0,"function":0,"size_bytes":2,"serial_prefix":"abc"}`
)

func doc(disks ...string) string {
	return `{"version":1,"disks":[` + strings.Join(disks, ",") + `]}`
}

// data returns a document of dataEntry with one part replaced.
func data(old, new string) string { return doc(strings.Replace(dataEntry, old, new, 1)) }

func entries(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf(`{"segment":0,"bus":%d,"device":0,"function":0,"size_bytes":2,"serial_prefix":"abc"}`, i)
	}
	return out
}

func TestParseBootFactsAccepts(t *testing.T) {
	got, err := ParseBootFacts([]byte(loaderDocument + " \t\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := BootFacts{Version: 1, Disks: []Disk{
		{Device: 1, SizeBytes: 71303168, Boot: true},
		{Bus: 1, SizeBytes: 106954752, SerialPrefix: "aaaaaaaa-bbbb-cccc-d"},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	// The limits are written as numbers, so that changing a constant or a
	// field width turns this red.
	widest := `{"segment":65535,"bus":255,"device":31,"function":7,"size_bytes":18446744073709551615,"serial_prefix":"ABCXYZabcxyz019._:-9"}`
	f, err := ParseBootFacts([]byte(doc(widest)))
	if err != nil {
		t.Fatal(err)
	}
	if w := (Disk{Segment: 65535, Bus: 255, Device: 31, Function: 7, SizeBytes: math.MaxUint64, SerialPrefix: "ABCXYZabcxyz019._:-9"}); f.Disks[0] != w {
		t.Errorf("widest entry: got %+v", f.Disks[0])
	}
	for name, in := range map[string]string{
		"no disks member": `{"version":1}`,
		"empty list":      doc(),
		"no boot disk":    doc(dataEntry),
		"32 disks":        doc(entries(32)...),
		"boot false":      data(`}`, `,"boot":false}`),
		"shared serial":   doc(dataEntry, strings.Replace(dataEntry, `"bus":1`, `"bus":2`, 1)),
		"other segment":   doc(dataEntry, strings.Replace(dataEntry, `"segment":0`, `"segment":1`, 1)),
		"other device":    doc(dataEntry, strings.Replace(dataEntry, `"device":0`, `"device":1`, 1)),
		"other function":  doc(dataEntry, strings.Replace(dataEntry, `"function":0`, `"function":1`, 1)),
		"8192 bytes":      doc() + strings.Repeat(" ", 8192-len(doc())),
	} {
		if _, err := ParseBootFacts([]byte(in)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if f, _ := ParseBootFacts([]byte(doc())); f.Disks != nil {
		t.Errorf("empty list: Disks = %#v, want nil", f.Disks)
	}
}

func TestParseBootFactsRefuses(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"8193 bytes", doc() + strings.Repeat(" ", 8193-len(doc())), "more than 8192"},
		{"nothing", ``, "not a valid document"},
		{"not an object", `[1]`, "not a valid document"},
		{"truncated", `{"version":1`, "not a valid document"},
		{"trailing value", doc() + `{}`, "not a valid document"},
		{"trailing junk", doc() + ` x`, "not a valid document"},
		{"trailing NUL", doc() + "\x00", "not a valid document"},
		{"invalid UTF-8", data(`abc`, "ab\xff"), "not a valid document"},
		{"unknown member", `{"version":1,"net":{}}`, "not a valid document"},
		{"unknown disk member", data(`}`, `,"serial":"x"}`), "not a valid document"},
		{"repeated version", `{"version":1,"version":1}`, "not a valid document"},
		{"repeated disks", `{"version":1,"disks":[],"disks":[]}`, "not a valid document"},
		{"repeated bus", data(`}`, `,"bus":1}`), "not a valid document"},
		{"repeated by escape", data(`}`, `,"bu\u0073":1}`), "not a valid document"},
		{"cased version", `{"Version":1}`, "not a valid document"},
		{"cased bus", data(`"bus"`, `"Bus"`), "not a valid document"},
		{"null document", `null`, "null"},
		{"null version", `{"version":null}`, "null"},
		{"null disks", `{"version":1,"disks":null}`, "null"},
		{"null disk", doc(`null`), "null"},
		{"null boot", data(`}`, `,"boot":null}`), "null"},
		{"null serial", doc(strings.Replace(bootEntry, `}`, `,"serial_prefix":null}`, 1)), "null"},
		{"null segment", data(`"segment":0`, `"segment":null`), "null"},
		{"no version", `{"disks":[]}`, "no version"},
		{"version 0", `{"version":0}`, "version 0"},
		{"version 2", `{"version":2}`, "version 2"},
		{"version string", `{"version":"1"}`, "not a valid document"},
		{"33 disks", doc(entries(33)...), "more than 32"},
		{"no segment", data(`"segment":0,`, ``), "required"},
		{"no bus", data(`"bus":1,`, ``), "required"},
		{"no device", data(`"device":0,`, ``), "required"},
		{"no function", data(`"function":0,`, ``), "required"},
		{"no size", data(`"size_bytes":2,`, ``), "required"},
		{"segment 65536", data(`"segment":0`, `"segment":65536`), "not a valid document"},
		{"bus 256", data(`"bus":1`, `"bus":256`), "not a valid document"},
		{"size 2^64", data(`"size_bytes":2`, `"size_bytes":18446744073709551616`), "not a valid document"},
		{"negative", data(`"bus":1`, `"bus":-1`), "not a valid document"},
		{"fraction", data(`"bus":1`, `"bus":1.0`), "not a valid document"},
		{"exponent", data(`"bus":1`, `"bus":1e0`), "not a valid document"},
		{"device 32", data(`"device":0`, `"device":32`), "above 31"},
		{"function 8", data(`"function":0`, `"function":8`), "above 7"},
		{"size 0", data(`"size_bytes":2`, `"size_bytes":0`), "size_bytes is 0"},
		{"one address", doc(dataEntry, dataEntry), "one PCI address"},
		{"two boot disks", doc(bootEntry, strings.Replace(bootEntry, `"bus":0`, `"bus":9`, 1)), "second boot disk"},
		{"boot with serial", doc(strings.Replace(bootEntry, `}`, `,"serial_prefix":"a"}`, 1)), "boot disk has a serial_prefix"},
		{"boot with empty serial", doc(strings.Replace(bootEntry, `}`, `,"serial_prefix":""}`, 1)), "boot disk has a serial_prefix"},
		{"no serial", data(`,"serial_prefix":"abc"`, ``), "no serial_prefix"},
		{"empty serial", data(`abc`, ``), "no serial_prefix"},
		{"21 byte serial", data(`abc`, strings.Repeat("a", 21)), "more than 20"},
		{"space in serial", data(`abc`, `a c`), "outside"},
		{"slash in serial", data(`abc`, `a/c`), "outside"},
		{"non-ASCII serial", data(`abc`, `é`), "outside"},
		{"escaped NUL in serial", data(`abc`, `a\u0000`), "outside"},
	} {
		got, err := parseNoCrash([]byte(c.in))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want one containing %q", c.name, err, c.want)
		}
		if !reflect.DeepEqual(got, BootFacts{}) {
			t.Errorf("%s: a refused document returned %+v", c.name, got)
		}
	}
}

func TestParseBootFactsErrorsAreBounded(t *testing.T) {
	long := strings.Repeat("A", 4000)
	for _, in := range []string{
		`{"version":1,"` + long + `":1}`,
		`{"version":1,"` + long + `":1,"` + long + `":1}`,
		`{"version":` + strings.Repeat("9", 4000) + `}`,
		data(`abc`, long),
	} {
		_, err := ParseBootFacts([]byte(in))
		if err == nil || len(err.Error()) > 250 {
			t.Errorf("want a short refusal, got %.300v", err)
		}
	}
}

// parseNoCrash reports a crash of the reader as its result, so that the case
// which caused it fails by name: a document is refused with an error, never
// with a crash.
func parseNoCrash(data []byte) (f BootFacts, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("the reader crashed: %v", r)
		}
	}()
	return ParseBootFacts(data)
}

var serialShape = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,20}$`)

// FuzzParseBootFacts holds every accepted document to the rules, stated here a
// second time, and to a round trip.
func FuzzParseBootFacts(f *testing.F) {
	f.Add([]byte(loaderDocument))
	f.Add([]byte(doc(bootEntry, dataEntry)))
	f.Fuzz(func(t *testing.T, in []byte) {
		got, err := ParseBootFacts(in)
		if err != nil {
			return
		}
		if len(in) > 8192 || got.Version != 1 || len(got.Disks) > 32 || !json.Valid(in) {
			t.Fatalf("accepted %q", in)
		}
		seen := map[[4]int]bool{}
		boots := 0
		for _, d := range got.Disks {
			at := [4]int{int(d.Segment), int(d.Bus), int(d.Device), int(d.Function)}
			if seen[at] || d.Device > 31 || d.Function > 7 || d.SizeBytes == 0 {
				t.Fatalf("accepted %q", in)
			}
			seen[at] = true
			if d.Boot {
				boots++
				if d.SerialPrefix != "" {
					t.Fatalf("accepted %q", in)
				}
			} else if !serialShape.MatchString(d.SerialPrefix) {
				t.Fatalf("accepted %q", in)
			}
		}
		if boots > 1 {
			t.Fatalf("accepted %q", in)
		}
		out, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		again, err := ParseBootFacts(out)
		if err != nil || !reflect.DeepEqual(again, got) {
			t.Fatalf("round trip of %q through %q: %+v, %v", in, out, again, err)
		}
	})
}
