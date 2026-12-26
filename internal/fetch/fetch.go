// Package fetch downloads pages and images from addresses the user supplied.
package fetch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/net/html/charset"

	"keeptrack/internal/detect"
)

const (
	maxPageBytes  = 4 << 20
	maxImageBytes = 15 << 20
	userAgent     = "Mozilla/5.0 (compatible; KeepTrack/1.0; self-hosted progress library)"
)

// ErrBlockedAddress is returned for addresses inside the server's own network.
var ErrBlockedAddress = errors.New("address is on a private network")

// Client fetches public web addresses.
type Client struct{ http *http.Client }

// New returns a client that refuses private and local addresses unless allowPrivate is set.
func New(allowPrivate bool) *Client {
	dialer := &net.Dialer{Timeout: 8 * time.Second}
	tr := &http.Transport{
		MaxIdleConns: 20, IdleConnTimeout: 60 * time.Second,
		TLSHandshakeTimeout: 8 * time.Second, ResponseHeaderTimeout: 12 * time.Second,
		ForceAttemptHTTP2: true,
	}
	if allowPrivate {
		tr.Proxy = http.ProxyFromEnvironment
	} else {
		// Checked after DNS resolution, so a public name cannot point inwards.
		dialer.Control = func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil {
				return err
			}
			if !isPublic(ap.Addr()) {
				return ErrBlockedAddress
			}
			return nil
		}
	}
	tr.DialContext = dialer.DialContext
	return &Client{http: &http.Client{Transport: tr, Timeout: 20 * time.Second, CheckRedirect: redirect}}
}

// redirect follows up to ten redirects. Go hands the Referer on to wherever they lead, so it is dropped on another site.
func redirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if !sameSite(req.URL.String(), req.Header.Get("Referer")) {
		req.Header.Del("Referer")
	}
	return nil
}

func sameSite(a, b string) bool {
	site := detect.Site(a)
	return site != "" && site == detect.Site(b)
}

var reserved = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("2002::/16"),
}

func isPublic(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() {
		return false
	}
	for _, p := range reserved {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// ValidURL accepts absolute http and https addresses only.
func ValidURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil, errors.New("enter a full address that starts with http:// or https://")
	}
	return u, nil
}

func (c *Client) get(ctx context.Context, raw, accept, referer string) (*http.Response, error) {
	u, err := ValidURL(raw)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", accept)
	req.Header.Set("Accept-Language", "en,*;q=0.5")
	if sameSite(raw, referer) {
		req.Header.Set("Referer", referer)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s answered %s", u.Hostname(), resp.Status)
	}
	return resp, nil
}

// Page downloads a page and collects what detect needs.
func (c *Client) Page(ctx context.Context, raw string) (detect.Page, error) {
	resp, err := c.get(ctx, raw, "text/html,application/xhtml+xml;q=0.9,*/*;q=0.1", "")
	if err != nil {
		return detect.Page{URL: raw}, err
	}
	defer resp.Body.Close()
	ct := resp.Header.Get("Content-Type")
	if mt, _, _ := mime.ParseMediaType(ct); mt != "text/html" && mt != "application/xhtml+xml" {
		return detect.Page{URL: raw}, fmt.Errorf("not a web page (%s)", mt)
	}
	r, err := charset.NewReader(io.LimitReader(resp.Body, maxPageBytes), ct)
	if err != nil {
		return detect.Page{URL: raw}, err
	}
	p, err := parsePage(r, resp.Request.URL)
	p.URL = raw
	return p, err
}

func parsePage(r io.Reader, base *url.URL) (detect.Page, error) {
	var p detect.Page
	root, err := html.Parse(r)
	if err != nil {
		return p, err
	}
	for n := range root.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		switch n.DataAtom {
		case atom.Title:
			if p.Title == "" && (n.Parent == nil || n.Parent.DataAtom != atom.Svg) {
				p.Title = text(n)
			}
		case atom.H1:
			if p.Heading == "" {
				p.Heading = text(n)
			}
		case atom.Meta:
			name, content := attr(n, "property"), attr(n, "content")
			if name == "" {
				name = attr(n, "name")
			}
			set := func(dst *string) {
				if *dst == "" {
					*dst = content
				}
			}
			switch strings.ToLower(name) {
			case "og:title":
				set(&p.OGTitle)
			case "og:type":
				set(&p.OGType)
			case "og:image", "og:image:secure_url", "twitter:image":
				set(&p.OGImage)
			case "og:description", "description":
				set(&p.OGDescription)
			case "og:site_name":
				set(&p.SiteName)
			}
		case atom.Script:
			if strings.EqualFold(attr(n, "type"), "application/ld+json") && n.FirstChild != nil {
				if raw := []byte(strings.TrimSpace(n.FirstChild.Data)); json.Valid(raw) {
					p.JSONLD = append(p.JSONLD, raw)
				}
			}
		}
	}
	if p.OGImage != "" {
		if ref, err := base.Parse(p.OGImage); err == nil {
			p.OGImage = ref.String()
		}
	}
	return p, nil
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return strings.TrimSpace(a.Val)
		}
	}
	return ""
}

func text(n *html.Node) string {
	var b strings.Builder
	for d := range n.Descendants() {
		if d.Type == html.TextNode {
			b.WriteString(d.Data)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// Image downloads an image and returns its bytes and file extension. Some sites give their images
// only to their own pages, so they are told the page that shows it. Nobody else learns of that page.
func (c *Client) Image(ctx context.Context, raw, referer string) ([]byte, string, error) {
	resp, err := c.get(ctx, raw, "image/avif,image/webp,image/png,image/jpeg,image/*;q=0.8", referer)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	return ReadImage(resp.Body)
}

// ReadImage reads and identifies an image by its content, not its name.
func ReadImage(r io.Reader) ([]byte, string, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxImageBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > maxImageBytes {
		return nil, "", errors.New("the image is larger than 15 MB")
	}
	switch http.DetectContentType(data) {
	case "image/jpeg":
		return data, "jpg", nil
	case "image/png":
		return data, "png", nil
	case "image/webp":
		return data, "webp", nil
	case "image/gif":
		return data, "gif", nil
	}
	if len(data) > 12 && bytes.Equal(data[4:12], []byte("ftypavif")) {
		return data, "avif", nil
	}
	return nil, "", errors.New("the file is not a JPEG, PNG, WebP, GIF or AVIF image")
}
