package isolate

import "testing"

// TestCapWriter asserts both behaviours past the cap: a writer without cancel
// (stderr) swallows the excess and keeps the head, one with cancel (stdout)
// fails and cancels.
func TestCapWriterPastCap(t *testing.T) {
	quiet := &capWriter{max: 4}
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("a writer without cancel panicked: %v", r)
		}
	}()
	if n, err := quiet.Write([]byte("abcdef")); n != 6 || err != nil || quiet.over || quiet.buf.String() != "abcd" {
		t.Errorf("stderr writer: n=%d err=%v over=%v buf=%q", n, err, quiet.over, quiet.buf.String())
	}
	cancelled := 0
	loud := &capWriter{max: 4, cancel: func() { cancelled++ }}
	if n, err := loud.Write([]byte("abcdef")); n != 0 || err == nil || !loud.over || cancelled != 1 || loud.buf.String() != "abcd" {
		t.Errorf("stdout writer: n=%d err=%v over=%v cancelled=%d buf=%q", n, err, loud.over, cancelled, loud.buf.String())
	}
}
