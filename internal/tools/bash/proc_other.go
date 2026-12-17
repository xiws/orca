//go:build !unix

package bash

import "os/exec"

// configureProcessGroup 在非 Unix 平台不做额外配置，
// 由 exec.CommandContext 在上下文结束时终止进程。
func configureProcessGroup(cmd *exec.Cmd) {}
