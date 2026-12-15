package backups

import (
	"github.com/riyaz7us/deployberry/internal/shared/errs"
	"io/fs"
	"syscall"
)

func ownerOf(info fs.FileInfo) ownership {
	o := ownership{Mode: info.Mode().Perm() | info.Mode()&(fs.ModeSetgid|fs.ModeSetuid|fs.ModeSticky)}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		o.UID, o.GID = int(stat.Uid), int(stat.Gid)
	}
	return o
}

// freeSpace returns how many bytes can be stored at a path.
func freeSpace(path string) (uint64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return 0, errs.Wrap(err, "Failed to read the free disk space")
	}
	return stat.Bavail * uint64(stat.Bsize), nil
}
