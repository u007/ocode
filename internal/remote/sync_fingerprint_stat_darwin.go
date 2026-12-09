package remote

import (
	"fmt"
	"io/fs"
	"syscall"
)

// statCtimeIno returns the inode-change time (ns) and inode number behind info.
// ctime moves on every content write even when the mtime is restored, which is
// why the source fingerprint carries it.
func statCtimeIno(info fs.FileInfo) (int64, uint64, error) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, fmt.Errorf("stat %s: no unix stat data", info.Name())
	}
	return st.Ctimespec.Nano(), uint64(st.Ino), nil
}
