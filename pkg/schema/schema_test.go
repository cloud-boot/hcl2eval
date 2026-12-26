package schema

import (
	"reflect"
	"strings"
	"testing"

	"github.com/cloud-boot/hcl2eval/pkg/hcl2eval"
)

const goodKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA me@host"

func decode(t *testing.T, src string) (*Config, error) {
	t.Helper()
	var d Document
	if err := hcl2eval.Load([]byte(src), &d, hcl2eval.Options{ErrorPrefix: "config", Filename: "user-data"}); err != nil {
		return nil, err
	}
	return Build(&d)
}

func TestSchemaVersion(t *testing.T) {
	if SchemaVersion != "0.4.0" {
		t.Errorf("SchemaVersion = %q", SchemaVersion)
	}
}

func TestBuildAndRoundTrip(t *testing.T) {
	c, err := decode(t, `hostname = "web"
user "ops" { ssh_authorized_keys = ["`+goodKey+`"] }
file "/etc/motd" {
  content = "hi"
  permissions = "0600"
}
run = [["echo", "a"], ["true"]]
`)
	if err != nil {
		t.Fatal(err)
	}
	if c.Hostname != "web" || len(c.Users) != 1 || c.WriteFiles[0].Perm != 0o600 || len(c.RunCmd) != 2 {
		t.Fatalf("%+v", c)
	}
	back, err := Build(c.Document())
	if err != nil || !reflect.DeepEqual(c, back) {
		t.Errorf("round trip: %v\n%+v\n%+v", err, c, back)
	}
}

func TestBuildRefusals(t *testing.T) {
	many := func(n int, f string) string {
		var b strings.Builder
		for i := 0; i < n; i++ {
			b.WriteString(strings.ReplaceAll(f, "N", strings.Repeat("a", i%20+1)+string(rune('a'+i%26))+string(rune('a'+i/26))))
		}
		return b.String()
	}
	for name, c := range map[string]struct{ doc, want string }{
		"hostname":        {`hostname = "-"`, "hostname"},
		"hostname long":   {`hostname = "` + strings.Repeat("a", 64) + `"`, "hostname"},
		"user name":       {`user "a b" {}`, "bad name"},
		"user twice":      {"user \"a\" {}\nuser \"a\" {}\n", "defined twice"},
		"key type":        {`user "a" { ssh_authorized_keys = ["rsa-x AAAA"] }`, "unsupported key type"},
		"key option":      {`user "a" { ssh_authorized_keys = ["command=\"x\" ssh-ed25519 AAAA"] }`, "key"},
		"key newline":     {`user "a" { ssh_authorized_keys = ["ssh-ed25519 AAAA\nssh-ed25519 BBBB"] }`, "control"},
		"key base64":      {`user "a" { ssh_authorized_keys = ["ssh-ed25519 !!!"] }`, "base64"},
		"file relative":   {"file \"x\" {\n content = \"\"\n}\n", "absolute"},
		"file dotdot":     {"file \"/a/../b\" {\n content = \"\"\n}\n", ".."},
		"file twice":      {"file \"/a\" {\n content = \"\"\n}\nfile \"/a\" {\n content = \"\"\n}\n", "defined twice"},
		"file perms":      {"file \"/a\" {\n content = \"\"\n permissions = \"0777777\"\n}\n", "permissions"},
		"file perms text": {"file \"/a\" {\n content = \"\"\n permissions = \"rw\"\n}\n", "permissions"},
		"file big":        {"file \"/a\" {\n content = \"${join(\"\", [for i in range(1100) : \"${format(\"%1000s\", \"\")}\"])}\"\n}\n", ""},
		"run empty":       {`run = [[]]`, "arguments"},
		"run no program":  {`run = [[""]]`, "empty program"},
		"too many users":  {many(MaxUsers+1, "user \"N\" {}\n"), "user: more than"},
		"too many files":  {many(MaxFiles+1, "file \"/N\" {\n content = \"\"\n}\n"), "file: more than"},
		"too many cmds":   {"run = [" + strings.Repeat(`["a"],`, MaxCommands+1) + "]", "run: more than"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := decode(t, c.doc)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want an error containing %q", err, c.want)
			}
		})
	}
}

// TestBuildBounds drives Build directly with a Document, on both sides of
// every cap, so each cap is asserted by its message and not by luck.
func TestBuildBounds(t *testing.T) {
	keys := func(n int) []string {
		k := make([]string, n)
		for i := range k {
			k[i] = goodKey
		}
		return k
	}
	args := func(n int) []string { return make([]string, n) }
	prog := func(n int) []string {
		a := args(n)
		for i := range a {
			a[i] = "x"
		}
		return a
	}
	big := func(n int) string { return strings.Repeat("a", n) }
	for name, c := range map[string]struct {
		doc  Document
		want string // "" = accepted
	}{
		"keys at cap":      {Document{Users: []UserBlock{{Name: "u", Keys: keys(MaxKeys)}}}, ""},
		"keys over cap":    {Document{Users: []UserBlock{{Name: "u", Keys: keys(MaxKeys + 1)}}}, "more than"},
		"file at cap":      {Document{Files: []FileBlock{{Path: "/a", Content: big(MaxFileBytes)}}}, ""},
		"file over cap":    {Document{Files: []FileBlock{{Path: "/a", Content: big(MaxFileBytes + 1)}}}, "byte cap"},
		"path NUL":         {Document{Files: []FileBlock{{Path: "/a\x00b", Content: ""}}}, "NUL"},
		"argv at cap":      {Document{Run: [][]string{prog(MaxArgs)}}, ""},
		"argv over cap":    {Document{Run: [][]string{prog(MaxArgs + 1)}}, "arguments"},
		"argv empty":       {Document{Run: [][]string{{}}}, "arguments"},
		"key at cap":       {Document{Users: []UserBlock{{Name: "u", Keys: []string{goodKey + " " + big(16384-len(goodKey)-1)}}}}, ""},
		"key over the cap": {Document{Users: []UserBlock{{Name: "u", Keys: []string{goodKey + " " + big(16384-len(goodKey))}}}}, "too long"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Build(&c.doc)
			switch {
			case c.want == "" && err != nil:
				t.Errorf("refused: %v", err)
			case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
				t.Errorf("got %v, want an error containing %q", err, c.want)
			}
		})
	}
	if err := ValidKey("ssh-ed25519"); err == nil || !strings.Contains(err.Error(), "type and a blob") {
		t.Errorf("a key without a blob: %v", err)
	}
}

func TestValidators(t *testing.T) {
	for _, h := range []string{"a", "web-1", "a.b.example.com", "A1", "host."} {
		if err := ValidHostname(h); err != nil {
			t.Errorf("ValidHostname(%q) = %v", h, err)
		}
	}
	for _, h := range []string{"", "-a", "a-", "a..b", "a_b", strings.Repeat("a.", 130)} {
		if ValidHostname(h) == nil {
			t.Errorf("ValidHostname(%q) accepted", h)
		}
	}
	for _, n := range []string{"root", "a-b", "a.b_c", "A1"} {
		if !ValidUserName(n) {
			t.Errorf("ValidUserName(%q) refused", n)
		}
	}
	for _, n := range []string{"", "-a", "a b", "a/b", ".", "..", strings.Repeat("a", 33)} {
		if ValidUserName(n) {
			t.Errorf("ValidUserName(%q) accepted", n)
		}
	}
	if err := ValidKey(goodKey); err != nil {
		t.Errorf("ValidKey(good) = %v", err)
	}
	for _, k := range []string{"", "ssh-ed25519", "x AAAA", "ssh-ed25519 AAAA\x00", strings.Repeat("a", 20000)} {
		if ValidKey(k) == nil {
			t.Errorf("ValidKey(%q) accepted", k)
		}
	}
}

func FuzzBuild(f *testing.F) {
	f.Add([]byte("hostname = \"a\"\nrun = [[\"x\"]]\n"))
	f.Add([]byte("file \"/x\" {\n content = \"c\"\n permissions = \"0644\"\n}\n"))
	f.Add([]byte("user \"u\" { ssh_authorized_keys = [\"" + goodKey + "\"] }\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 4096 {
			return
		}
		var d Document
		if hcl2eval.Load(b, &d, hcl2eval.Options{}) != nil {
			return
		}
		c, err := Build(&d)
		if err != nil {
			return
		}
		checkVolumes(t, c)
		for _, w := range c.WriteFiles {
			if !strings.HasPrefix(w.Path, "/") || w.Perm > 0o777 || len(w.Data) > MaxFileBytes {
				t.Fatalf("unsafe accepted: %+v", w)
			}
			for _, el := range strings.Split(w.Path, "/") {
				if el == ".." {
					t.Fatalf("dotdot accepted: %+v", w)
				}
			}
		}
		for _, cmd := range c.RunCmd {
			if len(cmd.Argv) == 0 || cmd.Argv[0] == "" {
				t.Fatalf("bad argv accepted: %+v", cmd)
			}
		}
		for _, u := range c.Users {
			checkAccepted(t, u)
		}
		back, err := Build(c.Document())
		if err != nil {
			t.Fatalf("a built config does not survive its own round trip: %v", err)
		}
		if !reflect.DeepEqual(c.Users, back.Users) {
			t.Fatalf("round trip changed the users:\n%+v\n%+v", c.Users, back.Users)
		}
	})
}
