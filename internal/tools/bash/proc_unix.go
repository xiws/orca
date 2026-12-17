//go:build unix

package bash

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// configureProcessGroup 让命令在独立进程组中运行，
// 上下文取消或超时时向整个进程组发送 SIGKILL，避免残留子进程。
func configureProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}
