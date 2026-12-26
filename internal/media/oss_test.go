package media

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss"
)

// What the client sends and how it reads the answers, against OSS's documented API; whether a real bucket
// agrees is only known once there is one.
func TestOSS(t *testing.T) {
	var got []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if auth := r.Header.Get("Authorization"); r.Host != "oss.example.com" || !strings.HasPrefix(auth, "OSS4-HMAC-SHA256 Credential=id/") ||
			!strings.Contains(auth, "/cn-hangzhou/oss/aliyun_v4_request") {
			t.Errorf("%s %s on %s, signed %q", r.Method, r.URL, r.Host, auth)
		}
		q := r.URL.Query()
		switch {
		case r.Method == "PUT" && r.Header.Get("x-oss-copy-source") != "":
			got = append(got, fmt.Sprintf("copy %s to %s", r.Header.Get("x-oss-copy-source"), r.URL.Path))
			io.WriteString(w, `<CopyObjectResult><ETag>"x"</ETag></CopyObjectResult>`)
		case r.Method == "PUT":
			got = append(got, fmt.Sprintf("put %s %s %q %q", r.URL.Path, r.Header.Get("Content-Type"), r.Header.Get("Cache-Control"), body))
		case r.Method == "POST" && q.Has("delete"):
			var req struct {
				Object []struct{ Key string }
			}
			if err := xml.Unmarshal(body, &req); err != nil {
				t.Error(err)
			}
			var deleted string
			for _, o := range req.Object {
				got = append(got, "delete "+o.Key)
				if o.Key != "stuck" {
					deleted += "<Deleted><Key>" + o.Key + "</Key></Deleted>"
				}
			}
			io.WriteString(w, "<DeleteResult>"+deleted+"</DeleteResult>")
		case r.Method == "GET" && q.Get("list-type") == "2" && q.Get("prefix") == "posts/":
			if q.Get("continuation-token") == "" {
				io.WriteString(w, `<ListBucketResult><IsTruncated>true</IsTruncated><NextContinuationToken>n</NextContinuationToken>
					<Contents><Key>posts/1</Key><LastModified>2026-12-26T01:02:03.000Z</LastModified></Contents></ListBucketResult>`)
				return
			}
			io.WriteString(w, `<ListBucketResult><IsTruncated>false</IsTruncated>
				<Contents><Key>posts/2</Key><LastModified>2026-12-26T01:02:04.000Z</LastModified></Contents></ListBucketResult>`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	b := &OSS{bucket: "bucket", c: oss.NewClient(ossConfig("oss.example.com", "cn-hangzhou", "id", "secret").WithHttpClient(srv.Client()))}
	if err := b.Put(ctx, "a/b.bin", strings.NewReader("data"), PictureType); err != nil {
		t.Fatal(err)
	}
	if err := b.Copy(ctx, "a/b.bin", "c/d.bin"); err != nil {
		t.Fatal(err)
	}
	if err := b.Delete(ctx, []string{"x", "y"}); err != nil {
		t.Fatal(err)
	}
	if err := b.Delete(ctx, []string{"z", "stuck"}); err == nil {
		t.Fatal("a key that was not deleted went unnoticed")
	}
	if err := b.List(ctx, "posts/", func(o Object) error {
		got = append(got, "listed "+o.Key+" "+o.Modified.Format(time.RFC3339))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	want := `put /a/b.bin application/octet-stream "public, max-age=31536000, immutable" "data"
copy /bucket/a/b.bin to /c/d.bin
delete x
delete y
delete z
delete stuck
listed posts/1 2026-12-26T01:02:03Z
listed posts/2 2026-12-26T01:02:04Z`
	if s := strings.Join(got, "\n"); s != want {
		t.Fatalf("got:\n%s\nwant:\n%s", s, want)
	}
}
