//go:build !linux

package backups

import (
	"errors"
	"io/fs"
)

// The panel runs on Linux. Elsewhere, only the tests do.

func ownerOf(info fs.FileInfo) ownership { return ownership{Mode: info.Mode().Perm()} }

func freeSpace(string) (uint64, error) { return 0, errors.ErrUnsupported }
