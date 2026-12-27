package media

import (
	"context"
	"hash/crc64"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// The whole file is sent, with its length, wherever the reader stands: a paid segment cut short would not play.
func TestCOSPut(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = strings.Join([]string{r.Method, r.URL.Path, r.Header.Get("Content-Type"), r.Header.Get("Content-Length"), string(body)}, " ")
		// The SDK compares it with what it read.
		w.Header().Set("x-cos-hash-crc64ecma", strconv.FormatUint(crc64.Checksum(body, crc64.MakeTable(crc64.ECMA)), 10))
	}))
	defer srv.Close()
	b, err := NewCOS(srv.URL, "id", "secret")
	if err != nil {
		t.Fatal(err)
	}
	file := strings.NewReader("segment")
	file.Seek(0, io.SeekEnd)
	if err := b.Put(context.Background(), "videos/1/0.ts", file, "video/mp2t"); err != nil {
		t.Fatal(err)
	}
	if want := "PUT /videos/1/0.ts video/mp2t 7 segment"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// The hourly check of the backup bucket must tell an object that is gone from a bucket that did not answer.
func TestCOSRead(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/list":
			io.WriteString(w, "signed")
		case "/huge":
			w.Write(make([]byte, 2<<20))
		case "/gone":
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, "<Error><Code>NoSuchKey</Code></Error>")
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer srv.Close()
	b, err := NewCOS(srv.URL, "id", "secret")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := b.Read(context.Background(), "list"); err != nil || string(got) != "signed" {
		t.Fatalf("Read = %q, %v", got, err)
	}
	if got, err := b.Read(context.Background(), "gone"); err != nil || got != nil {
		t.Fatalf("Read of nothing = %q, %v; want nil, nil", got, err)
	}
	if got, err := b.Read(context.Background(), "huge"); err != nil || len(got) != 1<<20 {
		t.Fatalf("Read took %d bytes, %v; want 1 MiB of them", len(got), err)
	}
	if _, err := b.Read(context.Background(), "denied"); err == nil {
		t.Fatal("a refused read went unnoticed")
	}
}
