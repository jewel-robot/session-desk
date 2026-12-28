package sessions

import (
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func configureCommand(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}

// Elevated Windows Terminal profiles can re-quote the whole command as a filename.
// Start PowerShell directly and let its new console supply interactive standard handles.
func startTerminal(plan ResumePlan) error {
	exe, err := windows.UTF16PtrFromString(plan.Executable)
	if err != nil {
		return err
	}
	argv := append([]string{plan.Executable}, plan.Arguments...)
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(argv))
	if err != nil {
		return err
	}
	var startup windows.StartupInfo
	startup.Cb = uint32(unsafe.Sizeof(startup))
	startup.Title, _ = windows.UTF16PtrFromString("Session Desk")
	var child windows.ProcessInformation
	if err := windows.CreateProcess(exe, line, nil, nil, false, windows.CREATE_NEW_CONSOLE, nil, nil, &startup, &child); err != nil {
		return err
	}
	windows.CloseHandle(child.Thread)
	windows.CloseHandle(child.Process)
	return nil
}
