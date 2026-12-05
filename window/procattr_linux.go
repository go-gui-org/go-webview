//go:build linux && !android

package window

import (
	"os/exec"
	"syscall"
)

// setProcAttr asks the kernel to end the helper when the app dies, on top
// of the pipe EOF the helper already reacts to. Pdeathsig fires when the
// thread that started the child exits, so a helper started from a
// goroutine whose thread later ends would be killed early: Open is called
// on go-gui's main thread, which lives as long as the process.
func setProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
}
