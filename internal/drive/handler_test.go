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

	got, err := rewritePlaylist(stored, "K", seg)
	want := head + key + "#EXTINF:4.000000,\nS0\n#EXTINF:4.000000,\nS1\n#EXTINF:1.900000,\nS2\n#EXTINF:4.000000,\nS3\n#EXT-X-ENDLIST\n"
	if err != nil || got != want {
		t.Fatalf("rewritten = %v\n%s", err, got)
	}
	// A playlist ffmpeg left without ENDLIST still ends with one.
	open := strings.TrimSuffix(stored, "#EXT-X-ENDLIST\n")
	if got, _ := rewritePlaylist(open, "K", seg); got != want {
		t.Fatalf("no ENDLIST in store:\n%s", got)
	}
}

func TestRewritePlaylistRejectsMalformed(t *testing.T) {
	for _, bad := range []string{
		"",
		"#EXTM3U\n#EXT-X-ENDLIST\n",
		"#EXTM3U\na.ts\n",
	} {
		if _, err := rewritePlaylist(bad, "K", seg); err == nil {
			t.Errorf("rewritePlaylist(%q) succeeded", bad)
		}
	}
}
