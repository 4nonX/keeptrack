package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
)

func TestVisitorBehindAProxy(t *testing.T) {
	proxies, err := ParseProxies("10.0.0.1, 172.18.0.0/16 fd00::/8")
	if err != nil || len(proxies) != 3 {
		t.Fatalf("%v %v", proxies, err)
	}
	s := &Server{proxies: proxies}
	for _, c := range []struct {
		name, from string
		forwarded  []string
		want       string
	}{
		{"nobody in between", "203.0.113.9:1000", nil, "203.0.113.9"},
		{"a visitor who makes up the header", "203.0.113.9:1000", []string{"1.2.3.4"}, "203.0.113.9"},
		{"one proxy", "172.18.0.5:1000", []string{"203.0.113.9"}, "203.0.113.9"},
		{"a made-up part in front", "172.18.0.5:1000", []string{"1.2.3.4, 203.0.113.9"}, "203.0.113.9"},
		{"two proxies", "172.18.0.5:1000", []string{"1.2.3.4", "203.0.113.9, 10.0.0.1"}, "203.0.113.9"},
		{"a proxy that says nothing", "172.18.0.5:1000", nil, "172.18.0.5"},
		{"nonsense", "172.18.0.5:1000", []string{"unknown"}, "172.18.0.5"},
		{"IPv4 inside of IPv6", "[::ffff:172.18.0.5]:1000", []string{"2001:db8::1"}, "2001:db8::1"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.from
		r.Header["X-Forwarded-For"] = c.forwarded
		if got := s.clientIP(r); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	for _, bad := range []string{"traefik", "10.0.0.0/99"} {
		if _, err := ParseProxies(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestOthersCannotLockSomebodyOut(t *testing.T) {
	c := setup(t)
	code, err := c.server.SetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := c.do("POST", "/api/v1/setup", map[string]string{"username": "sam", "password": "correct horse", "code": code}); got != 200 {
		t.Fatal(got)
	}
	proxies, err := ParseProxies("127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	c.server.TrustProxies(proxies)
	c.http.Transport = visitor("198.51.100.7")
	for range 11 {
		c.do("POST", "/api/v1/login", map[string]string{"username": "sam", "password": "a guess"})
	}
	if got, _ := c.do("POST", "/api/v1/login", map[string]string{"username": "sam", "password": "correct horse"}); got != 429 {
		t.Fatalf("the one who guesses: %d", got)
	}
	c.http.Transport = visitor("203.0.113.9")
	if got, _ := c.do("POST", "/api/v1/login", map[string]string{"username": "sam", "password": "correct horse"}); got != 200 {
		t.Fatalf("the owner: %d", got)
	}
}

// visitor sends requests as a reverse proxy does for somebody at this address.
type visitor string

func (v visitor) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("X-Forwarded-For", string(v))
	return http.DefaultTransport.RoundTrip(r)
}

func TestFewPasswordChecksAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// A bubble needs channels of its own.
		before := checking
		checking = make(chan struct{}, passwordChecks)
		defer func() { checking = before }()
		for range passwordChecks {
			checking <- struct{}{}
		}
		if _, err := verify(context.Background(), nobodysHash, "x"); !errors.Is(err, errBusy) {
			t.Fatalf("one more was let in: %v", err)
		}
		<-checking
		if _, err := verify(context.Background(), nobodysHash, "x"); err != nil {
			t.Fatalf("a free turn was not used: %v", err)
		}
		if len(checking) != passwordChecks-1 {
			t.Fatal("a turn was not given back")
		}
	})
}
