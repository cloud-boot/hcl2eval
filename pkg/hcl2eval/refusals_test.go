package hcl2eval

import (
	"errors"
	"strings"
	"testing"
)

// TestLoadRefusals asserts, for each refusal path of Load and evalLocals, that
// the document is refused with an *Error carrying the expected diagnostic, and
// that its accepted neighbours are not.
func TestLoadRefusals(t *testing.T) {
	type doc struct {
		Hostname *string `hcl:"hostname,optional"`
	}
	for name, c := range map[string]struct{ src, want string }{
		"syntax error":        {"hostname = \"a\"\n$$$\n", ""},
		"locals extra label":  {"locals \"x\" {\n a = 1\n}\n", ""},
		"locals nested block": {"locals {\n a {}\n}\n", ""},
		"bare local":          {"locals {\n a = local\n}\n", "write local.NAME"},
		"local index number":  {"locals {\n a = local[0]\n}\n", "write local.NAME"},
		"unknown local":       {"locals {\n a = local.nope\n}\n", "local.nope is not defined"},
		"unknown local index": {"locals {\n a = local[\"nope\"]\n}\n", "local.nope is not defined"},
	} {
		t.Run(name, func(t *testing.T) {
			var err error
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("panicked instead of refusing: %v", r)
					}
				}()
				err = Load([]byte(c.src), &doc{}, Options{})
			}()
			var e *Error
			if !errors.As(err, &e) {
				t.Fatalf("got %v (%T), want an *Error", err, err)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %q, want it to contain %q", err, c.want)
			}
		})
	}
	// The accepted neighbour: a string index names a local like an attribute.
	var d doc
	if err := Load([]byte("locals {\n a = \"x\"\n}\nhostname = local[\"a\"]\n"), &d, Options{}); err != nil || d.Hostname == nil || *d.Hostname != "x" {
		t.Errorf("local[\"a\"]: %v %v", err, d.Hostname)
	}
}
