package schema

import (
	"strings"
	"testing"
)

// refusal runs f and turns a panic into a test failure, so that a guard that
// went missing is reported as a wrong answer and not as a crash.
func refusal(t *testing.T, what string, f func() error) error {
	t.Helper()
	var err error
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Errorf("%s: panicked instead of refusing: %v", what, r)
			}
		}()
		err = f()
	}()
	return err
}

func TestValidKeyNeedsTwoFields(t *testing.T) {
	for _, k := range []string{"", "ssh-ed25519", "   ssh-ed25519  "} {
		err := refusal(t, "ValidKey("+k+")", func() error { return ValidKey(k) })
		if err == nil || !strings.Contains(err.Error(), "type and a blob") {
			t.Errorf("ValidKey(%q) = %v, want a refusal naming the type and blob", k, err)
		}
	}
	if err := ValidKey("ssh-ed25519 AAAA"); err != nil {
		t.Errorf("two fields: %v", err)
	}
}

func TestBuildRunArgvBounds(t *testing.T) {
	over := make([]string, MaxArgs+1)
	for i := range over {
		over[i] = "x"
	}
	for name, argv := range map[string][]string{"empty": {}, "over": over} {
		err := refusal(t, name, func() error {
			_, err := Build(&Document{Run: [][]string{argv}})
			return err
		})
		if err == nil || !strings.Contains(err.Error(), "arguments") {
			t.Errorf("%s argv: got %v, want an arguments refusal", name, err)
		}
	}
	if _, err := Build(&Document{Run: [][]string{{"true"}}}); err != nil {
		t.Errorf("one argument: %v", err)
	}
}
