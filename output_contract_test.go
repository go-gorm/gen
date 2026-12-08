package gen

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

func TestOutputUpdatesExistingFilesInReadOnlyDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires Unix directory permissions")
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "output.go")
	incrementalSource := filepath.Join(dir, "incremental.go")
	manifestPath := filepath.Join(dir, manifestFileName)
	for _, path := range []string{source, incrementalSource, manifestPath} {
		if err := os.WriteFile(path, []byte("package output\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(dir, 0555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(dir, 0700); err != nil {
			t.Error(err)
		}
	})
	probePath := filepath.Join(dir, ".permission-probe")
	if probe, err := os.OpenFile(probePath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600); err == nil {
		_ = probe.Close()
		_ = os.Remove(probePath)
		t.Skip("process can create files despite directory permissions")
	}

	g := NewGenerator(Config{OutPath: dir, Incremental: true})
	content := []byte("package output\n\nconst After = 1\n")
	if err := g.output(source, content); err != nil {
		t.Fatalf("update existing source: %v", err)
	}
	m := &genManifest{Version: 1, Files: map[string]string{}}
	var mu sync.Mutex
	if err := g.outputWithManifest(incrementalSource, content, m, filepath.Base(incrementalSource), &mu); err != nil {
		t.Fatalf("update existing incremental source: %v", err)
	}
	if err := saveManifest(manifestPath, m); err != nil {
		t.Fatalf("update existing manifest: %v", err)
	}
	for _, path := range []string{source, incrementalSource} {
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, content) {
			t.Fatalf("output %s = %q, error=%v", path, got, err)
		}
	}
	loaded, _, err := loadManifest(dir)
	if err != nil || loaded.Files[filepath.Base(incrementalSource)] != sha256Hex(content) {
		t.Fatalf("manifest = %#v, error=%v", loaded, err)
	}
}

func TestOutputSupportsSymlinkToDiscardDevice(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires Unix device and symbolic-link semantics")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "discard.go")
	if err := os.Symlink(os.DevNull, path); err != nil {
		t.Fatal(err)
	}
	g := NewGenerator(Config{OutPath: dir, Incremental: true})
	content := []byte("package output\n")
	if err := g.output(path, content); err != nil {
		t.Fatalf("source to discard device: %v", err)
	}
	m := &genManifest{Version: 1, Files: map[string]string{}}
	var mu sync.Mutex
	if err := g.outputWithManifest(path, content, m, filepath.Base(path), &mu); err != nil {
		t.Fatalf("incremental source to discard device: %v", err)
	}
	if err := saveManifest(path, m); err != nil {
		t.Fatalf("manifest to discard device: %v", err)
	}
	if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("output replaced symbolic link: info=%v error=%v", info, err)
	}
}

func TestOutputPreservesExistingPermissionsAndHardLinks(t *testing.T) {
	for _, kind := range []string{"source", "manifest"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "output.go")
			alias := filepath.Join(dir, "alias")
			if err := os.WriteFile(path, []byte("package output\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Link(path, alias); err != nil {
				t.Skipf("hard links unavailable: %v", err)
			}
			before, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if kind == "source" {
				g := NewGenerator(Config{OutPath: dir})
				err = g.output(path, []byte("package output\n\nconst After = 1\n"))
			} else {
				err = saveManifest(path, &genManifest{Version: 1, Files: map[string]string{"output.go": "hash"}})
			}
			if err != nil {
				t.Fatal(err)
			}
			after, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			linked, err := os.Stat(alias)
			if err != nil {
				t.Fatal(err)
			}
			if !os.SameFile(before, after) || !os.SameFile(after, linked) || after.Mode().Perm() != before.Mode().Perm() {
				t.Fatal("output changed its inode, hard-link relationship or permissions")
			}
			content, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			aliasContent, err := os.ReadFile(alias)
			if err != nil || !bytes.Equal(content, aliasContent) {
				t.Fatalf("hard-linked contents differ: error=%v", err)
			}
		})
	}
}
