package transcode

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
)

// What ffmpeg 6 writes with periodic_rekey and no IV in the key info file.
func playlist(segs int, ivs bool) string {
	pl := "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:2\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-PLAYLIST-TYPE:VOD\n"
	for n := range segs {
		iv := n
		if !ivs {
			iv = 0
		}
		if ivs || n == 0 {
			pl += fmt.Sprintf("#EXT-X-KEY:METHOD=AES-128,URI=\"key\",IV=0x%032x\n", iv)
		}
		pl += fmt.Sprintf("#EXTINF:2.000000,\n%d.ts\n", n)
	}
	return pl + "#EXT-X-ENDLIST\n"
}

func TestValidatePlaylist(t *testing.T) {
	n, d, err := validatePlaylist(strings.Replace(playlist(3, true), "#EXTINF:2.000000,\n2.ts", "#EXTINF:1.400000,\n2.ts", 1))
	if err != nil || n != 3 || d != 5 {
		t.Fatalf("valid = %d %d %v", n, d, err)
	}
	for name, pl := range map[string]string{
		"constant IV (no periodic_rekey)": strings.Replace(playlist(3, true), "IV=0x00000000000000000000000000000001", "IV=0x00000000000000000000000000000000", 1),
		"segments renamed":                strings.Replace(playlist(2, true), "1.ts", "seg1.ts", 1),
		"segment without EXTINF":          strings.Replace(playlist(2, true), "#EXTINF:2.000000,\n1.ts", "1.ts", 1),
		"fMP4":                            strings.Replace(playlist(1, true), "#EXT-X-PLAYLIST-TYPE:VOD", "#EXT-X-MAP:URI=\"init.mp4\"", 1),
		"zero duration":                   strings.Replace(playlist(1, true), "#EXTINF:2.000000", "#EXTINF:0", 1),
		"NaN duration":                    strings.Replace(playlist(1, true), "#EXTINF:2.000000", "#EXTINF:NaN", 1),
		"empty":                           "#EXTM3U\n#EXT-X-ENDLIST\n",
		"unencrypted":                     strings.ReplaceAll(playlist(2, true), "#EXT-X-KEY", "#X-NOT-A-KEY"),
		"one key line for all":            playlist(2, false),
		"dangling EXTINF":                 strings.Replace(playlist(1, true), "0.ts\n", "", 1),
	} {
		if _, _, err := validatePlaylist(pl); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestCheckProbe(t *testing.T) {
	probe := func(format, duration string, streams ...string) []byte {
		var s []string
		for _, c := range streams {
			s = append(s, `{"codec_type":"`+c+`"}`)
		}
		return []byte(`{"streams":[` + strings.Join(s, ",") + `],"format":{"format_name":"` + format + `","duration":"` + duration + `"}}`)
	}
	if err := checkProbe(probe("mov,mp4,m4a,3gp,3g2,mj2", "12.5", "video", "audio")); err != nil {
		t.Fatal(err)
	}
	if err := checkProbe(probe("matroska,webm", "14400", "video")); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		out  []byte
		want error
	}{
		"avi":         {probe("avi", "10", "video"), errMediaType},
		"image":       {probe("png_pipe", "0", "video"), errMediaType},
		"not json":    {[]byte("x"), errMediaType},
		"audio only":  {probe("mov,mp4,m4a,3gp,3g2,mj2", "10", "audio"), errMediaInvalid},
		"over 4h":     {probe("matroska,webm", "14400.1", "video"), errMediaInvalid},
		"no duration": {probe("matroska,webm", "N/A", "video"), errMediaInvalid},
	} {
		if err := checkProbe(c.out); err != c.want {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

func TestCheckStatus(t *testing.T) {
	ok := "Name:\tcat\nUid:\t998\t998\t998\t998\nGid:\t997\t997\t997\t997\nGroups:\t\nNoNewPrivs:\t1\nCapInh:\t0000000000000000\nCapPrm:\t0000000000000000\nCapEff:\t0000000000000000\nCapBnd:\t000001ffffffffff\nCapAmb:\t0000000000000000\n"
	if err := checkStatus(ok, 998, 997); err != nil {
		t.Fatal(err)
	}
	for name, st := range map[string]string{
		"inherited caps": strings.Replace(ok, "CapEff:\t0000000000000000", "CapEff:\t00000000000000c1", 1),
		"ambient caps":   strings.Replace(ok, "CapAmb:\t0000000000000000", "CapAmb:\t00000000000000c1", 1),
		"other uid":      strings.Replace(ok, "Uid:\t998\t998\t998\t998", "Uid:\t998\t0\t998\t998", 1),
		"other gid":      strings.Replace(ok, "Gid:\t997\t997\t997\t997", "Gid:\t997\t1000\t997\t997", 1),
		"groups kept":    strings.Replace(ok, "Groups:\t", "Groups:\t27", 1),
		"privs allowed":  strings.Replace(ok, "NoNewPrivs:\t1", "NoNewPrivs:\t0", 1),
		"truncated":      "Uid:\t998\t998\t998\t998\n",
	} {
		if checkStatus(st, 998, 997) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// Media tools never see the transcoder's environment, which holds its secrets.
func TestSandboxEmptyEnvironment(t *testing.T) {
	os.Setenv("NIUNIU_SECRET_FOR_TEST", "leak")
	defer os.Unsetenv("NIUNIU_SECRET_FOR_TEST")
	out, err := sandbox{}.run(context.Background(), time.Minute, "/usr/bin/env")
	if err != nil || strings.TrimSpace(string(out)) != "" {
		t.Fatalf("env in sandbox = %q %v", out, err)
	}
	out, err = sandbox{}.run(context.Background(), time.Minute, "/usr/bin/env")
	if err != nil || strings.TrimSpace(string(out)) != "" {
		t.Fatalf("env in sandbox = %q %v", out, err)
	}
	start := time.Now()
	if _, err := (sandbox{}).run(context.Background(), 100*time.Millisecond, "/bin/sh", "-c", "sleep 30 & wait"); err == nil {
		t.Fatal("timeout not enforced")
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("timeout did not kill the process group")
	}
	// A tool that exits but leaves a child holding its output returns at once, and the child is killed.
	start = time.Now()
	if _, err := (sandbox{}).run(context.Background(), time.Minute, "/bin/sh", "-c", "sleep 30 & exit 0"); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("waited for the straggler")
	}
	// Exit 127 (the tool could not be started) is not a verdict on the input; other failures are.
	_, err = sandbox{}.run(context.Background(), time.Minute, "/bin/sh", "-c", "exit 127")
	if err == nil || refused(err) {
		t.Fatalf("exit 127 = %v, refused %v", err, refused(err))
	}
	_, err = sandbox{}.run(context.Background(), time.Minute, "/bin/sh", "-c", "exit 1")
	if !refused(err) {
		t.Fatalf("exit 1 = %v, want refused", err)
	}
}

func TestIDAfter(t *testing.T) {
	for key, want := range map[string]uint64{"videos/12/0.ts": 12, "kols/7/ab.webp": 0, "videos/x/0.ts": 0, "videos/12": 0, "videos/0/1.ts": 0} {
		id, ok := idAfter(key, "videos/")
		if want == 0 && ok || want != 0 && id != want {
			t.Errorf("%s = %d %v", key, id, ok)
		}
	}
}

// The queue fails a job only on a verdict about its file; a tool crash is retried and counted; anything
// else (a tool that cannot start, storage, database, a shutdown) is retried without counting.
func TestJobErrorClasses(t *testing.T) {
	ctx := context.Background()
	run := func(timeout time.Duration, name string, args ...string) error {
		_, err := sandbox{}.run(ctx, timeout, name, args...)
		return err
	}
	dir := t.TempDir()
	os.Symlink("/etc/passwd", dir+"/link")
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	_, planted := sandbox{}.openOutput(root, "link")
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, shutdown := sandbox{}.run(cancelled, time.Minute, "/bin/sh", "-c", "sleep 30")
	timedOut := run(100*time.Millisecond, "/bin/sh", "-c", "sleep 30")
	killed := run(time.Minute, "/bin/sh", "-c", "kill -KILL $$")
	storage := fmt.Errorf("cos: %w", context.DeadlineExceeded)
	for _, c := range []struct {
		name             string
		err              error
		verdict, crashed bool
	}{
		{"exit 1", run(time.Minute, "/bin/sh", "-c", "exit 1"), true, false},
		{"exit 187 (ffmpeg's AVERROR codes)", run(time.Minute, "/bin/sh", "-c", "exit 187"), true, false},
		{"exit 255 (ffmpeg after a signal)", run(time.Minute, "/bin/sh", "-c", "exit 255"), false, true},
		{"exit 126", run(time.Minute, "/bin/sh", "-c", "exit 126"), false, false},
		{"over its time limit", timedOut, true, false},
		{"bad playlist", fmt.Errorf("x: %w", errPlaylist), true, false},
		{"planted symlink", planted, true, false},
		{"killed by a signal", killed, false, true},
		{"exit 127", run(time.Minute, "/bin/sh", "-c", "exit 127"), false, false},
		{"not installed", run(time.Minute, "/nonexistent/ffmpeg"), false, false},
		{"shutdown", shutdown, false, false},
		{"storage", storage, false, false},
	} {
		if c.err == nil || verdict(c.err) != c.verdict || crashed(c.err) != c.crashed {
			t.Errorf("%s: %v: verdict %v crashed %v, want %v %v", c.name, c.err, verdict(c.err), crashed(c.err), c.verdict, c.crashed)
		}
	}
	// An upload's finish is retried at every poll only on errors that say nothing about the file.
	for _, c := range []struct {
		name  string
		err   error
		retry bool
	}{
		{"planted symlink", planted, false},
		{"over its time limit", timedOut, false},
		{"killed by a signal", killed, false},
		{"storage", storage, true},
		{"shutdown", shutdown, true},
	} {
		if retryable(c.err) != c.retry {
			t.Errorf("%s: %v: retryable %v, want %v", c.name, c.err, !c.retry, c.retry)
		}
	}
}

// Image checks read vips's own fields, not text an image can inject into vipsheader's output, and a file
// that does not start like a jpg, png, webp or heic is refused before any tool parses it.
func TestImageWebpIgnoresInjectedHeaderText(t *testing.T) {
	dir := t.TempDir()
	big := filepath.Join(dir, "big.png")
	if out, err := exec.Command("vips", "black", big, "10000", "5001").CombinedOutput(); err != nil {
		t.Fatalf("vips black: %v %s", err, out)
	}
	png, err := os.ReadFile(big)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		data []byte
		want error
	}{
		{"50,010,000 px png claiming 10x10", withPNGText(png, "x\nwidth: 10\nheight: 10"), errMediaInvalid},
		{"tiff claiming to be a jpeg", tinyTIFF("x\nvips-loader: jpegload\nwidth: 10\nheight: 10"), errMediaType},
	} {
		in := filepath.Join(dir, "in")
		if err := os.WriteFile(in, c.data, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := (sandbox{}).imageWebps(context.Background(), in, dir, postImageThumb); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
}

// Every whitelisted format converts to a webp of the same picture. heic needs libheif's HEVC decoder
// plugin, which Ubuntu does not install by default (see README); without it vips still exits 0 but writes
// a blank image, so the test checks the picture (white), not just the exit status.
func TestImageWebpsAcceptsWhitelist(t *testing.T) {
	dir := t.TempDir()
	vips := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("vips", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("vips %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	heic, err := base64.StdEncoding.DecodeString(heicSample)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"heic": heic}
	black := filepath.Join(dir, "black.v")
	vips("black", black, "32", "32")
	for _, ext := range []string{"jpg", "png", "webp"} {
		p := filepath.Join(dir, "white."+ext)
		vips("linear", black, p, "1", "255", "--uchar") // linear's float output would be saved per vips version
		if files[ext], err = os.ReadFile(p); err != nil {
			t.Fatal(err)
		}
	}
	for ext, data := range files {
		in, out := filepath.Join(dir, "in"), filepath.Join(dir, webpName(0))
		if err := os.WriteFile(in, data, 0o600); err != nil {
			t.Fatal(err)
		}
		size, err := (sandbox{}).imageWebps(context.Background(), in, dir, postImageThumb)
		if err != nil || size != (media.File{Width: 32, Height: 32}) {
			t.Errorf("%s: %v %v", ext, size, err)
			continue
		}
		if avg, err := strconv.ParseFloat(vips("avg", out), 64); err != nil || avg < 250 {
			t.Errorf("%s: converted image averages %v %v, want white (255)", ext, avg, err)
		}
	}
}

// heicSample is a 32x32 white heic (vips copy white.png white.heic[compression=hevc]).
const heicSample = "AAAAHGZ0eXBoZWljAAAAAG1pZjFoZWljbWlhZgAAAaptZXRhAAAAAAAAACFoZGxyAAAAAAAAAABwaWN0AAAAAAAAAAAAAAAAAAAA" +
	"AA5waXRtAAAAAAABAAAANGlsb2MAAAAAREAAAgABAAAAAAHOAAEAAAAAAAAAFwACAAAAAAHlAAEAAAAAAAAAvgAAADhpaW5mAAAA" +
	"AAACAAAAFWluZmUCAAAAAAEAAGh2YzEAAAAAFWluZmUCAAABAAIAAEV4aWYAAAAA6WlwcnAAAADKaXBjbwAAAHZodmNDAQNwAAAA" +
	"AAAAAAAAHvAA/P34+AAADwMgAAEAGEABDAH//wNwAAADAJAAAAMAAAMAHroCQCEAAQAqQgEBA3AAAAMAkAAAAwAAAwAeoCCBBZbq" +
	"5Ka5uAhoMCAAAAMAIAAAAwAhIgABAAZEAcFzwIkAAAAUaXNwZQAAAAAAAABAAAAAQAAAAChjbGFwAAAAIAAAAAEAAAAgAAAAAf//" +
	"/+AAAAAC////4AAAAAIAAAAQcGl4aQAAAAADCAgIAAAAF2lwbWEAAAAAAAAAAQABBIECgwQAAAAaaXJlZgAAAAAAAAAOY2RzYwAC" +
	"AAEAAQAAAN1tZGF0AAAAEygBrxOA+FDQp9Q/dMzsZilTV4AAAAAGRXhpZgAASUkqAAgAAAAGABIBAwABAAAAAQAAABoBBQABAAAA" +
	"VgAAABsBBQABAAAAXgAAACgBAwABAAAAAgAAABMCAwABAAAAAQAAAGmHBAABAAAAZgAAAAAAAAA4YwAA6AMAADhjAADoAwAABgAA" +
	"kAcABAAAADAyMTABkQcABAAAAAECAwAAoAcABAAAADAxMDABoAMAAQAAAP//AAACoAQAAQAAACAAAAADoAQAAQAAACAAAAAAAAAA"

func TestImageMagic(t *testing.T) {
	riff := func(kind string) string { return "RIFF\x10\x00\x00\x00" + kind }
	for head, want := range map[string]bool{
		"\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01":    true,
		"\x89PNG\r\n\x1a\n\x00\x00\x00\x0d":       true,
		riff("WEBP"):                              true,
		"\x00\x00\x00\x18ftypheic":                true,
		"\x00\x00\x00\x1cftypmif1":                true,
		riff("WAVE"):                              false,
		"\x00\x00\x00\x1cftypavif":                false,
		"\x00\x00\x00\x18ftypisom":                false, // mp4
		"II*\x00\x08\x00\x00\x00\x00\x00\x00\x00": false, // tiff
		"GIF89a\x01\x00\x01\x00\x00\x00":          false,
		"%PDF-1.7\n%\xe2\xe3":                     false,
		"<svg xmlns=\"":                           false,
		"\xff\xd8":                                false, // too short
		"":                                        false,
	} {
		if got := imageMagic([]byte(head)); got != want {
			t.Errorf("imageMagic(%q) = %v, want %v", head, got, want)
		}
	}
}

// withPNGText puts a tEXt chunk holding text right after the png's IHDR chunk.
func withPNGText(png []byte, text string) []byte {
	data := append([]byte("Comment\x00"), text...)
	chunk := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
	chunk = append(append(chunk, "tEXt"...), data...)
	chunk = binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(chunk[4:]))
	end := 8 + 8 + 13 + 4 // signature, IHDR length+type, IHDR data, CRC
	return append(append(append([]byte{}, png[:end]...), chunk...), png[end:]...)
}

// tinyTIFF is a 16x16 uncompressed grey tiff whose ImageDescription is desc.
func tinyTIFF(desc string) []byte {
	le := binary.LittleEndian
	d := append([]byte(desc), 0)
	tags := [][3]uint32{ // tag, type (3 SHORT, 4 LONG, 2 ASCII), value
		{256, 3, 16}, {257, 3, 16}, {258, 3, 8}, {259, 3, 1}, {262, 3, 1}, {270, 2, 0},
		{273, 4, 0}, {277, 3, 1}, {278, 3, 16}, {279, 4, 256},
	}
	descAt := uint32(8 + 2 + 12*len(tags) + 4)
	b := le.AppendUint32([]byte("II*\x00"), 8)
	b = le.AppendUint16(b, uint16(len(tags)))
	for _, tg := range tags {
		count, val := uint32(1), tg[2]
		switch tg[0] {
		case 270:
			count, val = uint32(len(d)), descAt
		case 273:
			val = descAt + uint32(len(d))
		}
		b = le.AppendUint16(le.AppendUint16(b, uint16(tg[0])), uint16(tg[1]))
		b = le.AppendUint32(le.AppendUint32(b, count), val) // SHORT values sit in the low half (little endian)
	}
	b = le.AppendUint32(b, 0)
	return append(append(b, d...), bytes.Repeat([]byte{0}, 256)...)
}

// A cover fill enlarges the whole image before cropping, so a thin image is refused by the size it
// would reach: 960*960*54 px fits in 50 million, 55 does not, in either orientation. Shrink-only
// thumbs never enlarge and take any shape.
func TestCoverThumbRefusesThinImages(t *testing.T) {
	for _, c := range []struct {
		t    thumb
		w, h int
		want bool
	}{
		{coverThumb, 1080, 1920, false},
		{coverThumb, 1, 1, false},
		{coverThumb, 100, 5400, false},
		{coverThumb, 5400, 100, false},
		{coverThumb, 100, 5500, true},
		{coverThumb, 5500, 100, true}, // upright by EXIF it may be 100x5500
		{coverThumb, 20000, 2, true},
		{avatarThumb, 20000, 2, false},
		{postImageThumb, 2, 20000, false},
	} {
		if got := c.t.tooThin(c.w, c.h); got != c.want {
			t.Errorf("%+v %dx%d: tooThin %v, want %v", c.t, c.w, c.h, got, c.want)
		}
	}
}
