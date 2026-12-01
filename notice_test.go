package tfm

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestNoticeHashes keeps testdata/NOTICE honest: every .tfm in testdata is
// listed with its SHA-256, and every listed file hashes to what is stated.
func TestNoticeHashes(t *testing.T) {
	notice, err := os.ReadFile("testdata/NOTICE")
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]string{}
	for _, line := range strings.Split(strings.ReplaceAll(string(notice), "\r\n", "\n"), "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && len(f[0]) == 64 && strings.HasSuffix(f[1], ".tfm") {
			listed[f[1]] = f[0]
		}
	}
	files, err := filepath.Glob("testdata/*.tfm")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 || len(files) != len(listed) {
		t.Fatalf("%d .tfm files in testdata, %d listed in NOTICE", len(files), len(listed))
	}
	for _, p := range files {
		name := filepath.Base(p)
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(b)
		if got := hex.EncodeToString(sum[:]); got != listed[name] {
			t.Errorf("%s: sha256 %s, NOTICE says %q", name, got, listed[name])
		}
	}
}
