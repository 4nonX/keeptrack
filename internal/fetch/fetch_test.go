package fetch

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestPrivateAddressesAreRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<title>secret</title>"))
	}))
	defer srv.Close()
	if _, err := New(false).Page(context.Background(), srv.URL); !errors.Is(err, ErrBlockedAddress) {
		t.Fatalf("want ErrBlockedAddress, got %v", err)
	}
	p, err := New(true).Page(context.Background(), srv.URL)
	if err != nil || p.Title != "secret" {
		t.Fatalf("got %q, %v", p.Title, err)
	}
	if _, err := New(true).Page(context.Background(), "file:///etc/passwd"); err == nil {
		t.Fatal("file addresses must be refused")
	}
}

func TestIsPublic(t *testing.T) {
	for a, want := range map[string]bool{
		"8.8.8.8": true, "10.0.0.1": false, "192.168.1.4": false, "169.254.169.254": false, "127.0.0.1": false,
		"100.64.1.1": false, "::1": false, "fd00::1": false, "::ffff:10.0.0.1": false, "2606:4700::1111": true, "0.0.0.0": false,
	} {
		if got := isPublic(netip.MustParseAddr(a)); got != want {
			t.Errorf("isPublic(%s) = %v", a, got)
		}
	}
}

func TestReadsPageMetadata(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<head><title>A  B</title><meta property="og:image" content="/i.jpg"><meta property="og:title" content="A &amp; B">
<script type="application/ld+json">{"@type":"Movie","name":"A"}</script></head><h1>Head <b>ing</b></h1>`))
	}))
	defer srv.Close()
	p, err := New(true).Page(context.Background(), srv.URL+"/x")
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "A B" || p.OGTitle != "A & B" || p.OGImage != srv.URL+"/i.jpg" || len(p.JSONLD) != 1 || p.Heading != "Head ing" {
		t.Fatalf("%+v", p)
	}
}
