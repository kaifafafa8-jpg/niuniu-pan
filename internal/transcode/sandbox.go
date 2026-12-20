package transcode

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// SandboxUser is the low-privilege account media tools run as.
type SandboxUser struct{ UID, GID int }

// sandbox runs every ffmpeg, ffprobe and vips process: as the sandbox user when set (always in production),
// with an empty environment so no secret is inherited, in its own process group, which is killed when
// the run ends or times out.
//
// The user switch goes through setpriv rather than SysProcAttr.Credential: the worker holds CAP_SETUID,
// CAP_SETGID and CAP_CHOWN as ambient capabilities, and ambient capabilities survive a setuid between two
// non-root users and the exec, so a plain Credential would hand them to ffmpeg. setpriv clears the ambient
// and inheritable sets and sets no_new_privs before it execs the tool. The worker cannot signal another
// uid (it has no CAP_KILL), so the group is killed by a kill run as the sandbox user. checkSandbox proves
// all of it at startup.
//
// Known limit: one sandbox uid serves every job, so a compromised tool that escapes its process group
// (setsid) is not killed, and could read the other running job's input. Per-job uids would close that.
type sandbox struct{ user *SandboxUser }

// as prefixes a command with the setpriv call that becomes the sandbox user.
func (s sandbox) as(name string, args ...string) (string, []string) {
	if s.user == nil {
		return name, args
	}
	return "setpriv", append([]string{"--reuid=" + strconv.Itoa(s.user.UID), "--regid=" + strconv.Itoa(s.user.GID),
		"--clear-groups", "--inh-caps=-all", "--ambient-caps=-all", "--no-new-privs", "--", name}, args...)
}

const maxToolStdout = 1 << 20

func (s sandbox) run(ctx context.Context, timeout time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// Output goes to files, not pipes: Wait then returns when the tool exits, even if something it forked
	// still holds the descriptors (that straggler is killed with the group right after).
	stdout, err := os.CreateTemp("", "sandbox-out-")
	if err != nil {
		return nil, err
	}
	defer os.Remove(stdout.Name())
	defer stdout.Close()
	stderr, err := os.CreateTemp("", "sandbox-err-")
	if err != nil {
		return nil, err
	}
	defer os.Remove(stderr.Name())
	defer stderr.Close()
	bin, argv := s.as(name, args...)
	cmd := exec.Command(bin, argv...)
	cmd.Env = []string{} // nil would inherit the worker's environment, secrets included
	cmd.Dir = "/"
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err = <-done:
	case <-ctx.Done():
		s.killGroup(cmd.Process.Pid)
		err = <-done
	}
	s.killGroup(cmd.Process.Pid)
	if ctx.Err() != nil {
		return nil, fmt.Errorf("%s: %w", name, ctx.Err())
	}
	if err != nil {
		msg, _ := readHead(stderr, 4<<10)
		err = fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(string(msg)))
		var ee *exec.ExitError
		// 127 is setpriv (or the shell) failing to start the tool: not a verdict on the file.
		if errors.As(err, &ee) && ee.ExitCode() != 127 && ee.ExitCode() != -1 {
			return nil, &toolError{err}
		}
		return nil, err
	}
	return readHead(stdout, maxToolStdout)
}

// killGroup kills the process group pgid. As the sandbox user it has to be done by that user.
func (s sandbox) killGroup(pgid int) {
	if s.user == nil {
		syscall.Kill(-pgid, syscall.SIGKILL)
		return
	}
	bin, argv := s.as("kill", "-KILL", "--", "-"+strconv.Itoa(pgid))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, argv...)
	cmd.Env = []string{}
	cmd.Run() // exits 1 when the group is already gone
}

func readHead(f *os.File, max int64) ([]byte, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err == nil && int64(len(b)) > max {
		err = errors.New("tool output too large")
	}
	return b, err
}

// toolError is a tool that ran and refused its input (non-zero exit), as opposed to a timeout, a
// cancellation or a tool that could not start; only the former says anything about the file.
type toolError struct{ err error }

func (e *toolError) Error() string { return e.err.Error() }
func (e *toolError) Unwrap() error { return e.err }

func refused(err error) bool {
	var te *toolError
	return errors.As(err, &te)
}

// checkSandbox refuses to start the worker unless a sandboxed process is really the sandbox user with no
// groups, no capabilities and no_new_privs, every media tool starts there, and a sandboxed process that
// overruns its timeout is really killed.
func (s sandbox) checkSandbox(ctx context.Context) error {
	out, err := s.run(ctx, probeTimeout, "cat", "/proc/self/status")
	if err != nil {
		return err
	}
	if err := checkStatus(string(out), s.user.UID, s.user.GID); err != nil {
		return err
	}
	for _, tool := range [][]string{{"ffmpeg", "-version"}, {"ffprobe", "-version"}, {"vips", "--version"}, {"vipsheader", "--version"}} {
		if _, err := s.run(ctx, probeTimeout, tool[0], tool[1:]...); err != nil {
			return fmt.Errorf("sandbox self-check: %w", err)
		}
	}
	start := time.Now()
	s.run(ctx, 200*time.Millisecond, "sleep", "30")
	if time.Since(start) > 5*time.Second {
		return errors.New("sandbox self-check: a timed-out sandboxed process was not killed")
	}
	return nil
}

func checkStatus(status string, uid, gid int) error {
	zero := "0000000000000000"
	u, g := strconv.Itoa(uid), strconv.Itoa(gid)
	want := map[string]string{
		"Uid:": u + " " + u + " " + u + " " + u, "Gid:": g + " " + g + " " + g + " " + g, "Groups:": "",
		"NoNewPrivs:": "1", "CapInh:": zero, "CapPrm:": zero, "CapEff:": zero, "CapAmb:": zero,
	}
	seen := 0
	for _, line := range strings.Split(status, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if v, ok := want[f[0]]; ok {
			if got := strings.Join(f[1:], " "); got != v {
				return fmt.Errorf("sandbox self-check: %s %q, want %q", f[0], got, v)
			}
			seen++
		}
	}
	if seen != len(want) {
		return errors.New("sandbox self-check: unexpected /proc/self/status")
	}
	return nil
}

// giveFile lets the sandbox user read one of the worker's files (group sandbox, 0640): it can read the
// input but never change it. takeFile ends that.
func (s sandbox) giveFile(path string) error {
	if s.user == nil {
		return nil
	}
	if err := os.Lchown(path, -1, s.user.GID); err != nil {
		return err
	}
	return os.Chmod(path, 0o640)
}

func (s sandbox) takeFile(path string) error {
	if s.user == nil {
		return nil
	}
	return os.Chmod(path, 0o600)
}

// giveDir hands an empty job directory to the sandbox user to write its output into; takeDir takes it
// back before the worker reads anything, so a surviving tool process can no longer change it. Only the
// directory itself changes hands: what the tool wrote is read through an os.Root and never walked.
func (s sandbox) giveDir(dir string) error {
	if s.user == nil {
		return nil
	}
	return os.Lchown(dir, s.user.UID, s.user.GID)
}

func (s sandbox) takeDir(dir string) error {
	if s.user == nil {
		return nil
	}
	if err := os.Lchown(dir, os.Getuid(), os.Getgid()); err != nil {
		return err
	}
	return os.Chmod(dir, 0o700)
}

// openOutput opens a file a sandboxed tool wrote in root. The tool may be compromised, so a symlink (e.g.
// to the worker's /proc/self/environ), a FIFO or anything else that is not a plain file is refused, and
// the root keeps the name from leaving the job directory.
func openOutput(root *os.Root, name string) (*os.File, error) {
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		f.Close()
		return nil, fmt.Errorf("%s is not a regular file", name)
	}
	return f, nil
}
