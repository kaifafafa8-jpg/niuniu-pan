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

// sandbox runs every ffmpeg, ffprobe and vips process: as a separate low-privilege user when cred is set
// (always in production), with an empty environment so no secret is inherited, in its own process group
// so a timeout kills everything it started.
type sandbox struct{ cred *syscall.Credential }

func (s sandbox) run(ctx context.Context, timeout time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = []string{} // nil would inherit the worker's environment, secrets included
	cmd.Dir = "/"
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: s.cred, Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 10 * time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &limitedBuffer{max: 4 << 10, buf: &stderr}
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

// give hands a file or directory to the sandbox user, and take hands a tree back to the worker. Without
// a sandbox user (tests) both are no-ops.
func (s sandbox) give(path string) error {
	if s.cred == nil {
		return nil
	}
	return os.Lchown(path, int(s.cred.Uid), int(s.cred.Gid))
}

func (s sandbox) take(dir string) error {
	if s.cred == nil {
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
	if err != nil {
		return fmt.Errorf("%w: %v", errMediaType, err) // ffprobe cannot read it at all: not a whitelisted format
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
	for _, p := range []string{dir, keyFile, keyInfo} {
		if err := s.give(p); err != nil {
			return err
		}
	}
	_, err := s.run(ctx, jobTimeout, "ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error",
		"-protocol_whitelist", "file,crypto", "-i", in,
		"-map", "0:v:0", "-map", "0:a:0?", "-sn", "-dn",
		"-vf", "scale=w='if(gte(iw,ih),-2,min(1080,iw))':h='if(gte(iw,ih),min(1080,ih),-2)'",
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
// internal/drive): one #EXTINF before each segment, segment n named n.ts, any IV equal to n, and no
// #EXT-X-MAP (MPEG-TS only). It returns the segment count and the total duration in whole seconds.
func validatePlaylist(pl string) (int, uint32, error) {
	n, haveInf := 0, false
	var total float64
	for _, line := range strings.Split(pl, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "":
		case strings.HasPrefix(line, "#EXT-X-MAP"):
			return 0, 0, errPlaylist
		case strings.HasPrefix(line, "#EXT-X-KEY:"):
			if !strings.HasSuffix(line, fmt.Sprintf(",IV=0x%032x", n)) {
				return 0, 0, errPlaylist
			}
		case strings.HasPrefix(line, "#EXTINF:"):
			d, err := strconv.ParseFloat(strings.SplitN(line[len("#EXTINF:"):], ",", 2)[0], 64)
			if err != nil || !(d > 0) || math.IsInf(d, 0) || haveInf {
				return 0, 0, errPlaylist
			}
			total += d
			haveInf = true
		case strings.HasPrefix(line, "#"):
		default:
			if !haveInf || line != strconv.Itoa(n)+".ts" {
				return 0, 0, errPlaylist
			}
			n++
			haveInf = false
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
	hdr, err := s.run(ctx, probeTimeout, "vipsheader", "-f", "vips-loader", in)
	if err != nil || !imageLoaders[strings.TrimSpace(string(hdr))] {
		return errMediaType
	}
	var px [2]int
	for i, f := range []string{"width", "height"} {
		v, err := s.run(ctx, probeTimeout, "vipsheader", "-f", f, in)
		if err != nil {
			return errMediaInvalid
		}
		if px[i], err = strconv.Atoi(strings.TrimSpace(string(v))); err != nil {
			return errMediaInvalid
		}
	}
	if px[0] <= 0 || px[1] <= 0 || px[0]*px[1] > maxPixels {
		return errMediaInvalid
	}
	if _, err := s.run(ctx, probeTimeout, "vips", "thumbnail", in, out+"[Q=85,strip]", strconv.Itoa(avatarSide),
		"--size", "down"); err != nil {
		return fmt.Errorf("%w: %v", errMediaInvalid, err)
	}
	return nil
}
