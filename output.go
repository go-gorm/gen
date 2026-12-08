package gen

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
)

// writeFileAtomic publishes new files with a same-directory rename. Existing
// files use the same path only when their link count, ownership and metadata can
// be checked for safe inode replacement. Other existing files retain
// os.WriteFile's in-place behavior to preserve inode-bound metadata; those
// writes are not atomic. Final symlinks are followed in either case. This is not
// a transaction across generated files or a promise of power-failure durability.
func writeFileAtomic(path string, content []byte, perm os.FileMode) (err error) {
	path, err = outputTarget(path)
	if err != nil {
		return err
	}
	existing := false
	if info, statErr := os.Stat(path); statErr == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("cannot replace non-regular output file %s", path)
		}
		if !canReplaceOutputInode(info) || !canReplaceOutputMetadata(path) {
			return os.WriteFile(path, content, perm)
		}
		perm = info.Mode().Perm()
		existing = true
		// Renaming only needs write permission on the parent directory. Keep
		// the target's write-permission check without truncating its contents.
		current, openErr := os.OpenFile(path, os.O_WRONLY, 0)
		if openErr != nil {
			return openErr
		}
		if closeErr := current.Close(); closeErr != nil {
			return closeErr
		}
	} else if !os.IsNotExist(statErr) {
		return statErr
	}

	// OpenFile applies the process umask to new output files. Chmod after
	// CreateTemp would bypass it and could make generated files more accessible.
	var file *os.File
	for attempt := 0; attempt < 10; attempt++ {
		var suffix [12]byte
		if _, err = rand.Read(suffix[:]); err != nil {
			return err
		}
		temporary := filepath.Join(filepath.Dir(path), ".gen-"+hex.EncodeToString(suffix[:]))
		file, err = os.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
		if !os.IsExist(err) {
			break
		}
	}
	if err != nil {
		return err
	}
	temporary := file.Name()
	defer func() { _ = os.Remove(temporary) }()
	if existing {
		// The umask only applies when creating a file, not when replacing the
		// contents of an existing output with its already assigned permissions.
		if err = file.Chmod(perm); err != nil {
			_ = file.Close()
			return err
		}
	}
	if _, err = file.Write(content); err != nil {
		_ = file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	return os.Rename(temporary, path)
}

func outputTarget(path string) (string, error) {
	for links := 0; links < 255; links++ {
		parent, name := filepath.Split(path)
		if name == "" {
			return "", &os.PathError{Op: "write", Path: path, Err: os.ErrInvalid}
		}
		if parent == "" {
			parent = "."
		}
		parent, err := filepath.EvalSymlinks(parent)
		if err != nil {
			return "", err
		}
		path = filepath.Join(parent, name)
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			return path, nil
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink == 0 {
			return path, nil
		}
		target, err := os.Readlink(path)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(target) {
			// Preserve '..' until EvalSymlinks resolves its preceding component.
			// Cleaning first can follow a different target through a symlink.
			target = parent + string(filepath.Separator) + target
		}
		path = target
	}
	return "", fmt.Errorf("too many symbolic links in output path: %s", path)
}
