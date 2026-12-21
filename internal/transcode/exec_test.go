package transcode

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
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
