//go:build linux

package gen

import (
	"bytes"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestAtomicOutputPreservesExtendedAttributes(t *testing.T) {
	for _, target := range []string{"file", "parent"} {
		t.Run(target, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "model.gen.go")
			if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
				t.Fatal(err)
			}
			attributePath := path
			if target == "parent" {
				attributePath = dir
			}
			const attributeName = "user.gorm_gen_test"
			value := []byte("preserved metadata")
			if err := syscall.Setxattr(attributePath, attributeName, value, 0); err != nil {
				t.Skipf("extended attributes unavailable: %v", err)
			}
			before, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if canReplaceOutputMetadata(path) {
				t.Fatal("extended attributes did not prevent inode replacement")
			}
			if err := writeFileAtomic(path, []byte("new"), 0640); err != nil {
				t.Fatal(err)
			}
			after, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if !os.SameFile(before, after) {
				t.Fatal("output with extended attributes changed its inode")
			}
			got := make([]byte, len(value))
			size, err := syscall.Getxattr(attributePath, attributeName, got)
			if err != nil || !bytes.Equal(got[:size], value) {
				t.Fatalf("extended attribute = %q, error=%v", got, err)
			}
			content, err := os.ReadFile(path)
			if err != nil || string(content) != "new" {
				t.Fatalf("output = %q, error=%v", content, err)
			}
		})
	}
}

func TestOutputMetadataLookupFailureIsConservative(t *testing.T) {
	if canReplaceOutputMetadata(filepath.Join(t.TempDir(), "missing.go")) {
		t.Fatal("metadata lookup failure allowed inode replacement")
	}
}
