package transcode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
)

// Limits from the contract ("转码机安全" 4).
const (
	maxDuration  = 4 * time.Hour
	jobTimeout   = 3 * time.Hour
	probeTimeout = time.Minute
	maxPixels    = 50_000_000
)

// A thumb is how "vips thumbnail" sizes one kind of image into a w x h box.
type thumb struct {
	w, h int
	fill bool // scale to fill the box, enlarging a small image, then centre-crop; otherwise only shrink to fit
}

var (
	// avatarThumb: avatars are shown small; a full-size original would cost every feed page.
	avatarThumb = thumb{w: 512, h: 512}
	// postImageThumb bounds post images: sharp on any phone screen, and a 50-megapixel original would
	// otherwise reach every feed reader at full size.
	postImageThumb = thumb{w: 2048, h: 2048}
	// postSmallThumb is what lists show: there an image is about 720 pixels high on a phone (contract
	// "小图为什么是 720 高"). The width only binds for panoramas.
	postSmallThumb = thumb{w: 2048, h: 720}
	// coverThumb is exactly the drive's 16:9 file card, so the KOL sees in the back office what users see.
	coverThumb = thumb{w: 960, h: 540, fill: true}
	// squareThumb is a folder's cover in the drive, and what stands for a picture in a folder of pictures.
	squareThumb = thumb{w: 540, h: 540, fill: true}
	// folderPictureThumb: these fill the width of a phone, one below the other, so a long one is bounded by its width. 16383
	// is as high as a webp can be.
	folderPictureThumb = thumb{w: 2048, h: 16383}
)

func (t thumb) args() []string {
	a := []string{strconv.Itoa(t.w), "--height", strconv.Itoa(t.h)}
	if t.fill {
		return append(a, "--crop", "centre")
	}
	return append(a, "--size", "down")
}

// tooThin: vips enlarges the whole image before it crops, so a fill of a very thin image (20000x2 needs
// gigabytes and tens of seconds) holds far more than maxPixels. Both orientations count, because vips
// first turns the image upright by its EXIF orientation, which the header's width and height do not
// reflect.
func (t thumb) tooThin(w, h int) bool {
	if !t.fill {
		return false
	}
	filled := func(w, h float64) float64 {
		s := max(float64(t.w)/w, float64(t.h)/h)
		return w * h * s * s
	}
	return max(filled(float64(w), float64(h)), filled(float64(h), float64(w))) > maxPixels
}

// errMediaType and errMediaInvalid become 415 and 422 at the tus entry.
var (
	errMediaType    = errors.New("format not in whitelist")
	errMediaInvalid = errors.New("media cannot be processed")
)

// videoFormats are ffprobe's names for the whitelisted containers mp4, mov, mkv and webm.
var videoFormats = map[string]bool{"mov,mp4,m4a,3gp,3g2,mj2": true, "matroska,webm": true}

// probeVideo checks the container whitelist (415) and that there is a video stream of a sane duration (422).
func (s sandbox) probeVideo(ctx context.Context, path string) error {
	out, err := s.run(ctx, probeTimeout, "ffprobe", "-v", "error", "-protocol_whitelist", "file",
		"-show_entries", "format=format_name,duration:stream=codec_type", "-of", "json", path)
	if refused(err) {
		if _, serr := os.Lstat(path); serr != nil {
			return fmt.Errorf("input vanished during probe: %w", serr) // not a verdict on the file
		}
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
	for _, p := range []string{keyFile, keyInfo} {
		if err := s.giveFile(p); err != nil {
			return err
		}
	}
	if err := s.giveDir(dir); err != nil {
		return err
	}
	_, err := s.run(ctx, jobTimeout, "ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error",
		"-protocol_whitelist", "file,crypto", "-i", in,
		"-map", "0:v:0", "-map", "0:a:0?", "-sn", "-dn",
		"-vf", "scale=w='if(gte(iw,ih),-2,max(2,trunc(min(1080,iw)/2)*2))':h='if(gte(iw,ih),max(2,trunc(min(1080,ih)/2)*2),-2)'",
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-maxrate", "5M", "-bufsize", "10M",
		"-pix_fmt", "yuv420p", "-force_key_frames", "expr:gte(t,n_forced*2)",
		"-c:a", "aac", "-b:a", "128k", "-ac", "2",
		"-f", "hls", "-hls_time", "2", "-hls_playlist_type", "vod", "-hls_list_size", "0",
		"-hls_segment_type", "mpegts", "-hls_flags", "periodic_rekey", "-start_number", "0",
		"-hls_key_info_file", keyInfo, "-hls_segment_filename", filepath.Join(dir, "%d.ts"),
		filepath.Join(dir, "index.m3u8"))
	if terr := s.takeDir(dir); err == nil {
		err = terr
	}
	os.Remove(keyFile) // the plaintext key must not outlive the job; the sealed copy goes to the database
	return err
}

// posterScale gives the poster square pixels, because an image file cannot say otherwise and the browser
// shows the video in its display aspect ratio, and bounds it like a post image, never enlarging it. RGB in
// between: a webp is read as BT.601, an HD video is BT.709, and its planes copied as they are change colour.
const posterScale = "scale=w='max(1,round(iw*sar*min(1,min(2048/(iw*sar),2048/ih))))':" +
	"h='max(1,round(ih*min(1,min(2048/(iw*sar),2048/ih))))',setsar=1,format=bgra"

// transcodeMP4 encodes the film of a post into dir: video.mp4, an H.264 + AAC mp4 with the index in front
// (faststart), so a browser starts playing before the whole file arrived, and poster.webp, its first frame,
// whose size it returns. Same rendition rules as folder videos; metadata (location, device) is dropped. dir
// must already be given to the sandbox user.
func (s sandbox) transcodeMP4(ctx context.Context, in, dir string) (media.File, error) {
	poster := filepath.Join(dir, "poster.webp")
	_, err := s.run(ctx, jobTimeout, "ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error",
		"-protocol_whitelist", "file", "-i", in,
		"-map", "0:v:0", "-map", "0:a:0?", "-sn", "-dn", "-map_metadata", "-1", "-map_chapters", "-1",
		"-vf", "scale=w='if(gte(iw,ih),-2,max(2,trunc(min(1080,iw)/2)*2))':h='if(gte(iw,ih),max(2,trunc(min(1080,ih)/2)*2),-2)'",
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-maxrate", "5M", "-bufsize", "10M",
		"-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "128k", "-ac", "2",
		"-movflags", "+faststart", "-f", "mp4", filepath.Join(dir, "video.mp4"),
		"-map", "0:v:0", "-frames:v", "1", "-map_metadata", "-1", "-vf", posterScale,
		"-c:v", "libwebp", "-quality", "85", "-f", "webp", poster)
	if err != nil {
		return media.File{}, err
	}
	return s.outputSize(ctx, poster)
}

// frame writes the picture that a video shows at a time (in seconds) to out, cut to fill t like an uploaded cover. It is cut
// first and scaled then, so that no thin video is ever enlarged as a whole (see tooThin). About sar and RGB see posterScale.
func (s sandbox) frame(ctx context.Context, in, out string, at float64, t thumb) error {
	_, err := s.run(ctx, probeTimeout, "ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error",
		"-protocol_whitelist", "file", "-ss", strconv.FormatFloat(at, 'f', 3, 64), "-i", in,
		"-map", "0:v:0", "-frames:v", "1", "-map_metadata", "-1",
		"-vf", fmt.Sprintf("crop=w='min(iw,ih*%[1]d/%[2]d/sar)':h='min(ih,iw*sar*%[2]d/%[1]d)',scale=%[1]d:%[2]d,setsar=1,format=bgra", t.w, t.h),
		"-c:v", "libwebp", "-quality", "85", "-f", "webp", out)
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

// heicBrands are the ftyp major brands of still HEIF images: "heic" and "heix" (iPhone and most phones) and
// the generic "mif1" some encoders write instead. The brand is the file's own claim: a file that lies
// about it still reaches only heifload, which also decodes AVIF. That is accepted: same loader, and the
// output is a webp either way.
var heicBrands = map[string]bool{"heic": true, "heix": true, "mif1": true}

// imageMagic reports whether head, a file's first 12 bytes, starts like a jpg, png, webp or heic. This is
// the format gate: it runs before any tool, so vips's other loaders (tiff, pdf, svg, ImageMagick...)
// never parse an upload.
func imageMagic(head []byte) bool {
	if len(head) < 12 {
		return false
	}
	switch {
	case bytes.HasPrefix(head, []byte{0xFF, 0xD8, 0xFF}), bytes.HasPrefix(head, []byte("\x89PNG\r\n\x1a\n")):
		return true
	case string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP":
		return true
	}
	return string(head[4:8]) == "ftyp" && heicBrands[string(head[8:12])]
}

// imageSize reads the size in an image's header; what is no number reads as 0. One field per call: "vipsheader
// -a" also prints the image's own metadata, whose text can carry lines such as "width: 10" that would pass for
// vips's fields.
func (s sandbox) imageSize(ctx context.Context, path string) (media.File, error) {
	var fields [2]int
	for i, name := range []string{"width", "height"} {
		v, err := s.run(ctx, probeTimeout, "vipsheader", "-f", name, path)
		if err != nil {
			return media.File{}, err
		}
		fields[i], _ = strconv.Atoi(strings.TrimSpace(string(v)))
	}
	return media.File{Width: fields[0], Height: fields[1]}, nil
}

// outputSize is imageSize of a webp a tool just wrote.
func (s sandbox) outputSize(ctx context.Context, path string) (media.File, error) {
	size, err := s.imageSize(ctx, path)
	if refused(err) || err == nil && (size.Width <= 0 || size.Height <= 0) {
		return size, fmt.Errorf("%w: %s has no size (%v)", errOutput, filepath.Base(path), err)
	}
	return size, err
}

// webpName is imageWebps' file for size i.
func webpName(i int) string { return strconv.Itoa(i) + ".webp" }

// imageWebps checks the image (415 / 422) and writes one webp per size (avatarThumb...) to dir, turned upright
// and without metadata (EXIF may carry the shooter's GPS position); it returns the first one's size. The
// other sizes are made from the first: decoding a 50-megapixel original takes seconds. dir must already be
// given to the sandbox user.
func (s sandbox) imageWebps(ctx context.Context, in, dir string, sizes ...thumb) (media.File, error) {
	if err := s.checkImage(ctx, in, sizes); err != nil {
		return media.File{}, err
	}
	first := filepath.Join(dir, webpName(0))
	for i, t := range sizes {
		out := filepath.Join(dir, webpName(i))
		_, err := s.run(ctx, probeTimeout, "vips", append([]string{"thumbnail", in, out + "[Q=85,strip]"}, t.args()...)...)
		if refused(err) {
			return media.File{}, fmt.Errorf("%w: %v", errMediaInvalid, err)
		}
		if err != nil {
			return media.File{}, err
		}
		in = first
	}
	return s.outputSize(ctx, first)
}

func (s sandbox) checkImage(ctx context.Context, in string, sizes []thumb) error {
	f, err := os.Open(in)
	if err != nil {
		return err
	}
	head := make([]byte, 12)
	n, err := io.ReadFull(f, head)
	f.Close()
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return err // the disk, not the file: retried
	}
	if !imageMagic(head[:n]) {
		return errMediaType
	}
	loader, err := s.run(ctx, probeTimeout, "vipsheader", "-f", "vips-loader", in)
	var size media.File
	if err == nil {
		size, err = s.imageSize(ctx, in)
	}
	if refused(err) {
		return fmt.Errorf("%w: %v", errMediaType, err)
	}
	if err != nil {
		return err
	}
	if !imageLoaders[strings.TrimSpace(string(loader))] { // second layer, should vips ever pick another loader for these magics
		return errMediaType
	}
	if size.Width <= 0 || size.Height <= 0 || size.Width*size.Height > maxPixels ||
		slices.ContainsFunc(sizes, func(t thumb) bool { return t.tooThin(size.Width, size.Height) }) {
		return errMediaInvalid
	}
	return nil
}
