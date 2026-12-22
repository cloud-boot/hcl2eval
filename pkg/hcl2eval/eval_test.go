package hcl2eval

import (
	"errors"
	"strings"
	"testing"

	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/function"
)

func TestLoadHappyPath(t *testing.T) {
	got := mustLoad(t, `#guest-init
locals {
  base = "web"
  full = "${local.base}-${instance.name}"
}
hostname = local.full
user "ops" { ssh_authorized_keys = ["k1", "k2"] }
file "/etc/motd" {
  content = <<-EOT
    hi ${upper(local.base)} $${literal}
    EOT
}
run = [["echo", "${length(range(3))}"], ["true"]]
`)
	if got.Hostname == nil || *got.Hostname != "web-i-1" {
		t.Errorf("hostname = %v", got.Hostname)
	}
	if len(got.Users) != 1 || got.Users[0].Name != "ops" || len(got.Users[0].Keys) != 2 {
		t.Errorf("users = %+v", got.Users)
	}
	if len(got.Files) != 1 || got.Files[0].Content != "hi WEB ${literal}\n" {
		t.Errorf("files = %+v", got.Files)
	}
	if len(got.Run) != 2 || got.Run[0][1] != "3" {
		t.Errorf("run = %v", got.Run)
	}
}

func TestLocalsRefusals(t *testing.T) {
	for name, c := range map[string]struct{ doc, want string }{
		"cycle":        {"locals {\n a = local.b\n b = local.a\n}\n", "Cycle in locals"},
		"self":         {"locals {\n a = local.a\n}\n", "Cycle in locals"},
		"unknown":      {"locals {\n a = local.nope\n}\n", "Unknown local"},
		"duplicate":    {"locals {\n a = 1\n}\nlocals {\n a = 2\n}\n", "Duplicate local"},
		"bare":         {"locals {\n a = local\n}\n", "Bad local reference"},
		"syntax":       {"hostname = \n", "config: user-data:"},
		"unknown attr": {"nonsense = 1\n", "Unsupported argument"},
	} {
		t.Run(name, func(t *testing.T) { mustRefuse(t, c.doc, c.want) })
	}
}

func TestErrorTextAndType(t *testing.T) {
	_, err := load("nonsense = 1\n")
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("%T is not *Error", err)
	}
	if e.Prefix != "config" || len(e.Diags) == 0 {
		t.Errorf("%+v", e)
	}
	if !strings.HasPrefix(err.Error(), "config: user-data:1:1: Unsupported argument") {
		t.Errorf("text = %q", err)
	}
}

func TestDefaults(t *testing.T) {
	var tg target
	err := Load([]byte("nonsense = 1\n"), &tg, Options{})
	if err == nil || !strings.HasPrefix(err.Error(), DefaultErrorPrefix+": "+DefaultFilename+":1:1") {
		t.Errorf("err = %v", err)
	}
}

func TestInputCap(t *testing.T) {
	var tg target
	doc := []byte("#" + strings.Repeat("x", 100) + "\n")
	if err := Load(doc, &tg, Options{}); err != nil {
		t.Fatal(err)
	}
	err := Load(doc, &tg, Options{Limits: Limits{MaxInput: 100}, ErrorPrefix: "p"})
	if err == nil || !strings.Contains(err.Error(), "p: 102 bytes exceeds the 100 cap") {
		t.Errorf("err = %v", err)
	}
	big := make([]byte, DefaultMaxInput+1)
	if err := Load(big, &tg, Options{}); err == nil {
		t.Error("default cap not applied")
	}
}

func TestLimitsAreApplied(t *testing.T) {
	var tg target
	doc := []byte("hostname = format(\"%100s\", \"\")\n")
	if err := Load(doc, &tg, Options{}); err != nil {
		t.Fatalf("default: %v", err)
	}
	err := Load(doc, &tg, Options{Limits: Limits{MaxFormatWidth: 99}})
	if err == nil || !strings.Contains(err.Error(), "width or precision") {
		t.Errorf("custom width cap: %v", err)
	}
	err = Load([]byte("hostname = \"${join(\"\", range(100))}\"\n"), &tg, Options{Limits: Limits{MaxEvalBytes: 1}})
	if err == nil || !strings.Contains(err.Error(), "budget") {
		t.Errorf("custom budget: %v", err)
	}
}

func TestLimitsResolved(t *testing.T) {
	d := DefaultLimits()
	if (Limits{}).Resolved() != d {
		t.Error("zero Limits do not resolve to the defaults")
	}
	l := Limits{MaxInput: 7}.Resolved()
	if l.MaxInput != 7 || l.MaxPattern != DefaultMaxPattern {
		t.Errorf("%+v", l)
	}
}

func TestVariablesCopiedAndLocalReserved(t *testing.T) {
	vars := map[string]cty.Value{"local": cty.StringVal("mine"), "x": cty.StringVal("v")}
	var tg target
	if err := Load([]byte("locals {\n a = \"l\"\n}\nhostname = \"${local.a}${x}\"\n"), &tg, Options{Variables: vars}); err != nil {
		t.Fatal(err)
	}
	if *tg.Hostname != "lv" {
		t.Errorf("hostname = %q", *tg.Hostname)
	}
	if vars["local"].AsString() != "mine" || len(vars) != 2 {
		t.Errorf("caller map changed: %v", vars)
	}
}

func TestCustomFunctionsAreGuarded(t *testing.T) {
	boom := function.New(&function.Spec{
		Type: function.StaticReturnType(cty.String),
		Impl: func([]cty.Value, cty.Type) (cty.Value, error) {
			return cty.StringVal(strings.Repeat("x", DefaultMaxValueBytes+1)), nil
		},
	})
	var tg target
	err := Load([]byte("hostname = boom()\n"), &tg, Options{Functions: map[string]function.Function{"boom": boom}})
	if err == nil || !strings.Contains(err.Error(), "budget") {
		t.Errorf("err = %v", err)
	}
	err = Load([]byte("hostname = upper(\"a\")\n"), &tg, Options{Functions: map[string]function.Function{"boom": boom}})
	if err == nil {
		t.Error("the default table leaked into a custom one")
	}
}

// FuzzLoad: whatever the input, Load returns (a refusal or a decoded document)
// in bounded time and memory; the corpus holds every bomb of the reviews.
func FuzzLoad(f *testing.F) {
	f.Add([]byte("#guest-init\n"))
	f.Add([]byte("#guest-init\nhostname = \"a-${instance.name}\"\n"))
	f.Add([]byte("#guest-init\nlocals {\n a = local.b\n b = local.a\n}\n"))
	f.Add([]byte("#guest-init\nfile \"/x\" {\n content = <<-EOT\n  ${os} $${x}\n  EOT\n}\nrun = [[\"a\", \"b\"]]\n"))
	f.Add([]byte("#cloud-config\nhostname: a\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 4096 {
			return // keep nested-loop expressions from stalling the fuzzer
		}
		_, _ = load(string(b))
	})
}
