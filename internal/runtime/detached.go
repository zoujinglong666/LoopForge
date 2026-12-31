package runtime

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// DetachedStart describes a command launched in its own session so it keeps
// running when the worker process exits. The wrapper script redirects output
// into the job directory and writes the exit code to a status file.
type DetachedStart struct {
	PID        int
	PGID       int
	LogPath    string
	StatusPath string
	ScriptPath string
}

type detachedCommandBuilder interface {
	detachedCommand(command CommandSpec) (*exec.Cmd, error)
}

func (s *localSandbox) detachedCommand(command CommandSpec) (*exec.Cmd, error) {
	if command.NetworkIsolated {
		return nil, fmt.Errorf("%w: 网络隔离命令执行需要非特权 Docker 沙箱", errProcessNotStarted)
	}
	command, err := sandboxCommandEnvironment(context.Background(), command, s.environment)
	if err != nil {
		return nil, err
	}
	command = prepareNativeOpenCodeCommand(context.Background(), nil, s.workspace, command, s.environment)
	return s.command(context.Background(), command, controlledBaseEnvironment(os.Environ()))
}

func (s *processSandbox) detachedCommand(command CommandSpec) (*exec.Cmd, error) {
	if command.NetworkIsolated {
		return nil, fmt.Errorf("%w: 网络隔离命令执行需要非特权 Docker 沙箱", errProcessNotStarted)
	}
	command, err := sandboxCommandEnvironment(context.Background(), command, s.profile.Environment)
	if err != nil {
		return nil, err
	}
	command = prepareNativeOpenCodeCommand(context.Background(), s, s.workspace, command, s.profile.Environment)
	return s.command(context.Background(), command, controlledBaseEnvironment(os.Environ()))
}

// StartDetached launches command outside the caller's context and process
// lifetime. Only plain commands (no credential bindings or private HOME) are
// accepted; callers fall back to a synchronous Exec otherwise.
func StartDetached(ctx context.Context, sb Sandbox, command CommandSpec, dir string) (DetachedStart, error) {
	if sb == nil {
		return DetachedStart{}, fmt.Errorf("detached command: no sandbox")
	}
	if len(command.CredentialBindings) > 0 || command.PrivateHome || command.NetworkIsolated || command.runnerLogin != nil {
		return DetachedStart{}, fmt.Errorf("%w: command requires sandbox credential bindings", ErrDetachedUnsupported)
	}
	starter, ok := sb.(interface {
		StartDetached(context.Context, CommandSpec, string) (DetachedStart, error)
	})
	if !ok {
		return DetachedStart{}, ErrDetachedUnsupported
	}
	return starter.StartDetached(ctx, command, dir)
}

var ErrDetachedUnsupported = fmt.Errorf("detached execution is not supported by this sandbox")

func (s *managedSandbox) StartDetached(ctx context.Context, command CommandSpec, dir string) (DetachedStart, error) {
	select {
	case s.slots <- struct{}{}:
	case <-ctx.Done():
		return DetachedStart{}, ctx.Err()
	}
	defer func() { <-s.slots }()
	builder, ok := s.Sandbox.(detachedCommandBuilder)
	if !ok {
		return DetachedStart{}, ErrDetachedUnsupported
	}
	cmd, err := builder.detachedCommand(command)
	if err != nil {
		return DetachedStart{}, err
	}
	return startDetachedCmd(cmd, dir)
}

func startDetachedCmd(cmd *exec.Cmd, dir string) (DetachedStart, error) {
	if dir == "" {
		return DetachedStart{}, fmt.Errorf("detached command: empty job directory")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return DetachedStart{}, err
	}
	logPath := filepath.Join(dir, "output.log")
	statusPath := filepath.Join(dir, "status")
	tmpStatus := statusPath + ".tmp"
	scriptPath := filepath.Join(dir, "run.sh")
	parts := make([]string, 0, len(cmd.Args))
	parts = append(parts, shellSingleQuote(cmd.Path))
	for _, arg := range cmd.Args[1:] {
		parts = append(parts, shellSingleQuote(arg))
	}
	script := "#!/bin/sh\n" +
		strings.Join(parts, " ") + " > " + shellSingleQuote(logPath) + " 2>&1\n" +
		"code=$?\n" +
		"printf '%s\\n' \"$code\" > " + shellSingleQuote(tmpStatus) + "\n" +
		"mv " + shellSingleQuote(tmpStatus) + " " + shellSingleQuote(statusPath) + "\n"
	if err := os.WriteFile(scriptPath, []byte(script), 0o700); err != nil {
		return DetachedStart{}, err
	}
	wrapper := exec.Command("/bin/sh", scriptPath)
	wrapper.Dir = cmd.Dir
	wrapper.Env = cmd.Env
	wrapper.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := wrapper.Start(); err != nil {
		return DetachedStart{}, err
	}
	pid := wrapper.Process.Pid
	go func() { _ = wrapper.Wait() }()
	return DetachedStart{PID: pid, PGID: pid, LogPath: logPath, StatusPath: statusPath, ScriptPath: scriptPath}, nil
}

// DetachedProcessAlive reports whether the detached wrapper is still running.
// On Linux the wrapper's command line is checked against the job script so a
// recycled PID after a host reboot is not mistaken for the build.
func DetachedProcessAlive(pid, pgid int, marker string) bool {
	if pid <= 0 && pgid <= 0 {
		return false
	}
	if marker != "" {
		if raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid)); err == nil {
			if !strings.Contains(string(raw), marker) {
				return false
			}
			return syscall.Kill(pid, 0) == nil
		} else if !os.IsNotExist(err) {
			return false
		}
	}
	if pid > 0 && syscall.Kill(pid, 0) == nil {
		return true
	}
	if pgid > 0 && syscall.Kill(-pgid, 0) == nil {
		return true
	}
	return false
}

// KillDetached stops a detached wrapper and its whole process group.
func KillDetached(pid, pgid int) {
	if pgid > 0 {
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
	}
	if pid > 0 {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
}

// DetachedExitCode reads the exit code written by the wrapper, if present.
func DetachedExitCode(statusPath string) (int, bool) {
	raw, err := os.ReadFile(statusPath)
	if err != nil {
		return 0, false
	}
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return 0, false
	}
	code, err := strconv.Atoi(text)
	if err != nil {
		return 0, false
	}
	return code, true
}
