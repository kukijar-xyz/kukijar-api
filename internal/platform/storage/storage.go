// Package storage keeps files in an S3-compatible bucket (a Railway bucket in production).
// The bucket is private; the app serves its files at PublicPrefix. Nothing touches local disk.
package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// PublicPrefix is where the app serves the bucket's files; the markdown sanitizer only allows images from here.
// It is relative so stored post bodies never name a host.
const PublicPrefix = "/media/"

type Client struct {
	mc     *minio.Client
	bucket string
}

var errNoBucket = errors.New("storage: no bucket configured (BUCKET_ENDPOINT)")

// New connects to the bucket at endpoint, e.g. https://t3.storageapi.dev.
// With no endpoint (local dev without a bucket) every call fails, so uploads don't work but the rest of the app does.
func New(endpoint, region, accessKey, secretKey, bucket string) (*Client, error) {
	if endpoint == "" {
		return &Client{}, nil
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("storage: bad endpoint %q", endpoint)
	}
	mc, err := minio.New(u.Host, &minio.Options{
		Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: u.Scheme != "http",
		Region: region,
	})
	if err != nil {
		return nil, err
	}
	return &Client{mc: mc, bucket: bucket}, nil
}

// PublicPrefix is the method form of the constant, for callers that hold a *Client.
func (c *Client) PublicPrefix() string { return PublicPrefix }

// Put stores body at path and returns its public URL.
func (c *Client) Put(ctx context.Context, path, contentType string, body io.Reader) (string, error) {
	if c.mc == nil {
		return "", errNoBucket
	}
	size := int64(-1) // unknown size makes minio buffer a multipart upload; callers pass in-memory readers
	if l, ok := body.(interface{ Len() int }); ok {
		size = int64(l.Len())
	}
	_, err := c.mc.PutObject(ctx, c.bucket, path, body, size, minio.PutObjectOptions{ContentType: contentType})
	if err != nil {
		return "", fmt.Errorf("storage put %s: %w", path, err)
	}
	return PublicPrefix + path, nil
}

// ErrNotFound is returned by Get and Open when nothing is stored at the path.
var ErrNotFound = errors.New("storage: not found")

// Get reads a file, up to 10 MB.
func (c *Client) Get(ctx context.Context, path string) ([]byte, error) {
	f, err := c.Open(ctx, path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, 10<<20))
}

// File is an open stored file; it seeks, so http.ServeContent can answer range requests.
type File struct {
	io.ReadSeekCloser
	ContentType string
	Modified    time.Time
}

// Open returns the file at path for streaming. The caller closes it.
func (c *Client) Open(ctx context.Context, path string) (*File, error) {
	if c.mc == nil {
		return nil, errNoBucket
	}
	obj, err := c.mc.GetObject(ctx, c.bucket, path, minio.GetObjectOptions{})
	if err != nil {
		return nil, fmt.Errorf("storage get %s: %w", path, err)
	}
	info, err := obj.Stat() // GetObject is lazy; this is where a missing file shows up
	if err != nil {
		obj.Close()
		if minio.ToErrorResponse(err).Code == "NoSuchKey" {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("storage get %s: %w", path, err)
	}
	return &File{ReadSeekCloser: obj, ContentType: info.ContentType, Modified: info.LastModified}, nil
}

// Delete removes the file at path. Deleting a missing file is not an error.
func (c *Client) Delete(ctx context.Context, path string) error {
	if c.mc == nil {
		return errNoBucket
	}
	if err := c.mc.RemoveObject(ctx, c.bucket, path, minio.RemoveObjectOptions{}); err != nil {
		return fmt.Errorf("storage delete %s: %w", path, err)
	}
	return nil
}
