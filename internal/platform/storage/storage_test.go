package storage

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// fakeS3 is a tiny in-memory S3: PUT stores, HEAD/GET read, DELETE removes. Paths are /bucket/key.
func fakeS3(t *testing.T) *Client {
	t.Helper()
	objs, types := map[string]string{}, map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.URL.Path
		switch r.Method {
		case http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			if strings.HasPrefix(r.Header.Get("X-Amz-Content-Sha256"), "STREAMING") {
				b = unchunk(b) // minio signs each chunk when the endpoint is plain http
			}
			objs[key], types[key] = string(b), r.Header.Get("Content-Type")
			w.Header().Set("ETag", `"e"`)
		case http.MethodHead, http.MethodGet:
			body, ok := objs[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", types[key])
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
			w.Header().Set("ETag", `"e"`)
			w.Header().Set("Last-Modified", "Mon, 01 Jan 2024 00:00:00 GMT")
			if r.Method == http.MethodGet {
				io.WriteString(w, body)
			}
		case http.MethodDelete:
			delete(objs, key)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(srv.Close)
	c, err := New(srv.URL, "auto", "k", "s", "media")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// unchunk decodes aws-chunked bodies: "<hex size>;chunk-signature=…\r\n<data>\r\n", ending with size 0.
func unchunk(b []byte) []byte {
	var out []byte
	for s := string(b); ; {
		head, rest, _ := strings.Cut(s, "\r\n")
		hex, _, _ := strings.Cut(head, ";")
		n, err := strconv.ParseInt(hex, 16, 64)
		if err != nil || n == 0 || int(n) > len(rest) {
			return out
		}
		out, s = append(out, rest[:n]...), strings.TrimPrefix(rest[n:], "\r\n")
	}
}

func TestPutGetDelete(t *testing.T) {
	c, ctx := fakeS3(t), context.Background()

	url, err := c.Put(ctx, "u1/a.png", "image/png", strings.NewReader("png"))
	if err != nil || url != "/media/u1/a.png" {
		t.Fatalf("put: %q %v", url, err)
	}
	f, err := c.Open(ctx, "u1/a.png")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(f)
	f.Close()
	if string(b) != "png" || f.ContentType != "image/png" {
		t.Fatalf("open: %q %q", b, f.ContentType)
	}
	if err := c.Delete(ctx, "u1/a.png"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(ctx, "u1/a.png"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete: want ErrNotFound, got %v", err)
	}
}
