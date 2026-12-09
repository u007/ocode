//go:build !darwin && !linux

package remote

import "io/fs"

// statCtimeIno has no portable ctime or inode on this platform (Windows): both
// are zero. LIMITATION: the fingerprint then rests on size, mtime and mode, so a
// same-size edit whose mtime is restored (or an edit inside a file replaced by a
// new inode) is not seen by the change gate on Windows. Only the gate is
// affected; a forced sync (force=true) still bypasses the gate.
func statCtimeIno(_ fs.FileInfo) (int64, uint64, error) {
	return 0, 0, nil
}
