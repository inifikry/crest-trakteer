//go:build !windows

package core

import "os/exec"

// hideChildWindow tidak melakukan apa-apa di luar Windows.
func hideChildWindow(cmd *exec.Cmd) {}
