package transcode

import (
	"net/http/httptest"
	"strings"
	"testing"

	tusd "github.com/tus/tusd/v2/pkg/handler"
)

// tusd answers some errors by itself: its 500 carries the raw error text (a local path for a file
// error), its 404 is plain text. Both leave as the contract's JSON; ours and every other status pass as
// they are.
func TestTusWriterRewritesTusdErrors(t *testing.T) {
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
	}{
		{"store error", raw, false, func() bool { return false }, 500, errInternal.HTTPResponse.Body},
		{"store error on a creation", raw, false, nil, 500, errInternal.HTTPResponse.Body},
		{"store error after the upload was replaced", raw, false, func() bool { return true }, 404, errNotFound.HTTPResponse.Body},
		{"tusd not found", notFound, false, func() bool { return false }, 404, errNotFound.HTTPResponse.Body},
		{"store error, HEAD", raw, true, func() bool { return false }, 500, ""},
		{"our own error", errInternal.HTTPResponse, false, func() bool { return true }, 500, errInternal.HTTPResponse.Body},
		{"other tusd error", mismatch, false, func() bool { return true }, 409, mismatch.Body},
	} {
		t.Run(c.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			tw := &tusWriter{ResponseWriter: rec, head: c.head, replaced: c.replaced}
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
			if c.status != c.resp.StatusCode || c.body != c.resp.Body {
				if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") || rec.Header().Get("Content-Length") != "" {
					t.Fatalf("rewritten with Content-Type %q, Content-Length %q", ct, rec.Header().Get("Content-Length"))
				}
			}
		})
	}
}
