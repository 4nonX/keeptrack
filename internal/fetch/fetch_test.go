package fetch

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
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

func TestRefererStaysOnItsSite(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("Referer"))
		if to := r.FormValue("to"); to != "" {
			http.Redirect(w, r, to, http.StatusFound)
			return
		}
		w.Write([]byte("\x89PNG\r\n\x1a\n0000"))
	}))
	defer srv.Close()
	other := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	page := srv.URL + "/watch/some-show/episode-7"
	for _, c := range []struct {
		name, image string
		want        []string
	}{
		{"the site's own image", srv.URL + "/a.png", []string{page}},
		{"an image from elsewhere", other + "/a.png", []string{""}},
		{"a redirect to elsewhere", srv.URL + "/a.png?to=" + other + "/b.png", []string{page, ""}},
	} {
		got = nil
		if _, _, err := New(true).Image(context.Background(), c.image, page); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
