package clip

import (
	"os"
	"os/exec"
	"syscall"
)

func startQuietly(c *exec.Cmd) error {
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x4000 | 0x200} // BELOW_NORMAL_PRIORITY_CLASS, and Ctrl+C is for Storedit alone, which then stops this
	return c.Start()
}

var (
	ntdll  = syscall.NewLazyDLL("ntdll.dll")
	freeze = ntdll.NewProc("NtSuspendProcess")
	thaw   = ntdll.NewProc("NtResumeProcess")
)

func hold(p *os.Process, on bool) {
	h, err := syscall.OpenProcess(0x0800, false, uint32(p.Pid)) // PROCESS_SUSPEND_RESUME
	if err != nil {
		return
	}
	defer syscall.CloseHandle(h)
	if on {
		freeze.Call(uintptr(h))
	} else {
		thaw.Call(uintptr(h))
	}
}
