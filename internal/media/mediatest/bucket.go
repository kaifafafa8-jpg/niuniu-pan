// Package mediatest is the in-memory stand-in for a bucket in tests.
package mediatest

import (
	"context"
	"errors"
	"io"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kaifafafa8-jpg/niuniu-pan/internal/media"
)

type Bucket struct {
	mu      sync.Mutex
	objects map[string]entry
	// Now stamps new objects; tests move it to age objects. Defaults to time.Now.
	Now func() time.Time
	// OnPut, if set before use, runs after each Put stored its object (from the uploader's goroutine).
	OnPut func(key string)
	// PutErr, if set before use, runs before each Put and Copy; an error fails it and nothing is stored.
	PutErr func(key string) error
}

type entry struct {
	data        []byte
	contentType string
	modified    time.Time
}

func NewBucket() *Bucket { return &Bucket{objects: map[string]entry{}, Now: time.Now} }

func (b *Bucket) Put(ctx context.Context, key string, body io.ReadSeeker, contentType string) error {
	if b.PutErr != nil {
		if err := b.PutErr(key); err != nil {
			return err
		}
	}
	data, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	b.mu.Lock()
	b.objects[key] = entry{data: data, contentType: contentType, modified: b.Now()}
	b.mu.Unlock()
	if b.OnPut != nil {
		b.OnPut(key)
	}
	return nil
}

func (b *Bucket) Copy(ctx context.Context, from, to string) error {
	if b.PutErr != nil {
		if err := b.PutErr(to); err != nil {
			return err
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	e, ok := b.objects[from]
	if !ok {
		return errors.New("copy: no object " + from)
	}
	b.objects[to] = entry{data: e.data, contentType: e.contentType, modified: b.Now()}
	return nil
}

func (b *Bucket) Delete(ctx context.Context, keys []string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, k := range keys {
		delete(b.objects, k)
	}
	return nil
}

func (b *Bucket) List(ctx context.Context, prefix string, fn func(media.Object) error) error {
	b.mu.Lock()
	var objs []media.Object
	for k, e := range b.objects {
		if strings.HasPrefix(k, prefix) {
			objs = append(objs, media.Object{Key: k, Modified: e.modified})
		}
	}
	b.mu.Unlock()
	sort.Slice(objs, func(i, j int) bool { return objs[i].Key < objs[j].Key })
	for _, o := range objs {
		if err := fn(o); err != nil {
			return err
		}
	}
	return nil
}

// Read is Get as media.COS has it.
func (b *Bucket) Read(ctx context.Context, key string) ([]byte, error) { return b.Get(key), nil }

// Get returns an object's bytes, or nil when absent.
func (b *Bucket) Get(key string) []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.objects[key].data
}

// Type returns the content type an object was stored with.
func (b *Bucket) Type(key string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.objects[key].contentType
}

// Keys lists the keys under prefix, sorted.
func (b *Bucket) Keys(prefix string) []string {
	var out []string
	b.List(context.Background(), prefix, func(o media.Object) error { out = append(out, o.Key); return nil })
	return out
}

// Seed stores data directly, for seeding orphans.
func (b *Bucket) Seed(key string, data []byte, modified time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.objects[key] = entry{data: data, modified: modified}
}
