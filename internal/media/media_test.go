package media

import (
	"bytes"
	"testing"
	"time"
)

func TestContentKeyRoundTrip(t *testing.T) {
	master := bytes.Repeat([]byte{1}, 32)
	key := []byte("0123456789abcdef")
	sealed, err := SealContentKey(master, 42, key)
	if err != nil || len(sealed) != 1+12+16+16 || sealed[0] != 1 {
		t.Fatalf("seal = %v len %d", err, len(sealed))
	}
	if got, err := OpenContentKey(master, 42, sealed); err != nil || !bytes.Equal(got, key) {
		t.Fatalf("open = %v %x", err, got)
	}
	// The AAD binds the key to its video id; a wrong master or a flipped byte does not open.
	if _, err := OpenContentKey(master, 43, sealed); err == nil {
		t.Fatal("opened under another video id")
	}
	if _, err := OpenContentKey(bytes.Repeat([]byte{2}, 32), 42, sealed); err == nil {
		t.Fatal("opened with another master key")
	}
	bad := append([]byte{}, sealed...)
	bad[0] = 2
	if _, err := OpenContentKey(master, 42, bad); err == nil {
		t.Fatal("opened with unknown version")
	}
	if _, err := OpenContentKey(master, 42, sealed[:10]); err == nil {
		t.Fatal("opened a truncated key")
	}
}

// Expected value computed independently: echo -n "/videos/7/3.ts-1797768000-0-0-secret" | md5sum.
// This pins our reading of the Tencent type-A formula; whether the CDN agrees is spike T9.
func TestSegmentURL(t *testing.T) {
	got := SegmentURL("cdn.test", "secret", 7, 3, time.Unix(1797768000, 0).Add(6*time.Hour))
	want := "https://cdn.test/videos/7/3.ts?sign=1797768000-0-0-634486729f1787cdd19fb322cff36789"
	if got != want {
		t.Fatalf("SegmentURL = %s, want %s", got, want)
	}
}
