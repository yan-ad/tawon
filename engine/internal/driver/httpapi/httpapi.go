// Package httpapi is the shared HTTP/JSON client for database engines that speak REST instead of a wire protocol.
package httpapi

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/types"
)

const (
	requestTimeout  = 60 * time.Second
	maxResponseSize = 64 << 20
	maxErrorBody    = 2 << 10
)

// StatusError reports a non-2xx response.
type StatusError struct {
	Engine string
	Code   int
	Body   string
}

func (e *StatusError) Error() string {
	if e.Body == "" {
		return fmt.Sprintf("%s: HTTP %d %s", e.Engine, e.Code, http.StatusText(e.Code))
	}
	return fmt.Sprintf("%s: HTTP %d: %s", e.Engine, e.Code, e.Body)
}

// HasStatus reports whether err is a StatusError with one of the given codes.
func HasStatus(err error, codes ...int) bool {
	var se *StatusError
	if !errors.As(err, &se) {
		return false
	}
	for _, c := range codes {
		if se.Code == c {
			return true
		}
	}
	return false
}

// Client sends requests to one server and attaches its credentials.
type Client struct {
	engine string
	base   *url.URL
	host   string // Host header override when tunneled
	header http.Header
	http   *http.Client

	// User, Password and Token hold the credentials found in the config or its URI.
	User, Password, Token string
}

// New builds a client from cfg. The URI wins over host and port, except that a tunneled
// connection always dials the tunnel, so an override URI cannot bypass it.
func New(engine string, cfg types.ConnectionConfig, defaultPort int) (*Client, error) {
	c := &Client{engine: engine, header: make(http.Header), User: strings.TrimSpace(cfg.Username), Password: cfg.Password}

	tlsConf, err := tlsConfig(cfg.TLS)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", engine, err)
	}

	port := cfg.Port
	if port == 0 {
		port = defaultPort
	}
	host := strings.TrimSpace(cfg.Host)
	if host == "" {
		host = "127.0.0.1"
	}
	direct := net.JoinHostPort(host, strconv.Itoa(port))

	if raw := strings.TrimSpace(cfg.URI); raw != "" {
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			// The parse error would repeat the URI, which can hold a password.
			return nil, fmt.Errorf("%s: invalid connection URI", engine)
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			return nil, fmt.Errorf("%s: connection URI must use http or https, got %q", engine, u.Scheme)
		}
		if u.User != nil {
			c.User = u.User.Username()
			if pw, ok := u.User.Password(); ok {
				c.Password = pw
			}
		}
		c.Token = u.Query().Get("authToken")
		c.base = &url.URL{Scheme: u.Scheme, Host: u.Host, Path: strings.TrimRight(u.Path, "/")}
		if cfg.SSH != nil && cfg.SSH.Enabled {
			c.host = u.Host
			tlsConf.ServerName = u.Hostname()
			c.base.Host = direct
		}
	} else {
		scheme := "http"
		if cfg.TLS != nil && cfg.TLS.Enabled {
			scheme = "https"
		}
		c.base = &url.URL{Scheme: scheme, Host: direct}
	}
	if c.Token == "" {
		c.Token = c.Password
	}

	c.http = &http.Client{
		Timeout: requestTimeout,
		Transport: &http.Transport{
			Proxy:               http.ProxyFromEnvironment,
			TLSClientConfig:     tlsConf,
			TLSHandshakeTimeout: 10 * time.Second,
			IdleConnTimeout:     90 * time.Second,
			ForceAttemptHTTP2:   true,
		},
		// Custom credential headers would follow a redirect to another host.
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if req.URL.Host != via[0].URL.Host || req.URL.Scheme != via[0].URL.Scheme {
				return errors.New("refusing to follow a redirect to another server")
			}
			return nil
		},
	}
	return c, nil
}

func tlsConfig(cfg *types.TLSConfig) (*tls.Config, error) {
	out := &tls.Config{MinVersion: tls.VersionTLS12}
	if cfg == nil {
		return out, nil
	}
	out.InsecureSkipVerify = cfg.SkipVerify //nolint:gosec // explicit per-connection user setting
	if cfg.CACertPath != "" {
		pem, err := os.ReadFile(cfg.CACertPath)
		if err != nil {
			return nil, fmt.Errorf("read CA certificate: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("no certificates found in %s", cfg.CACertPath)
		}
		out.RootCAs = pool
	}
	if cfg.ClientCertPath != "" || cfg.ClientKeyPath != "" {
		pair, err := tls.LoadX509KeyPair(cfg.ClientCertPath, cfg.ClientKeyPath)
		if err != nil {
			return nil, fmt.Errorf("load client certificate: %w", err)
		}
		out.Certificates = []tls.Certificate{pair}
	}
	return out, nil
}

// SetHeader adds a header to every request.
func (c *Client) SetHeader(key, value string) { c.header.Set(key, value) }

// UseBasicAuth sends the user and password with every request when either is set.
func (c *Client) UseBasicAuth() {
	if c.User == "" && c.Password == "" {
		return
	}
	req := http.Request{Header: make(http.Header)}
	req.SetBasicAuth(c.User, c.Password)
	c.header.Set("Authorization", req.Header.Get("Authorization"))
}

// Close releases idle connections.
func (c *Client) Close() error {
	c.http.CloseIdleConnections()
	return nil
}

// Do sends a request and returns the body. path is an escaped path with an optional query.
func (c *Client) Do(ctx context.Context, method, path string, header http.Header, body []byte) ([]byte, error) {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base.String()+path, r)
	if err != nil {
		return nil, fmt.Errorf("%s: build request: %w", c.engine, err)
	}
	if c.host != "" {
		req.Host = c.host
	}
	for _, h := range []http.Header{c.header, header} {
		for k, v := range h {
			req.Header[k] = v
		}
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", c.engine, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize+1))
	if err != nil {
		return nil, fmt.Errorf("%s: read response: %w", c.engine, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		msg := strings.TrimSpace(string(raw))
		if len(msg) > maxErrorBody {
			msg = strings.ToValidUTF8(msg[:maxErrorBody], "") + "…"
		}
		return nil, &StatusError{Engine: c.engine, Code: resp.StatusCode, Body: msg}
	}
	if len(raw) > maxResponseSize {
		return nil, fmt.Errorf("%s: response is larger than %d MiB, lower the row limit", c.engine, maxResponseSize>>20)
	}
	return raw, nil
}

// JSON sends in as JSON (when not nil) and decodes the response into out (when not nil).
func (c *Client) JSON(ctx context.Context, method, path string, in, out any) error {
	var (
		body   []byte
		header http.Header
	)
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("%s: encode request: %w", c.engine, err)
		}
		body = b
		header = http.Header{"Content-Type": {"application/json"}}
	}
	raw, err := c.Do(ctx, method, path, header, body)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err := Unmarshal(raw, out); err != nil {
		return fmt.Errorf("%s: decode response: %w", c.engine, err)
	}
	return nil
}

// Unmarshal decodes JSON and keeps numbers exact, so 64-bit ids survive.
func Unmarshal(raw []byte, out any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	return dec.Decode(out)
}

// ParseObject reads a console query that must be a single JSON object.
func ParseObject(engine, text, example string) (map[string]any, error) {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var out map[string]any
	if err := dec.Decode(&out); err != nil || out == nil {
		return nil, fmt.Errorf("%s queries are JSON objects, for example %s", engine, example)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: only one JSON object can run at a time", engine)
	}
	return out, nil
}

// Cell converts a decoded JSON value into a grid cell.
func Cell(v any, dbType string) types.CellValue {
	switch val := v.(type) {
	case json.Number:
		if i, err := strconv.ParseInt(val.String(), 10, 64); err == nil {
			return driver.ToCellValue(i, dbType)
		}
		if u, err := strconv.ParseUint(val.String(), 10, 64); err == nil {
			return driver.ToCellValue(u, dbType)
		}
		if f, err := val.Float64(); err == nil {
			return types.CellValue{Kind: types.CellFloat, Display: val.String(), Raw: f}
		}
		return types.CellValue{Kind: types.CellString, Display: val.String(), Raw: val.String()}
	case map[string]any, []any:
		return JSONCell(val)
	}
	return driver.ToCellValue(v, dbType)
}

// JSONCell renders v as a JSON cell.
func JSONCell(v any) types.CellValue {
	text, err := Encode(v)
	if err != nil {
		return types.CellValue{Kind: types.CellString, Display: fmt.Sprint(v)}
	}
	return types.CellValue{Kind: types.CellJSON, Display: text, Raw: text}
}

// Encode renders v as JSON for people to read, without escaping <, > and &.
func Encode(v any) (string, error) {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return strings.TrimSuffix(b.String(), "\n"), nil
}

// SortKey is one parsed ORDER BY term.
type SortKey struct {
	Column string
	Desc   bool
}

// ParseOrderBy reads `col [ASC|DESC], …` from the grid's ORDER BY field.
func ParseOrderBy(s string) ([]SortKey, error) {
	var out []SortKey
	for _, term := range strings.Split(s, ",") {
		term = strings.TrimSpace(term)
		if term == "" {
			continue
		}
		key := SortKey{Column: term}
		if i := strings.LastIndexAny(term, " \t"); i > 0 {
			switch strings.ToUpper(term[i+1:]) {
			case "DESC":
				key = SortKey{Column: strings.TrimSpace(term[:i]), Desc: true}
			case "ASC":
				key = SortKey{Column: strings.TrimSpace(term[:i])}
			}
		}
		key.Column = strings.Trim(key.Column, "\"`")
		if key.Column == "" || strings.ContainsAny(key.Column, " \t\"`") {
			return nil, fmt.Errorf("cannot read ORDER BY term %q, use: column DESC", term)
		}
		out = append(out, key)
	}
	return out, nil
}
