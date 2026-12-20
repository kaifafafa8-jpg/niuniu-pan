package transcode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Limits from the contract ("转码机安全" 4).
const (
	maxDuration  = 4 * time.Hour
	jobTimeout   = 3 * time.Hour
	probeTimeout = time.Minute
	maxPixels    = 50_000_000
	avatarSide   = 512 // avatars are shown small; a full-size original would cost every feed page
)

// errMediaType and errMediaInvalid become 415 and 422 at the tus entry.
var (
	errMediaType    = errors.New("format not in whitelist")
	errMediaInvalid = errors.New("media cannot be processed")
)

// SandboxUser is the low-privilege account media tools run as.
type SandboxUser struct{ UID, GID int }

// sandbox runs every ffmpeg, ffprobe and vips process: as the sandbox user when set (always in production),
// with an empty environment so no secret is inherited, in its own process group which is killed when the
// run ends, so nothing it forked outlives the job.
//
// The user switch goes through setpriv rather than SysProcAttr.Credential: the worker holds CAP_SETUID,
// CAP_SETGID and CAP_CHOWN as ambient capabilities, and ambient capabilities survive a setuid between two
// non-root users and the exec, so a plain Credential would hand them to ffmpeg. setpriv clears the ambient
// and inheritable sets and sets no_new_privs before it execs the tool; checkSandbox verifies the result.
type sandbox struct{ user *SandboxUser }

func (s sandbox) run(ctx context.Context, timeout time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if s.user != nil {
		args = append([]string{"--reuid=" + strconv.Itoa(s.user.UID), "--regid=" + strconv.Itoa(s.user.GID),
			"--clear-groups", "--inh-caps=-all", "--ambient-caps=-all", "--no-new-privs", "--", name}, args...)
		name = "setpriv"
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = []string{} // nil would inherit the worker's environment, secrets included
	cmd.Dir = "/"
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 10 * time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &limitedBuffer{max: 4 << 10, buf: &stderr}
	err := cmd.Run()
	if cmd.Process != nil {
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // stragglers of the group; ESRCH when none
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%s: %w", name, ctx.Err())
		}
		return nil, &toolError{fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(stderr.String()))}
	}
	return stdout.Bytes(), nil
}

// toolError is a tool that ran and refused the input (non-zero exit), as opposed to a timeout, a
// cancellation or a tool that could not start; only the former says anything about the file.
type toolError struct{ err error }

func (e *toolError) Error() string { return e.err.Error() }
func (e *toolError) Unwrap() error { return e.err }

func refused(err error) bool {
	var te *toolError
	var ee *exec.ExitError
	return errors.As(err, &te) && errors.As(err, &ee)
}

// checkSandbox runs a process the way media tools run and refuses to start the worker unless it really
// is the sandbox user with no capabilities at all.
func (s sandbox) checkSandbox(ctx context.Context) error {
	out, err := s.run(ctx, probeTimeout, "cat", "/proc/self/status")
	if err != nil {
		return err
	}
	return checkStatus(string(out), s.user.UID)
}

func checkStatus(status string, uid int) error {
	want := map[string]string{"CapInh:": "0000000000000000", "CapPrm:": "0000000000000000",
		"CapEff:": "0000000000000000", "CapAmb:": "0000000000000000"}
	u := strconv.Itoa(uid)
	seen := 0
	for _, line := range strings.Split(status, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		if v, ok := want[f[0]]; ok {
			if f[1] != v {
				return fmt.Errorf("sandbox process has %s %s", f[0], f[1])
			}
			seen++
		}
		if f[0] == "Uid:" {
			if len(f) != 5 || f[1] != u || f[2] != u || f[3] != u || f[4] != u {
				return fmt.Errorf("sandbox process runs as %s", line)
			}
			seen++
		}
	}
	if seen != 5 {
		return errors.New("sandbox self-check: unexpected /proc/self/status")
	}
	return nil
}

// give hands a file or directory to the sandbox user, and take hands a tree back to the worker. Without
// a sandbox user (tests) both are no-ops.
func (s sandbox) give(path string) error {
	if s.user == nil {
		return nil
	}
	return os.Lchown(path, s.user.UID, s.user.GID)
}

// take relies on WalkDir visiting a directory before listing it: the chown back comes first, so the
// worker can then read the directory the sandbox user owned.
func (s sandbox) take(dir string) error {
	if s.user == nil {
		return nil
	}
	uid, gid := os.Getuid(), os.Getgid()
	return filepath.WalkDir(dir, func(p string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return os.Lchown(p, uid, gid)
	})
}

// openOutput opens a file a sandboxed tool wrote. The tool may be compromised, so a symlink (e.g. to
// /proc/self/environ of the worker) or anything else that is not a plain file is refused.
func openOutput(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		f.Close()
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	return f, nil
}

type limitedBuffer struct {
	max int
	buf *bytes.Buffer
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if room := l.max - l.buf.Len(); room > 0 {
		l.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

// videoFormats are ffprobe's names for the whitelisted containers mp4, mov, mkv and webm.
var videoFormats = map[string]bool{"mov,mp4,m4a,3gp,3g2,mj2": true, "matroska,webm": true}

// probeVideo checks the container whitelist (415) and that there is a video stream of a sane duration (422).
func (s sandbox) probeVideo(ctx context.Context, path string) error {
	out, err := s.run(ctx, probeTimeout, "ffprobe", "-v", "error", "-protocol_whitelist", "file",
		"-show_entries", "format=format_name,duration:stream=codec_type", "-of", "json", path)
	if refused(err) {
		return fmt.Errorf("%w: %v", errMediaType, err) // ffprobe cannot read it at all: not a whitelisted format
	}
	if err != nil {
		return err
	}
	return checkProbe(out)
}

func checkProbe(out []byte) error {
	var p struct {
		Format struct {
			FormatName string `json:"format_name"`
			Duration   string `json:"duration"`
		} `json:"format"`
		Streams []struct {
			CodecType string `json:"codec_type"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &p); err != nil || !videoFormats[p.Format.FormatName] {
		return errMediaType
	}
	hasVideo := false
	for _, st := range p.Streams {
		hasVideo = hasVideo || st.CodecType == "video"
	}
	d, err := strconv.ParseFloat(p.Format.Duration, 64)
	if !hasVideo || err != nil || !(d > 0) || d > maxDuration.Seconds() {
		return errMediaInvalid
	}
	return nil
}

// transcodeHLS encodes in to AES-128 HLS in dir: index.m3u8 plus 0.ts, 1.ts, ... encrypted with key.
// HLS parameters await spike T9; what is fixed by the contract: H.264 + AAC, one rendition, a keyframe
// every 2s so segments are equal, MEDIA-SEQUENCE 0, and the IV of segment n equal to n. ffmpeg only
// derives the IV from the sequence number per segment with periodic_rekey (without it every segment
// gets IV 0, which a player deriving IVs cannot decrypt); validatePlaylist checks the result.
func (s sandbox) transcodeHLS(ctx context.Context, in, dir string, key []byte) error {
	keyFile, keyInfo := filepath.Join(dir, "enc.key"), filepath.Join(dir, "keyinfo")
	// The key URI is a placeholder: the API rewrites every #EXT-X-KEY line when it serves the playlist.
	if err := os.WriteFile(keyFile, key, 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(keyInfo, []byte("key\n"+keyFile+"\n"), 0o600); err != nil {
		return err
	}
	// The directory goes last: once it belongs to the sandbox user (mode 0700) the worker cannot reach into it.
	for _, p := range []string{keyFile, keyInfo, dir} {
		if err := s.give(p); err != nil {
			return err
		}
	}
	_, err := s.run(ctx, jobTimeout, "ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error",
		"-protocol_whitelist", "file,crypto", "-i", in,
		"-map", "0:v:0", "-map", "0:a:0?", "-sn", "-dn",
		"-vf", "scale=w='if(gte(iw,ih),-2,trunc(min(1080,iw)/2)*2)':h='if(gte(iw,ih),trunc(min(1080,ih)/2)*2,-2)'",
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-maxrate", "5M", "-bufsize", "10M",
		"-pix_fmt", "yuv420p", "-force_key_frames", "expr:gte(t,n_forced*2)",
		"-c:a", "aac", "-b:a", "128k", "-ac", "2",
		"-f", "hls", "-hls_time", "2", "-hls_playlist_type", "vod", "-hls_list_size", "0",
		"-hls_segment_type", "mpegts", "-hls_flags", "periodic_rekey", "-start_number", "0",
		"-hls_key_info_file", keyInfo, "-hls_segment_filename", filepath.Join(dir, "%d.ts"),
		filepath.Join(dir, "index.m3u8"))
	if terr := s.take(dir); err == nil {
		err = terr
	}
	os.Remove(keyFile) // the plaintext key must not outlive the job; the sealed copy goes to the database
	return err
}

var errPlaylist = errors.New("unexpected ffmpeg playlist")

// validatePlaylist checks ffmpeg's playlist against what the API's rewrite assumes (see rewritePlaylist in
// internal/drive): one #EXTINF before each segment, segment n named n.ts and preceded by an AES-128 key
// line with IV n (so nothing is ever stored unencrypted), and no #EXT-X-MAP (MPEG-TS only). It returns the
// segment count and the total duration in whole seconds.
func validatePlaylist(pl string) (int, uint32, error) {
	n, haveInf, haveKey := 0, false, false
	var total float64
	for _, line := range strings.Split(pl, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "":
		case strings.HasPrefix(line, "#EXT-X-MAP"):
			return 0, 0, errPlaylist
		case strings.HasPrefix(line, "#EXT-X-KEY:"):
			if !strings.HasPrefix(line, "#EXT-X-KEY:METHOD=AES-128,") || !strings.HasSuffix(line, fmt.Sprintf(",IV=0x%032x", n)) {
				return 0, 0, errPlaylist
			}
			haveKey = true
		case strings.HasPrefix(line, "#EXTINF:"):
			d, err := strconv.ParseFloat(strings.SplitN(line[len("#EXTINF:"):], ",", 2)[0], 64)
			if err != nil || !(d > 0) || math.IsInf(d, 0) || haveInf {
				return 0, 0, errPlaylist
			}
			total += d
			haveInf = true
		case strings.HasPrefix(line, "#"):
		default:
			if !haveInf || !haveKey || line != strconv.Itoa(n)+".ts" {
				return 0, 0, errPlaylist
			}
			n++
			haveInf, haveKey = false, false
		}
	}
	if n == 0 || haveInf {
		return 0, 0, errPlaylist
	}
	return n, uint32(math.Round(total)), nil
}

// imageLoaders are vips's loaders for the whitelisted jpg, png, webp and heic.
var imageLoaders = map[string]bool{"jpegload": true, "pngload": true, "webpload": true, "heifload": true}

// avatarWebp checks the image (415 / 422) and writes a webp of at most avatarSide pixels per side to out.
// out's directory must already belong to the sandbox user.
func (s sandbox) avatarWebp(ctx context.Context, in, out string) error {
	hdr, err := s.run(ctx, probeTimeout, "vipsheader", "-a", in)
	if refused(err) {
		return fmt.Errorf("%w: %v", errMediaType, err)
	}
	if err != nil {
		return err
	}
	fields := map[string]string{}
	for _, line := range strings.Split(string(hdr), "\n") {
		if k, v, ok := strings.Cut(line, ": "); ok {
			fields[k] = strings.TrimSpace(v)
		}
	}
	if !imageLoaders[fields["vips-loader"]] {
		return errMediaType
	}
	w, err1 := strconv.Atoi(fields["width"])
	h, err2 := strconv.Atoi(fields["height"])
	if err1 != nil || err2 != nil || w <= 0 || h <= 0 || w*h > maxPixels {
		return errMediaInvalid
	}
	_, err = s.run(ctx, probeTimeout, "vips", "thumbnail", in, out+"[Q=85,strip]", strconv.Itoa(avatarSide), "--size", "down")
	if refused(err) {
		return fmt.Errorf("%w: %v", errMediaInvalid, err)
	}
	return err
}
