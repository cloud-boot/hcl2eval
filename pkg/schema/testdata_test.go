package schema

import (
	"os"
	"path/filepath"
	"testing"
)

// The documents under /testdata are the shared fixtures: every valid one builds,
// every invalid one is refused.
func TestTestdata(t *testing.T) {
	for kind, wantOK := range map[string]bool{"valid": true, "invalid": false} {
		files, err := filepath.Glob(filepath.Join("..", "..", "testdata", kind, "*.hcl"))
		if err != nil || len(files) == 0 {
			t.Fatalf("%s: no fixtures (%v)", kind, err)
		}
		for _, f := range files {
			t.Run(kind+"/"+filepath.Base(f), func(t *testing.T) {
				src, err := os.ReadFile(f)
				if err != nil {
					t.Fatal(err)
				}
				_, err = decode(t, string(src))
				if (err == nil) != wantOK {
					t.Errorf("err = %v, want ok = %v", err, wantOK)
				}
			})
		}
	}
}
