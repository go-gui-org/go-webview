package window

import (
	"os"
	"os/exec"
)

// envHelper marks the helper copy of the binary.
const envHelper = "GO_WEBVIEW_HELPER"

// startProcess starts the app's own binary as a helper. Its stdin and
// stdout are anonymous pipes to this process; its stderr is ours, so its
// logs show where the app's do.
func startProcess() (*proc, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), envHelper+"=1")
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	setProcAttr(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &proc{
		stdin:  stdin,
		stdout: stdout,
		wait:   cmd.Wait,
		kill:   func() { _ = cmd.Process.Kill() },
	}, nil
}
