//go:build !linux

package containerapps

import "os/exec"

// ownProcessGroup does nothing outside Linux, where the panel does not run: cancelling the context
// kills only the process itself.
func ownProcessGroup(*exec.Cmd) {}
