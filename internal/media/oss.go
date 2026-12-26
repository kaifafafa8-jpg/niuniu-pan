package media

import (
	"context"
	"fmt"
	"io"

	"github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss"
	"github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss/credentials"
)

// OSS is an Aliyun OSS bucket. UNVERIFIED against a live bucket until there is one.
type OSS struct {
	c      *oss.Client
	bucket string
}

// NewOSS takes the domain bound to the bucket, not Aliyun's own: accounts opened since 2025-03-20 cannot
// read or write a mainland bucket from outside Aliyun through the default endpoint. See
// https://help.aliyun.com/en/oss/publicendpointforbidden-error-when-upload-object
func NewOSS(host, region, bucket, keyID, keySecret string) *OSS {
	return &OSS{bucket: bucket, c: oss.NewClient(ossConfig(host, region, keyID, keySecret))}
}

func ossConfig(host, region, keyID, keySecret string) *oss.Config {
	return oss.LoadDefaultConfig().
		WithRegion(region).
		WithEndpoint("https://" + host).
		WithUseCName(true).
		WithCredentialsProvider(credentials.NewStaticCredentialsProvider(keyID, keySecret))
}

// Put lets browsers keep the object for a year: a new version of a file always gets a new name (contract).
func (b *OSS) Put(ctx context.Context, key string, body io.ReadSeeker, contentType string) error {
	_, err := b.c.PutObject(ctx, &oss.PutObjectRequest{Bucket: &b.bucket, Key: &key, Body: body,
		ContentType: &contentType, CacheControl: oss.Ptr("public, max-age=31536000, immutable")})
	return err
}

// Copy duplicates an object inside the bucket; its headers are copied with it.
func (b *OSS) Copy(ctx context.Context, from, to string) error {
	_, err := b.c.CopyObject(ctx, &oss.CopyObjectRequest{Bucket: &b.bucket, Key: &to, SourceKey: &from})
	return err
}

func (b *OSS) Delete(ctx context.Context, keys []string) error {
	objs := make([]oss.ObjectIdentifier, len(keys))
	for i := range keys {
		objs[i].Key = &keys[i]
	}
	res, err := b.c.DeleteMultipleObjects(ctx, &oss.DeleteMultipleObjectsRequest{Bucket: &b.bucket, Delete: &oss.Delete{Objects: objs}})
	if err == nil && len(res.DeletedObjects) != len(keys) {
		// OSS answers 200 and lists what it deleted, objects that were not there included.
		err = fmt.Errorf("oss delete: %d of %d keys deleted", len(res.DeletedObjects), len(keys))
	}
	return err
}

func (b *OSS) List(ctx context.Context, prefix string, fn func(Object) error) error {
	pages := b.c.NewListObjectsV2Paginator(&oss.ListObjectsV2Request{Bucket: &b.bucket, Prefix: &prefix, MaxKeys: 1000})
	for pages.HasNext() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return err
		}
		for _, o := range page.Contents {
			if err := fn(Object{Key: oss.ToString(o.Key), Modified: oss.ToTime(o.LastModified)}); err != nil {
				return err
			}
		}
	}
	return nil
}
