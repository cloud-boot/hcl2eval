package schema

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

// loaderDocument is a disks.json written by cloud-boot/loader under QEMU,
// reduced to two of its entries.
const loaderDocument = `{"version":1,"disks":[` +
	`{"segment":0,"bus":0,"device":1,"function":0,"size_bytes":71303168,"boot":true},` +
	`{"segment":0,"bus":1,"device":0,"function":0,"size_bytes":106954752,"serial_prefix":"aaaaaaaa-bbbb-cccc-d"}]}`

func TestBootFactsDocument(t *testing.T) {
	want := BootFacts{Version: BootFactsVersion, Disks: []Disk{
		{Device: 1, SizeBytes: 71303168, Boot: true},
		{Bus: 1, SizeBytes: 106954752, SerialPrefix: "aaaaaaaa-bbbb-cccc-d"},
	}}
	var got BootFacts
	dec := json.NewDecoder(bytes.NewReader([]byte(loaderDocument)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("decoded %+v, want %+v", got, want)
	}
	out, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != loaderDocument {
		t.Fatalf("encoded %s, want %s", out, loaderDocument)
	}
}

// A boot fact is never settable from a user data document.
func TestBootFactsHaveNoHCLTags(t *testing.T) {
	for _, v := range []any{BootFacts{}, Disk{}} {
		typ := reflect.TypeOf(v)
		for i := range typ.NumField() {
			if tag, ok := typ.Field(i).Tag.Lookup("hcl"); ok {
				t.Errorf("%s.%s has hcl tag %q", typ.Name(), typ.Field(i).Name, tag)
			}
		}
	}
}
