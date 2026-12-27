// Package domains is the server's part in switching domains: it reads which ones are in use, signs the list that
// phones find the drive domain with, and publishes it in three places.
package domains

import (
	"context"
	"crypto/ecdsa"
	"io"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/httpx"
	"github.com/kaifafafa8-jpg/niuniu-pan/internal/sign"
)

// Bucket is the backup bucket: public, and with nothing in it but the list.
type Bucket interface {
	Put(ctx context.Context, key string, body io.ReadSeeker, contentType string) error
	// Read returns nil when there is no such object.
	Read(ctx context.Context, key string) ([]byte, error)
}

// Handler answers from memory. Refresh must have succeeded once before anything else here is used.
type Handler struct {
	Store *Store
	Now   func() time.Time
	// DriveHosts, FindHosts and Mails are what the row in the table may name (see check).
	DriveHosts, FindHosts, Mails []string
	// Backups are the addresses the list itself can also be read from: the backup domain and the bucket.
	Backups [2]string
	Key     *ecdsa.PrivateKey
	Bucket  Bucket

	current atomic.Pointer[Row]
	version int64         // the highest one seen; only Refresh uses it
	changed chan struct{} // tells Publish that current holds another list
}

// Current is what is in use, at most 10 seconds behind the table, or further if what the table says was refused.
func (h *Handler) Current() Row { return *h.current.Load() }

func (h *Handler) StaticHost() string { return h.current.Load().Static }
func (h *Handler) VideoHost() string  { return h.current.Load().Video }
func (h *Handler) FindHost() string   { return h.current.Load().Find }

// Domains is what a shell asks its own drive domain and the one it is about to move to.
func (h *Handler) Domains(w http.ResponseWriter, r *http.Request) {
	openToAll(w)
	cur := h.current.Load()
	httpx.WriteJSON(w, http.StatusOK, map[string]string{
		"list": cur.List, "key": sign.ListPublicKey(h.Key), "find": "https://" + cur.Find,
	})
}

// List is all the backup domain serves.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	openToAll(w)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	io.WriteString(w, h.current.Load().List)
}

// openToAll lets the page kept on a phone, which stands on a domain that is gone, read the answer.
func openToAll(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "no-store")
}
