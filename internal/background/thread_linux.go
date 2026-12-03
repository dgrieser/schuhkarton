package background

import (
	"runtime"

	"golang.org/x/sys/unix"
)

// LowerThread runs only at entry to a dedicated background goroutine.
// Linux priorities belong to threads. Leave it locked until the goroutine
// exits, so the runtime retires the thread instead of serving HTTP on it.
func LowerThread() {
	runtime.LockOSThread()
	unix.Setpriority(unix.PRIO_PROCESS, 0, 10)
	// ioprio_set(IOPRIO_WHO_PROCESS, current thread, IOPRIO_CLASS_IDLE).
	unix.Syscall(unix.SYS_IOPRIO_SET, 1, 0, 3<<13)
}
