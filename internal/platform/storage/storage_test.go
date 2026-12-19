package storage

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDelete(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Method + " " + r.URL.Path
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	c, err := New(srv.URL, "auto", "k", "s", "media")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Delete(context.Background(), "u1/a.png"); err != nil || got != "DELETE /media/u1/a.png" {
		t.Fatalf("delete: %q %v", got, err)
	}

	none, _ := New("", "", "", "", "")
	if err := none.Delete(context.Background(), "u1/a.png"); !errors.Is(err, errNoBucket) {
		t.Fatalf("no bucket: %v", err)
	}
}
