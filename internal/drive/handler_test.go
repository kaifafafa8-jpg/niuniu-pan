package drive

import (
	"strconv"
	"strings"
	"testing"
)

func seg(n int) string { return "S" + strconv.Itoa(n) }

func TestRewritePlaylist(t *testing.T) {
	stored := "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:4\n#EXT-X-MEDIA-SEQUENCE:0\n" +
		"#EXT-X-KEY:METHOD=AES-128,URI=\"file:///tmp/k\"\n" +
		"#EXTINF:4.000000,\na.ts\n#EXTINF:4.000000,\nb.ts\n#EXTINF:1.900000,\nc.ts\n#EXTINF:4.000000,\nd.ts\n#EXT-X-ENDLIST\n"
	key := "#EXT-X-KEY:METHOD=AES-128,URI=\"K\"\n"
	head := "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:4\n#EXT-X-MEDIA-SEQUENCE:0\n"

	full, err := rewritePlaylist(stored, false, "K", seg)
	want := head + key + "#EXTINF:4.000000,\nS0\n#EXTINF:4.000000,\nS1\n#EXTINF:1.900000,\nS2\n#EXTINF:4.000000,\nS3\n#EXT-X-ENDLIST\n"
	if err != nil || full != want {
		t.Fatalf("full = %v\n%s", err, full)
	}
	// 4+4+1.9 = 9.9 < 10, so the 4th segment is needed; nothing after it.
	prev, err := rewritePlaylist(stored, true, "K", seg)
	if err != nil || prev != want {
		t.Fatalf("preview = %v\n%s", err, prev)
	}
	// Exactly 10s stops there.
	ten := strings.Replace(stored, "#EXTINF:1.900000,", "#EXTINF:2.000000,", 1)
	prev, err = rewritePlaylist(ten, true, "K", seg)
	if err != nil || strings.Count(prev, "\nS") != 3 || !strings.HasSuffix(prev, "S2\n#EXT-X-ENDLIST\n") {
		t.Fatalf("10s preview = %v\n%s", err, prev)
	}
	// A playlist ffmpeg left without ENDLIST still ends with one.
	open := strings.TrimSuffix(stored, "#EXT-X-ENDLIST\n")
	if got, _ := rewritePlaylist(open, false, "K", seg); got != want {
		t.Fatalf("no ENDLIST in store:\n%s", got)
	}
}

func TestRewritePlaylistRejectsMalformed(t *testing.T) {
	for _, bad := range []string{
		"",
		"#EXTM3U\n#EXT-X-ENDLIST\n",
		"#EXTM3U\na.ts\n",
		"#EXTM3U\n#EXTINF:x,\na.ts\n",
		"#EXTM3U\n#EXTINF:NaN,\na.ts\n",
		"#EXTM3U\n#EXTINF:-2,\na.ts\n",
		"#EXTM3U\n#EXTINF:0,\na.ts\n",
		"#EXTM3U\n#EXTINF:+Inf,\na.ts\n",
	} {
		if _, err := rewritePlaylist(bad, false, "K", seg); err == nil {
			t.Errorf("rewritePlaylist(%q) succeeded", bad)
		}
	}
}
