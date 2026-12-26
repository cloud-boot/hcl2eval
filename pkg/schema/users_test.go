package schema

import (
	"reflect"
	"strings"
	"testing"
)

// checkAccepted states what must hold of any user that Build let through.
func checkAccepted(t *testing.T, u User) {
	t.Helper()
	if !ValidUserName(u.Name) {
		t.Fatalf("bad name accepted: %+v", u)
	}
	if !u.Create {
		if u.Groups != nil || u.Shell != "" || u.Doas != "" {
			t.Fatalf("account attributes without create: %+v", u)
		}
		return
	}
	if u.Name == "root" || len(u.Groups) > MaxGroups {
		t.Fatalf("unsafe account accepted: %+v", u)
	}
	for _, g := range u.Groups {
		if !ValidUserName(g) {
			t.Fatalf("bad group accepted: %+v", u)
		}
	}
	if u.Shell != "" && (ValidShell(u.Shell) != nil || u.Shell[0] != '/' || strings.ContainsAny(u.Shell, ": \n\x00")) {
		t.Fatalf("bad shell accepted: %+v", u)
	}
	if u.Doas != "" && u.Doas != DoasNopass {
		t.Fatalf("bad doas accepted: %+v", u)
	}
}

func TestCreateRoundTrip(t *testing.T) {
	c, err := decode(t, `user "ops" {
  create = true
  ssh_authorized_keys = ["`+goodKey+`"]
  groups = ["wheel", "staff"]
  shell  = "/bin/ksh"
  doas   = "nopass"
}
user "plain" {
  create = true
  doas   = "none"
}
user "openbsd" { create = false }
`)
	if err != nil {
		t.Fatal(err)
	}
	want := []User{
		{Name: "ops", SSHAuthorizedKeys: []string{goodKey}, Create: true, Groups: []string{"wheel", "staff"}, Shell: "/bin/ksh", Doas: DoasNopass},
		{Name: "plain", Create: true},
		{Name: "openbsd"},
	}
	if !reflect.DeepEqual(c.Users, want) {
		t.Fatalf("users:\n%#v\nwant\n%#v", c.Users, want)
	}
	back, err := Build(c.Document())
	if err != nil || !reflect.DeepEqual(c, back) {
		t.Errorf("round trip: %v\n%+v\n%+v", err, c, back)
	}
}

func TestCreateRefusals(t *testing.T) {
	groups := func(n int) string {
		var g []string
		for i := 0; i < n; i++ {
			g = append(g, `"g`+string(rune('a'+i))+`"`)
		}
		return "[" + strings.Join(g, ",") + "]"
	}
	in := func(body string) string { return "user \"u\" {\n create = true\n " + body + "\n}\n" }
	for name, c := range map[string]struct{ doc, want string }{
		"groups no create":   {`user "u" { groups = ["wheel"] }`, "need create"},
		"empty groups":       {`user "u" { groups = [] }`, "need create"},
		"shell no create":    {`user "u" { shell = "/bin/ksh" }`, "need create"},
		"doas no create":     {`user "u" { doas = "none" }`, "need create"},
		"create false":       {"user \"u\" {\n create = false\n doas = \"nopass\"\n}\n", "need create"},
		"root":               {`user "root" { create = true }`, "root cannot"},
		"digits":             {`user "0" { create = true }`, "user id"},
		"dot":                {`user "." {}`, "bad name"},
		"dotdot":             {`user ".." { create = true }`, "bad name"},
		"too many groups":    {in("groups = " + groups(MaxGroups+1)), "more than"},
		"group option":       {in(`groups = ["-o"]`), "bad name"},
		"group list":         {in(`groups = ["wheel,staff"]`), "bad name"},
		"group newline":      {in(`groups = ["a\nb"]`), "bad name"},
		"group twice":        {in(`groups = ["wheel", "wheel"]`), "listed twice"},
		"shell relative":     {in(`shell = "ksh"`), "clean absolute"},
		"shell empty":        {in(`shell = ""`), "clean absolute"},
		"shell slash":        {in(`shell = "/"`), "clean absolute"},
		"shell dotdot":       {in(`shell = "/bin/../ksh"`), "clean absolute"},
		"shell colon":        {in(`shell = "/bin/ksh:x"`), "bad character"},
		"shell space":        {in(`shell = "/bin/k sh"`), "bad character"},
		"shell newline":      {in(`shell = "/bin/ksh\n"`), "bad character"},
		"shell non ascii":    {in(`shell = "/bin/kshé"`), "bad character"},
		"shell long":         {in(`shell = "/` + strings.Repeat("a", MaxShell) + `"`), "longer than"},
		"doas rule text":     {in(`doas = "permit nopass root"`), "want"},
		"doas empty":         {in(`doas = ""`), "want"},
		"password":           {in(`password = "x"`), "password"},
		"name option":        {`user "-o" { create = true }`, "bad name"},
		"keys on new":        {in(`ssh_authorized_keys = ["no"]`), "key needs"},
		"groups at the cap?": {in("groups = " + groups(MaxGroups)), ""},
		"shell at the cap":   {in(`shell = "/` + strings.Repeat("a", MaxShell-1) + `"`), ""},
		"root keys only":     {`user "root" { ssh_authorized_keys = ["` + goodKey + `"] }`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := decode(t, c.doc)
			switch {
			case c.want == "" && err != nil:
				t.Errorf("refused: %v", err)
			case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
				t.Errorf("got %v, want an error containing %q", err, c.want)
			}
		})
	}
}
