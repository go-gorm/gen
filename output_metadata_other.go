//go:build !linux

package gen

// Without a portable ACL/extended-attribute check, preserve existing inodes.
func canReplaceOutputMetadata(string) bool { return false }
