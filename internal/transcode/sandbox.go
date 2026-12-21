package transcode

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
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
type sandbox struct {
	user *SandboxUser
	tmp  string // where tool output is captured; "" means os.TempDir()
}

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
	ctx, cancel := context.WithTimeoutCause(ctx, timeout, errToolTimeout)
	defer cancel()
	// Output goes to files, not pipes: Wait then returns when the tool exits, even if something it forked
	// still holds the descriptors (that straggler is killed with the group right after).
	stdout, err := os.CreateTemp(s.tmp, "sandbox-out-")
	if err != nil {
		return nil, err
	}
	defer os.Remove(stdout.Name())
	defer stdout.Close()
	stderr, err := os.CreateTemp(s.tmp, "sandbox-err-")
	if err != nil {
		return nil, err
	}
	defer os.Remove(stderr.Name())
	defer stderr.Close()
	bin, argv := s.as(name, args...)
	cmd := exec.Command(bin, argv...)
	// nil would inherit the worker's environment, secrets included. VIPS_BLOCK_UNTRUSTED keeps vips off
	// the loaders it marks untrusted (ImageMagick, pdf, svg...), whatever a file claims to be.
	cmd.Env = []string{"VIPS_BLOCK_UNTRUSTED=1"}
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
		err = s.killUntilDone(cmd.Process.Pid, done)
	}
	// Stragglers of the group. Signal 0 tells whether the group still exists (EPERM: it does, as another
	// uid), so a recycled pid is not killed by mistake.
	if syscall.Kill(-cmd.Process.Pid, 0) != syscall.ESRCH {
		s.killGroup(cmd.Process.Pid)
	}
	if ctx.Err() != nil {
		return nil, fmt.Errorf("%s: %w", name, context.Cause(ctx))
	}
	if err != nil {
		msg, _ := readHead(stderr, 4<<10)
		err = fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(string(msg)))
		var ee *exec.ExitError
		// 126/127 and a "setpriv:" message are setpriv failing to become the sandbox user or to start the
		// tool; -1 is death by signal and 255 is ffmpeg's exit after one (see crashed). None of them is a
		// verdict on the file. Every other non-zero exit is: ffmpeg exits with its negative error codes,
		// e.g. 187 or 234.
		if errors.As(err, &ee) && ee.ExitCode() > 0 && ee.ExitCode() != 126 && ee.ExitCode() != 127 &&
			ee.ExitCode() != 255 && !strings.HasPrefix(string(msg), "setpriv:") {
			return nil, &toolError{err}
		}
		return nil, err
	}
	return readHead(stdout, maxToolStdout)
}

// killUntilDone kills the group until the tool is reaped; a single failed kill must not leave run waiting.
func (s sandbox) killUntilDone(pgid int, done <-chan error) error {
	for {
		s.killGroup(pgid)
		select {
		case err := <-done:
			return err
		case <-time.After(time.Second):
		}
	}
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
		err = fmt.Errorf("%w: larger than %d bytes", errOutput, max)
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

var (
	// errToolTimeout is a tool overrunning its own time limit (not the caller's cancellation).
	errToolTimeout = errors.New("tool time limit exceeded")
	// errOutput is tool output the worker will not read: not a plain file of the tool's, or too large.
	errOutput = errors.New("unacceptable tool output")
)

// verdict reports whether a job's error is a verdict on its file, which fails the job: the tool refused
// it, overran the job's time limit (contract: 3 hours, then failed), or produced output that is not what
// the worker accepts. Any other error is the machine, the storage or the database failing.
func verdict(err error) bool {
	return refused(err) || errors.Is(err, errToolTimeout) || errors.Is(err, errPlaylist) || errors.Is(err, errOutput)
}

// crashed reports whether a tool died by a signal (exit 255 is ffmpeg's way of reporting one): a crash on
// this file, or the machine (the OOM killer). The job is retried, but the start counts, so a file that
// crashes the tool fails after maxStarts.
func crashed(err error) bool {
	var ee *exec.ExitError
	return errors.As(err, &ee) && (ee.ExitCode() == -1 || ee.ExitCode() == 255)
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
	return s.checkRoundTrip(ctx)
}

// checkRoundTrip does what every job does, in s.tmp (the data disk): give a file and a directory, have the
// sandbox read the one and write into the other, take both back and read the output. A parent directory
// the sandbox cannot traverse, or a umask that makes outputs unreadable, fails here instead of failing
// every video as "format not supported".
func (s sandbox) checkRoundTrip(ctx context.Context) error {
	dir, err := os.MkdirTemp(s.tmp, "selfcheck-")
	if err != nil {
		return err
	}
	defer s.removeTree(dir)
	if err := os.Chmod(dir, 0o711); err != nil { // like the data directories: traversable, not listable
		return err
	}
	in := filepath.Join(dir, "in")
	if err := os.WriteFile(in, []byte("ok"), 0o600); err != nil {
		return err
	}
	out := filepath.Join(dir, "out")
	if err := os.Mkdir(out, 0o700); err != nil {
		return err
	}
	if err := s.giveFile(in); err != nil {
		return err
	}
	if err := s.giveDir(out); err != nil {
		return err
	}
	// dd creates its output 0666 &^ umask, as ffmpeg and vips do (cp would copy the 0640 of the input).
	_, err = s.run(ctx, probeTimeout, "dd", "if="+in, "of="+filepath.Join(out, "copy"), "status=none")
	if terr := s.takeDir(out); err == nil {
		err = terr
	}
	if err != nil {
		return fmt.Errorf("sandbox self-check: round trip: %w", err)
	}
	root, err := os.OpenRoot(out)
	if err != nil {
		return err
	}
	defer root.Close()
	f, err := s.openOutput(root, "copy")
	if err != nil {
		return fmt.Errorf("sandbox self-check: round trip: %w", err)
	}
	return f.Close()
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
// With a sandbox user the file must also be the tool's own and have a single link, so a hard link to one
// of the worker's files (e.g. another job's original) is refused too.
func (s sandbox) openOutput(root *os.Root, name string) (*os.File, error) {
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errOutput, err)
	}
	fi, err := f.Stat()
	ok := err == nil && fi.Mode().IsRegular()
	if st, isUnix := fi.Sys().(*syscall.Stat_t); ok && s.user != nil {
		ok = isUnix && int(st.Uid) == s.user.UID && st.Nlink == 1
	}
	if !ok {
		f.Close()
		return nil, fmt.Errorf("%w: %s is not a plain file written by the tool", errOutput, name)
	}
	return f, nil
}

// removeTree deletes a job directory. A compromised tool may have left sandbox-owned subdirectories the
// worker cannot enter, so each entry is taken back (chown, and 0700 for directories) before it is read.
// WalkDir visits a directory before listing it, and once a directory is the worker's (0700) the sandbox
// user can no longer swap its entries, so the walk never follows a planted symlink.
func (s sandbox) removeTree(dir string) error {
	if s.user != nil {
		uid, gid := os.Getuid(), os.Getgid()
		filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if os.Lchown(p, uid, gid) == nil && d.IsDir() {
				os.Chmod(p, 0o700)
			}
			return nil
		})
	}
	return os.RemoveAll(dir)
}
