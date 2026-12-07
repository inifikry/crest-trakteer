package core

import (
	"os/exec"
	"syscall"
)

// hideChildWindow menyembunyikan jendela console proses anak di
// Windows. Tanpa ini, aplikasi GUI (yang tidak punya console
// sendiri) akan membuat jendela cmd berkedip tiap kali memanggil
// crest-notify. Di CLI tidak terlihat karena CLI sudah jalan di
// dalam console.
func hideChildWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
