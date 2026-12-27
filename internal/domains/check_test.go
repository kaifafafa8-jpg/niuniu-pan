package domains

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The checks may not wait forever for a site that takes the connection and is silent.
func TestReachGivesUp(t *testing.T) {
	asked := make(chan bool, 1)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- true
		<-r.Context().Done()
	}))
	defer srv.Close()
	old := *client
	defer func() { *client = old }()
	client.Transport, client.Timeout = srv.Client().Transport, 50*time.Millisecond
	if err := Reach(t.Context(), "", Row{Find: strings.TrimPrefix(srv.URL, "https://")}); err == nil || len(asked) == 0 {
		t.Fatalf("a silent find: %v, asked: %v", err, len(asked) > 0)
	}
	if old.Timeout <= 0 || old.Timeout > time.Minute {
		t.Fatalf("in real use it gives up after %s", old.Timeout)
	}
}
