//go:build !linux || android

package window

import "os/exec"

// setProcAttr has nothing to add here: the helper ends on pipe EOF.
func setProcAttr(*exec.Cmd) {}
