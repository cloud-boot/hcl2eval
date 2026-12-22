//go:build unix

package isolate

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestMain makes this binary its own child (Main) and the helper processes of
// the tests below.
func TestMain(m *testing.M) {
	Main("helper-upper", func(in []byte) ([]byte, error) {
		return bytes.ToUpper(in), nil
	})
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "helper-busy":
			// A loop that never allocates: only RLIMIT_CPU stops it. Go ignores
			// SIGXCPU, so the hard limit (one second later) does the killing.
			limitSelf(1, 0)
			for {
			}
		case "helper-limits":
			var d0 syscall.Rlimit
			_ = syscall.Getrlimit(syscall.RLIMIT_DATA, &d0)
			limitSelf(7, 0) // 0 = no data limit: the data limit stays as it was
			var c, d1 syscall.Rlimit
			_ = syscall.Getrlimit(syscall.RLIMIT_CPU, &c)
			_ = syscall.Getrlimit(syscall.RLIMIT_DATA, &d1)
			fmt.Printf("cpu=%d/%d data-kept=%v\n", c.Cur, c.Max, d0 == d1)
			os.Exit(0)
		}
	}
	os.Exit(m.Run())
}

func spec(exe string, args ...string) Spec {
	return Spec{Exe: exe, Args: args, Timeout: 5 * time.Second, MaxOutput: 1 << 20, Name: "config"}
}

func TestKilledChildIsAnError(t *testing.T) {
	_, err := Run(spec("/bin/sh", "-c", "kill -9 $$"), nil)
	if err == nil || !strings.Contains(err.Error(), "config: evaluator failed") {
		t.Fatalf("a killed child gave %v", err)
	}
	if IsRefusal(err) {
		t.Errorf("a killed child is not a refusal: %v", err)
	}
}

func TestRunRoundTrip(t *testing.T) {
	s := spec(os.Args[0], "helper-upper")
	out, err := Run(s, []byte("hello"))
	if err != nil || string(out) != "HELLO\n" {
		t.Errorf("got %q, %v", out, err)
	}
	// An empty Exe is this executable.
	s.Exe = ""
	if out, err := Run(s, []byte("x")); err != nil || string(out) != "X\n" {
		t.Errorf("Exe empty: %q, %v", out, err)
	}
}

func TestRunNameDefault(t *testing.T) {
	_, err := Run(Spec{Exe: "/nonexistent/evaluator", Timeout: time.Second, MaxOutput: 10}, nil)
	if err == nil || !strings.HasPrefix(err.Error(), "isolate: evaluator failed") {
		t.Errorf("err = %v", err)
	}
}

func TestRunEmptyEnvironment(t *testing.T) {
	t.Setenv("ISOLATE_SECRET", "leak")
	out, err := Run(spec("/usr/bin/env"), nil)
	if err != nil || len(out) != 0 {
		t.Errorf("the child saw an environment: %q, %v", out, err)
	}
}

func TestRunFailures(t *testing.T) {
	cpuWant, cpuMax := "evaluator failed", 8*time.Second
	cpuTimeout := 20 * time.Second
	if runtime.GOOS == "darwin" {
		// darwin accepts RLIMIT_CPU and does not enforce it: the wall timeout is
		// what stops the loop there.
		cpuWant, cpuMax, cpuTimeout = "did not finish", 5*time.Second, 2*time.Second
	}
	short := func(s Spec) Spec { s.Timeout = 300 * time.Millisecond; return s }
	for _, c := range []struct {
		name string
		spec Spec
		want string
		max  time.Duration
	}{
		{"hang", short(spec("/bin/sleep", "60")), "did not finish", 5 * time.Second},
		{"hang holding the pipe", short(spec("/bin/sh", "-c", "sleep 60 & wait")), "did not finish", 5 * time.Second},
		{"cpu bomb", func() Spec { s := spec(os.Args[0], "helper-busy"); s.Timeout = cpuTimeout; return s }(), cpuWant, cpuMax},
		{"exit status", spec("/bin/sh", "-c", "echo oops >&2; exit 3"), "oops", 5 * time.Second},
		{"too many bytes", func() Spec { s := spec("/usr/bin/yes"); s.MaxOutput = 1024; return s }(), "wrote more than 1024 bytes", 5 * time.Second},
		{"missing program", spec("/nonexistent/evaluator"), "evaluator failed", 5 * time.Second},
	} {
		t.Run(c.name, func(t *testing.T) {
			start := time.Now()
			out, err := Run(c.spec, nil)
			took := time.Since(start)
			if err == nil || out != nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %q, %v; want an error containing %q", out, err, c.want)
			}
			if IsRefusal(err) {
				t.Errorf("%v is not a refusal", err)
			}
			if took > c.max {
				t.Errorf("took %v, bound %v", took, c.max)
			}
		})
	}
}

func TestRunInputCap(t *testing.T) {
	// No child can start: only the check in Run can say "over the".
	s := spec("/nonexistent/evaluator")
	_, err := Run(s, make([]byte, MaxChildInput+1))
	if err == nil || !strings.Contains(err.Error(), "over the") || !IsRefusal(err) {
		t.Errorf("an input over the cap gave %v", err)
	}
	if _, err := Run(s, make([]byte, MaxChildInput)); err == nil || strings.Contains(err.Error(), "over the") {
		t.Errorf("an input at the cap gave %v, want the child to be started", err)
	}
}

func TestRefuse(t *testing.T) {
	base := errors.New("bad")
	r := Refuse(base)
	if !IsRefusal(r) || !errors.Is(r, base) || r.Error() != "bad" {
		t.Errorf("Refuse: %v", r)
	}
	if IsRefusal(base) || IsRefusal(nil) {
		t.Error("a plain error is not a refusal")
	}
	if !IsRefusal(fmt.Errorf("wrapped: %w", r)) {
		t.Error("a wrapped refusal is lost")
	}
}

func TestDefaultSpec(t *testing.T) {
	s := DefaultSpec("child", "x")
	if len(s.Args) != 2 || s.Timeout != 8*time.Second || s.MaxOutput != MaxChildOutput {
		t.Errorf("%+v", s)
	}
}

func TestClipAndNote(t *testing.T) {
	if got := Clip(strings.Repeat("x", maxChildNote+1)); len(got) != maxChildNote {
		t.Errorf("Clip over the cap kept %d bytes", len(got))
	}
	if got := Clip(strings.Repeat("x", maxChildNote)); len(got) != maxChildNote {
		t.Errorf("Clip at the cap kept %d bytes", len(got))
	}
	if got := Note(nil); got != "" {
		t.Errorf("Note(nil) = %q", got)
	}
	if got := Note([]byte(" boom \n")); got != ": boom" {
		t.Errorf("Note = %q", got)
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("read failed") }

func TestServeProtocol(t *testing.T) {
	var out bytes.Buffer
	echo := func(in []byte) ([]byte, error) { return in, nil }
	if err := Serve(failingReader{}, &out, echo); err == nil || !strings.Contains(err.Error(), "read failed") {
		t.Errorf("an unreadable stdin gave %v", err)
	}
	if err := Serve(strings.NewReader(strings.Repeat(" ", MaxChildInput+1)), &out, echo); err == nil || !strings.Contains(err.Error(), "over the cap") {
		t.Errorf("an input over the cap gave %v", err)
	}
	if err := Serve(strings.NewReader(strings.Repeat(" ", MaxChildInput)), &out, echo); err != nil {
		t.Errorf("an input at the cap gave %v", err)
	}
	out.Reset()
	if err := Serve(strings.NewReader("abc"), &out, echo); err != nil || out.String() != "abc\n" {
		t.Errorf("got %q, %v", out.String(), err)
	}
	boom := func([]byte) ([]byte, error) { return nil, errors.New("boom") }
	if err := Serve(strings.NewReader("x"), &out, boom); err == nil || err.Error() != "boom" {
		t.Errorf("a handler error gave %v", err)
	}
}

func TestCapWriter(t *testing.T) {
	// stderr keeps the head and never fails.
	w := &capWriter{max: 4}
	if n, err := w.Write([]byte("abcdefgh")); n != 8 || err != nil || w.buf.String() != "abcd" || w.over {
		t.Errorf("stderr writer: %d, %v, %q, over=%v", n, err, w.buf.String(), w.over)
	}
	// stdout fails past the cap and kills.
	killed := false
	w = &capWriter{max: 4, cancel: func() { killed = true }}
	if _, err := w.Write([]byte("abcd")); err != nil || w.over || killed {
		t.Errorf("at the cap: %v over=%v killed=%v", err, w.over, killed)
	}
	if _, err := w.Write([]byte("e")); err == nil || !w.over || !killed || w.buf.String() != "abcd" {
		t.Errorf("past the cap: %v over=%v killed=%v %q", err, w.over, killed, w.buf.String())
	}
}

func TestLimitSelf(t *testing.T) {
	if !strings.HasSuffix(os.Args[0], ".test") {
		t.Skip("not a test binary")
	}
	out, err := exec.Command(os.Args[0], "helper-limits").Output()
	if err != nil {
		t.Fatal(err)
	}
	if want := "cpu=7/8 data-kept=true\n"; string(out) != want {
		t.Errorf("limits = %q, want %q", out, want)
	}
}
