//go:build unix

package clip

import (
	"os"
	"os/exec"
	"syscall"
)

func startQuietly(c *exec.Cmd) error {
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // Ctrl+C is for Storedit alone, which then stops this
	if err := c.Start(); err != nil {
		return err
	}
	syscall.Setpriority(syscall.PRIO_PROCESS, c.Process.Pid, 10) // fine without
	return nil
}

func hold(p *os.Process, on bool) {
	if on {
		p.Signal(syscall.SIGSTOP)
	} else {
		p.Signal(syscall.SIGCONT)
	}
}
