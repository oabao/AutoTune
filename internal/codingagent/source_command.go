package codingagent

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// The generator can launch tools of its own. Apply write restrictions to the
// process tree before invoking the CLI, including in container worktree layouts.
func isolatedSourceCommand(ctx context.Context, workDir, bin string, args []string) (*exec.Cmd, func(), error) {
	root, err := filepath.EvalSymlinks(workDir)
	if err != nil {
		return nil, nil, err
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return nil, nil, err
	}
	scratch, err := os.MkdirTemp("", "rsi-generator-")
	if err != nil {
		return nil, nil, err
	}
	cleanupDir := scratch
	cleanup := func() { _ = os.RemoveAll(cleanupDir) }
	scratch, err = filepath.EvalSymlinks(scratch)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	var wrapper string
	var policy []string
	switch runtime.GOOS {
	case "linux":
		wrapper = "bwrap"
		policy = []string{"--die-with-parent", "--unshare-pid", "--unshare-ipc", "--new-session",
			"--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc",
			"--bind", root, root, "--bind", scratch, scratch, "--chdir", root, "--"}
	case "darwin":
		wrapper = "/usr/bin/sandbox-exec"
		const profile = "(version 1)(allow default)(deny file-write*)(allow file-write* (subpath (param \"WORKTREE\")) (subpath (param \"SCRATCH\")) (literal \"/dev/null\"))"
		policy = []string{"-D", "WORKTREE=" + root, "-D", "SCRATCH=" + scratch, "-p", profile}
	default:
		cleanup()
		return nil, nil, fmt.Errorf("no source write isolation on %s", runtime.GOOS)
	}
	path, err := exec.LookPath(wrapper)
	if err != nil {
		cleanup()
		return nil, nil, fmt.Errorf("source write isolation unavailable: %w", err)
	}
	exe, err := exec.LookPath(bin)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	cmd := exec.CommandContext(ctx, path, append(append(policy, exe), args...)...)
	cmd.Env = append(os.Environ(), "HOME="+scratch, "TMPDIR="+scratch, "XDG_CACHE_HOME="+scratch)
	return cmd, cleanup, nil
}
