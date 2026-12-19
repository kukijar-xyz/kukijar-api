// Package storage keeps files in an S3-compatible bucket (a Railway bucket in production).
// kukijar-web stores and serves the files; the API only deletes the ones no longer used.
package storage

import (
	"context"
	"errors"
	"fmt"
	"net/url"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// PublicPrefix is where kukijar-web serves the bucket's files; the markdown sanitizer only allows images from here.
// It is relative so stored post bodies never name a host.
const PublicPrefix = "/media/"

type Client struct {
	mc     *minio.Client
	bucket string
}

var errNoBucket = errors.New("storage: no bucket configured (BUCKET_ENDPOINT)")

// New connects to the bucket at endpoint, e.g. https://t3.storageapi.dev.
// With no endpoint (local dev without a bucket) every call fails, so deletes don't work but the rest of the app does.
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
