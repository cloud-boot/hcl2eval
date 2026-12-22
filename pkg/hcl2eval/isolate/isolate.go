// Package isolate runs an evaluation in a child process under kernel limits.
//
// The in-process budget of package hcl2eval bounds what a document may ask for,
// but a library call that does unbounded work BEFORE any result exists (a number
// with 30 million digits, a pattern that takes minutes) cannot be metered from
// outside it, and a hang or a kill of the caller itself would be met again at
// the next start. The child is the bound that does not depend on knowing every
// such call: CPU time, data size and wall time are limited by the kernel, and
// its death is an ordinary error.
//
// The package is payload-agnostic: Run sends bytes to a child and returns the
// bytes it wrote; Serve is the child's side. The caller owns the envelope and
// must treat what comes back as untrusted (validate it again).
package isolate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime/debug"
	"time"
)

const (
	// ChildCPU is the CPU seconds the child may use (RLIMIT_CPU: SIGXCPU, then
	// SIGKILL one second later). A legitimate document takes milliseconds.
	ChildCPU = 5
	// ChildData is RLIMIT_DATA; ChildSoftMemory is the Go runtime's own soft
	// limit, below it, so the collector works before the kernel refuses.
	ChildData       = 512 << 20
	ChildSoftMemory = 256 << 20
	// MaxChildInput and MaxChildOutput cap what the parent sends and reads.
	MaxChildInput  = 8 << 20
	MaxChildOutput = 48 << 20
	// maxChildNote caps the stderr and the error text kept of a child.
	maxChildNote = 4096
)

// Spec says how Run starts the child.
type Spec struct {
	Exe       string        // "" = os.Executable()
	Args      []string      // the child's argv[1:]; Run refuses none, a hidden subcommand is typical
	Timeout   time.Duration // wall clock, the child is killed (by PID) after it
	MaxOutput int64         // bytes read from the child's stdout
	// Name starts the text of every error, "<Name>: evaluator ...". Empty =
	// "isolate".
	Name string
}

// DefaultSpec is Spec with the shipped timeout and output cap.
func DefaultSpec(args ...string) Spec {
	return Spec{Args: args, Timeout: 8 * time.Second, MaxOutput: MaxChildOutput}
}

// A refusal is the document being refused (by the evaluator or by the checks of
// the caller): the same document is refused again, so it is final. Any other
// error of Run (the child could not start, timed out, was killed, wrote too
// much) may be transient on a loaded machine.
type refusal struct{ err error }

func (r *refusal) Error() string { return r.err.Error() }
func (r *refusal) Unwrap() error { return r.err }

// Refuse marks err as a deterministic refusal of the document.
func Refuse(err error) error { return &refusal{err} }

// IsRefusal reports whether err is a deterministic refusal of the document.
func IsRefusal(err error) bool {
	var r *refusal
	return errors.As(err, &r)
}

// Run starts the child described by s, feeds it in on stdin and returns what it
// wrote on stdout. The child gets an empty environment. Whatever the child does
// (crash, hang, be killed, write too much) comes back as an error; the bytes are
// not interpreted here. in over MaxChildInput is a refusal.
func Run(s Spec, in []byte) ([]byte, error) {
	name := s.Name
	if name == "" {
		name = "isolate"
	}
	if len(in) > MaxChildInput {
		return nil, Refuse(fmt.Errorf("%s: input is %d bytes, over the %d cap", name, len(in), MaxChildInput))
	}
	exe := s.Exe
	if exe == "" {
		exe, _ = os.Executable() // on failure exe is empty and starting it fails below
	}
	ctx, cancel := context.WithTimeout(context.Background(), s.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, s.Args...)
	cmd.Env = []string{} // nothing of the caller's environment
	cmd.Stdin = bytes.NewReader(in)
	out := &capWriter{max: s.MaxOutput, cancel: cancel}
	errOut := &capWriter{max: maxChildNote}
	cmd.Stdout, cmd.Stderr = out, errOut
	cmd.WaitDelay = time.Second // the kill is by PID; this closes pipes a grandchild holds
	runErr := cmd.Run()
	switch {
	case out.over:
		return nil, fmt.Errorf("%s: evaluator wrote more than %d bytes, killed", name, s.MaxOutput)
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return nil, fmt.Errorf("%s: evaluator did not finish in %v, killed", name, s.Timeout)
	case runErr != nil:
		return nil, fmt.Errorf("%s: evaluator failed: %v%s", name, runErr, Note(errOut.buf.Bytes()))
	}
	return out.buf.Bytes(), nil
}

// Clip caps s at the length kept of a child's error text.
func Clip(s string) string {
	if len(s) > maxChildNote {
		return s[:maxChildNote]
	}
	return s
}

// Note formats a child's stderr for an error message.
func Note(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	return ": " + string(bytes.TrimSpace(b))
}

// capWriter keeps at most max bytes and fails past them, so the copy stops, and
// calls cancel (which kills the child) when it has one.
type capWriter struct {
	buf    bytes.Buffer
	max    int64
	over   bool
	cancel func()
}

func (w *capWriter) Write(p []byte) (int, error) {
	if room := w.max - int64(w.buf.Len()); int64(len(p)) > room {
		w.buf.Write(p[:max(room, 0)])
		if w.cancel == nil {
			return len(p), nil // stderr: keep the head, drop the rest
		}
		w.over = true
		w.cancel()
		return 0, errors.New("evaluator output over the cap")
	}
	return w.buf.Write(p)
}

// Limit puts the kernel's limits on THIS process, which must be a child that
// does nothing else: CPU time, data size and the runtime's soft memory limit.
func Limit() {
	data := uint64(ChildData)
	if raceEnabled {
		data = 0 // no data limit, see race_on.go
	}
	limitSelf(ChildCPU, data)
	debug.SetMemoryLimit(ChildSoftMemory)
}

// Serve is the child's side of Run: it reads the input from stdin (at most
// MaxChildInput bytes), calls handle and writes the result and a newline to
// stdout. An ordinary refusal of the document is the handler's business (a
// result with exit 0); only a protocol fault is an error. The caller has called
// Limit.
func Serve(stdin io.Reader, stdout io.Writer, handle func(in []byte) ([]byte, error)) error {
	raw, err := io.ReadAll(io.LimitReader(stdin, MaxChildInput+1))
	if err != nil {
		return err
	}
	if len(raw) > MaxChildInput {
		return errors.New("input over the cap")
	}
	out, err := handle(raw)
	if err != nil {
		return err
	}
	_, err = stdout.Write(append(out, '\n'))
	return err
}

// Main lets a binary be its own evaluator child: when os.Args[1] is arg it
// limits the process, serves handle on stdin/stdout and exits; otherwise it
// returns. Call it first thing in main (or TestMain).
func Main(arg string, handle func(in []byte) ([]byte, error)) {
	if len(os.Args) > 1 && os.Args[1] == arg {
		Limit()
		if err := Serve(os.Stdin, os.Stdout, handle); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		os.Exit(0)
	}
}
