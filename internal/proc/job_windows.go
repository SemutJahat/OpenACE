//go:build windows

package proc

import (
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Process creation flags every child of OpenACE gets on Windows: no console
// window of its own, and the root of a process group.
const (
	CreateNewProcessGroup = 0x00000200
	CreateNoWindow        = 0x08000000
)

// HideWindow makes cmd start without a console window.
func HideWindow(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= CreateNoWindow
}

// StartInJob creates a Job, starts cmd and puts it in the Job. It takes no
// lock, so it is safe while cmd's Cancel runs. The command is assigned just
// after it starts, so a child it spawns in that instant could escape; one
// that only spawns once running is covered. On error nothing is left running.
func StartInJob(cmd *exec.Cmd) (*Job, error) {
	j, err := NewJob()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = j.Close()
		return nil, err
	}
	if err := j.Assign(cmd.Process); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = j.Close()
		return nil, err
	}
	return j, nil
}

// Job is a Windows Job Object that ends every process in it when it is
// terminated or closed. A process assigned to it keeps its descendants in it,
// so the whole process tree can be ended from the outside.
type Job struct {
	mu     sync.Mutex
	handle windows.Handle // 0 once closed
}

// NewJob creates a Job that kills its processes when its last handle closes
// (JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE), so a crashed parent leaves nothing
// behind.
func NewJob() (*Job, error) {
	h, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, fmt.Errorf("membuat job object: %w", err)
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
			LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
		},
	}
	if _, err := windows.SetInformationJobObject(h, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		_ = windows.CloseHandle(h)
		return nil, fmt.Errorf("mengatur job object: %w", err)
	}
	return &Job{handle: h}, nil
}

// Assign puts the process, by its pid, in the Job.
func (j *Job) Assign(p *os.Process) error {
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(p.Pid))
	if err != nil {
		return fmt.Errorf("membuka proses %d: %w", p.Pid, err)
	}
	defer windows.CloseHandle(h)
	return j.AssignHandle(h)
}

// AssignHandle puts the process behind h (which needs PROCESS_SET_QUOTA and
// PROCESS_TERMINATE) in the Job. The caller keeps ownership of h.
func (j *Job) AssignHandle(h windows.Handle) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.handle == 0 {
		return os.ErrClosed
	}
	if err := windows.AssignProcessToJobObject(j.handle, h); err != nil {
		return fmt.Errorf("memasukkan proses ke job object: %w", err)
	}
	return nil
}

// Terminate ends every process in the Job at once. The Job stays usable.
func (j *Job) Terminate() {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.handle != 0 {
		_ = windows.TerminateJobObject(j.handle, 1)
	}
}

// Close ends every process still in the Job and releases it.
func (j *Job) Close() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.handle == 0 {
		return nil
	}
	_ = windows.TerminateJobObject(j.handle, 1)
	err := windows.CloseHandle(j.handle)
	j.handle = 0
	return err
}

// basicAccounting is JOBOBJECT_BASIC_ACCOUNTING_INFORMATION, which
// golang.org/x/sys/windows does not define.
type basicAccounting struct {
	TotalUserTime             int64
	TotalKernelTime           int64
	ThisPeriodTotalUserTime   int64
	ThisPeriodTotalKernelTime int64
	TotalPageFaultCount       uint32
	TotalProcesses            uint32
	ActiveProcesses           uint32
	TotalTerminatedProcesses  uint32
}

// active is the number of processes still in the Job.
func (j *Job) active() (uint32, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.handle == 0 {
		return 0, os.ErrClosed
	}
	var info basicAccounting
	if err := windows.QueryInformationJobObject(j.handle, windows.JobObjectBasicAccountingInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil); err != nil {
		return 0, err
	}
	return info.ActiveProcesses, nil
}
