package transcode

import (
	"bytes"
	"log"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	tusd "github.com/tus/tusd/v2/pkg/handler"
)

// tusd answers some errors by itself: its 500 carries the raw error text (a local path for a file
// error), its 404 is plain text. Both leave as the contract's JSON, a 500's text going to the log only;
// ours and every other status pass as they are.
func TestTusWriterRewritesTusdErrors(t *testing.T) {
	var logs bytes.Buffer
	prev, out, flags := slog.Default(), log.Writer(), log.Flags()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer func() { slog.SetDefault(prev); log.SetOutput(out); log.SetFlags(flags) }()
	raw := tusd.NewError("ERR_INTERNAL_SERVER_ERROR", "open /data/tus/0123: no such file or directory", 500).HTTPResponse
	notFound := tusd.ErrNotFound.HTTPResponse
	mismatch := tusd.ErrMismatchOffset.HTTPResponse
	for _, c := range []struct {
		name     string
		resp     tusd.HTTPResponse
		head     bool
		replaced func() bool
		status   int
		body     string
		logged   string
	}{
		{"store error", raw, false, func() bool { return false }, 500, errInternal.HTTPResponse.Body, "/data/tus/0123"},
		{"store error on a creation", raw, false, nil, 500, errInternal.HTTPResponse.Body, "/data/tus/0123"},
		{"store error after the upload was replaced", raw, false, func() bool { return true }, 404, errNotFound.HTTPResponse.Body, ""},
		{"tusd not found", notFound, false, func() bool { return false }, 404, errNotFound.HTTPResponse.Body, ""},
		{"store error, HEAD", raw, true, func() bool { return false }, 500, "", "HEAD answered 500"},
		{"our own error", errInternal.HTTPResponse, false, func() bool { return true }, 500, errInternal.HTTPResponse.Body, ""},
		{"other tusd error", mismatch, false, func() bool { return true }, 409, mismatch.Body, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			logs.Reset()
			rec := httptest.NewRecorder()
			tw := &tusWriter{ResponseWriter: rec, head: c.head, upload: "0123", replaced: c.replaced}
			// As tusd's HTTPResponse.writeTo, minus the body it leaves out for HEAD.
			for k, v := range c.resp.Header {
				tw.Header().Set(k, v)
			}
			tw.Header().Set("Content-Length", "99")
			tw.WriteHeader(c.resp.StatusCode)
			if !c.head {
				tw.Write([]byte(c.resp.Body))
			}
			if rec.Code != c.status || rec.Body.String() != c.body {
				t.Fatalf("= %d %q, want %d %q", rec.Code, rec.Body, c.status, c.body)
			}
			if got := logs.String(); c.logged == "" && got != "" || c.logged != "" && !strings.Contains(got, "level=ERROR msg=tus upload=0123 ") ||
				!strings.Contains(got, c.logged) {
				t.Fatalf("logged %q, want a line with %q", got, c.logged)
			}
			if c.status != c.resp.StatusCode || c.body != c.resp.Body {
				if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") || rec.Header().Get("Content-Length") != "" {
					t.Fatalf("rewritten with Content-Type %q, Content-Length %q", ct, rec.Header().Get("Content-Length"))
				}
			}
		})
	}
}
