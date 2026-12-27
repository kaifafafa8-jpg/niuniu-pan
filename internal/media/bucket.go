package media

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/tencentyun/cos-go-sdk-v5"
)

// Object is one stored object as a listing reports it.
type Object struct {
	Key      string
	Modified time.Time
}

// Bucket is the object storage the services use: COS holds paid videos, OSS everything on the static
// domain, and tests, which reach neither, use mediatest.Bucket.
type Bucket interface {
	Put(ctx context.Context, key string, body io.ReadSeeker, contentType string) error
	Copy(ctx context.Context, from, to string) error
	Delete(ctx context.Context, keys []string) error
	List(ctx context.Context, prefix string, fn func(Object) error) error
}

// DeletePrefix removes every object under prefix, e.g. all segments of one video.
func DeletePrefix(ctx context.Context, b Bucket, prefix string) error {
	var keys []string
	if err := b.List(ctx, prefix, func(o Object) error { keys = append(keys, o.Key); return nil }); err != nil {
		return err
	}
	return DeleteKeys(ctx, b, keys)
}

// DeleteKeys deletes in batches, because multi-delete takes at most 1000 keys (COS and OSS).
func DeleteKeys(ctx context.Context, b Bucket, keys []string) error {
	for len(keys) > 0 {
		n := min(len(keys), 1000)
		if err := b.Delete(ctx, keys[:n]); err != nil {
			return err
		}
		keys = keys[n:]
	}
	return nil
}

// COS is a Tencent COS bucket. UNVERIFIED against a live bucket until spike T9.
type COS struct {
	c    *cos.Client
	host string
}

// NewCOS takes the bucket URL as shown in the COS console, e.g. https://name-1250000000.cos.ap-shanghai.myqcloud.com
func NewCOS(bucketURL, secretID, secretKey string) (*COS, error) {
	u, err := url.Parse(bucketURL)
	if err != nil {
		return nil, err
	}
	return &COS{host: u.Host, c: cos.NewClient(&cos.BaseURL{BucketURL: u}, &http.Client{
		Timeout:   10 * time.Minute,
		Transport: &cos.AuthorizationTransport{SecretID: secretID, SecretKey: secretKey},
	})}, nil
}

func (b *COS) Put(ctx context.Context, key string, body io.ReadSeeker, contentType string) error {
	size, err := body.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	if _, err := body.Seek(0, io.SeekStart); err != nil {
		return err
	}
	_, err = b.c.Object.Put(ctx, key, body, &cos.ObjectPutOptions{
		ObjectPutHeaderOptions: &cos.ObjectPutHeaderOptions{ContentType: contentType, ContentLength: size},
	})
	return err
}

// Read returns nil when there is no such object, and no more than 1 MiB: whoever got hold of the bucket must not fill
// the memory of the API service too.
func (b *COS) Read(ctx context.Context, key string) ([]byte, error) {
	res, err := b.c.Object.Get(ctx, key, nil)
	if cos.IsNotFoundError(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	return io.ReadAll(io.LimitReader(res.Body, 1<<20))
}

// Copy duplicates an object inside the bucket; its content type is copied with it.
func (b *COS) Copy(ctx context.Context, from, to string) error {
	_, _, err := b.c.Object.Copy(ctx, to, b.host+"/"+from, nil)
	return err
}

func (b *COS) Delete(ctx context.Context, keys []string) error {
	objs := make([]cos.Object, len(keys))
	for i, k := range keys {
		objs[i] = cos.Object{Key: k}
	}
	res, _, err := b.c.Object.DeleteMulti(ctx, &cos.ObjectDeleteMultiOptions{Objects: objs, Quiet: true})
	if err == nil && len(res.Errors) > 0 {
		// Quiet mode answers 200 and lists only the keys it could not delete.
		e := res.Errors[0]
		err = fmt.Errorf("cos delete: %d keys failed, first %s: %s %s", len(res.Errors), e.Key, e.Code, e.Message)
	}
	return err
}

func (b *COS) List(ctx context.Context, prefix string, fn func(Object) error) error {
	opt := &cos.BucketGetOptions{Prefix: prefix, MaxKeys: 1000}
	for {
		res, _, err := b.c.Bucket.Get(ctx, opt)
		if err != nil {
			return err
		}
		for _, o := range res.Contents {
			t, err := time.Parse(time.RFC3339, o.LastModified)
			if err != nil {
				return err
			}
			if err := fn(Object{Key: o.Key, Modified: t}); err != nil {
				return err
			}
		}
		if !res.IsTruncated {
			return nil
		}
		opt.Marker = res.NextMarker
	}
}
