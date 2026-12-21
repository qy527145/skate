package kernelhost

import (
	"os/exec"
	"sync"
)

const maxCapturedOutput = 64 * 1024

// lockedBuffer keeps only the tail of the process output so a long-running
// helper's kernel logs cannot grow the UI process's memory.
type lockedBuffer struct {
	mu sync.Mutex
	b  []byte
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.b = append(b.b, p...)
	if len(b.b) > maxCapturedOutput {
		b.b = append([]byte(nil), b.b[len(b.b)-maxCapturedOutput:]...)
	}
	return len(p), nil
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.b)
}

// Process is a launched kernel helper (or the elevated launcher wrapping it).
type Process struct {
	cmd  *exec.Cmd
	out  *lockedBuffer
	done chan struct{}
	// pid, kill and wait are set for processes that are not os/exec children
	// (e.g. ShellExecute-launched elevated helpers or service-backed helpers).
	pid  int
	kill func()

	mu  sync.Mutex
	err error
}

func startProcess(cmd *exec.Cmd) (*Process, error) {
	out := &lockedBuffer{}
	cmd.Stdout = out
	cmd.Stderr = out
	p := &Process{cmd: cmd, out: out, done: make(chan struct{})}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go func() {
		err := cmd.Wait()
		p.mu.Lock()
		p.err = err
		p.mu.Unlock()
		close(p.done)
	}()
	return p, nil
}

// newManagedProcess wraps an externally launched process given its pid, an
// optional kill function and a wait function that returns when it has exited.
func newManagedProcess(pid int, kill func(), wait func() error) *Process {
	p := &Process{out: &lockedBuffer{}, pid: pid, kill: kill, done: make(chan struct{})}
	go func() {
		err := wait()
		p.mu.Lock()
		p.err = err
		p.mu.Unlock()
		close(p.done)
	}()
	return p
}

// StartDirect starts a helper executable directly, without elevation.
func StartDirect(exePath string, args ...string) (*Process, error) {
	return startProcess(exec.Command(exePath, args...))
}

// StartWithEnv starts an executable with an explicit environment (used by
// tests to re-exec the test binary as a helper process).
func StartWithEnv(exePath string, args, env []string) (*Process, error) {
	cmd := exec.Command(exePath, args...)
	cmd.Env = env
	return startProcess(cmd)
}

// Done is closed when the process exits.
func (p *Process) Done() <-chan struct{} { return p.done }

// Exited reports whether the process has exited.
func (p *Process) Exited() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// Wait blocks until the process exits and returns its wait error.
func (p *Process) Wait() error {
	<-p.done
	return p.Err()
}

// Err returns the wait error after the process has exited.
func (p *Process) Err() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.err
}

// Output returns the captured stdout/stderr of the launcher process.
func (p *Process) Output() string { return p.out.String() }

// PID returns the launcher process id, or 0 if it was not started.
func (p *Process) PID() int {
	if p == nil {
		return 0
	}
	if p.cmd != nil && p.cmd.Process != nil {
		return p.cmd.Process.Pid
	}
	return p.pid
}

// Kill terminates the launcher process.
func (p *Process) Kill() {
	if p == nil {
		return
	}
	if p.kill != nil {
		p.kill()
		return
	}
	if p.cmd != nil && p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
}
