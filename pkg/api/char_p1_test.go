package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"crypto/tls"

	cblog "github.com/charmbracelet/log"
	appcontext "github.com/darksworm/argonaut/pkg/context"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
)

const p1BaseURL = "http://p1.invalid"

type p1RoundTrip func(*http.Request) (*http.Response, error)

func (f p1RoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// p1NetErr is a net.Error whose Timeout result the test picks.
type p1NetErr struct{ timeout bool }

func (e p1NetErr) Error() string   { return fmt.Sprintf("p1 net error (timeout=%v)", e.timeout) }
func (e p1NetErr) Timeout() bool   { return e.timeout }
func (e p1NetErr) Temporary() bool { return false }

// p1Body is a response body that records Close and can fail its reads.
type p1Body struct {
	r       io.Reader
	readErr error
	closed  bool
}

func (b *p1Body) Read(p []byte) (int, error) {
	if b.closed {
		return 0, errors.New("p1 body read after close")
	}
	if b.readErr != nil {
		return 0, b.readErr
	}
	return b.r.Read(p)
}

func (b *p1Body) Close() error {
	b.closed = true
	return nil
}

func p1NewBody(s string) *p1Body { return &p1Body{r: strings.NewReader(s)} }

func p1Response(status int, body *p1Body) *http.Response {
	h := http.Header{}
	h.Set("X-P1", "yes")
	return &http.Response{StatusCode: status, Header: h, Body: body}
}

// p1Wire records the request the client sent.
func p1Wire(r *http.Request) string {
	var b strings.Builder
	fmt.Fprintf(&b, "wire: %s %s\n", r.Method, r.URL.String())
	keys := make([]string, 0, len(r.Header))
	for k := range r.Header {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, "wire header: %s=%q\n", k, r.Header[k])
	}
	if r.Body == nil {
		b.WriteString("wire body: <nil>\n")
	} else {
		data, _ := io.ReadAll(r.Body)
		fmt.Fprintf(&b, "wire body: %q\n", data)
	}
	return b.String()
}

func p1CaptureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	old := cblog.Default()
	buf := &bytes.Buffer{}
	cblog.SetDefault(cblog.NewWithOptions(buf, cblog.Options{Level: cblog.DebugLevel}))
	t.Cleanup(func() { cblog.SetDefault(old) })
	return buf
}

func p1SetAPITimeout(t *testing.T, d time.Duration) {
	t.Helper()
	old := appcontext.DefaultTimeouts.API
	appcontext.DefaultTimeouts.API = d
	t.Cleanup(func() { appcontext.DefaultTimeouts.API = old })
}

var p1LongRun = regexp.MustCompile("x{40,}")

var p1ANSI = regexp.MustCompile("\x1b\\[[0-9;]*m")

// p1Plain drops colour codes, which the logger adds when CLICOLOR_FORCE is set.
func p1Plain(logs *bytes.Buffer) string {
	return p1ANSI.ReplaceAllString(logs.String(), "")
}

func p1Squash(s string) string {
	return p1LongRun.ReplaceAllStringFunc(s, func(m string) string {
		return fmt.Sprintf("x*%d", len(m))
	})
}

// p1DumpErr prints every field of an error except the timestamp.
func p1DumpErr(err error) string {
	if err == nil {
		return "err: <nil>\n"
	}
	var ae *apperrors.ArgonautError
	if !errors.As(err, &ae) || ae != err {
		return fmt.Sprintf("err: %T %v\n", err, err)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "err.Category: %s\n", ae.Category)
	fmt.Fprintf(&b, "err.Severity: %s\n", ae.Severity)
	fmt.Fprintf(&b, "err.Code: %s\n", ae.Code)
	fmt.Fprintf(&b, "err.Message: %q\n", ae.Message)
	fmt.Fprintf(&b, "err.Details: %q\n", p1Squash(ae.Details))
	fmt.Fprintf(&b, "err.Recoverable: %v\n", ae.Recoverable)
	fmt.Fprintf(&b, "err.UserAction: %q\n", ae.UserAction)
	if ae.Cause == nil {
		b.WriteString("err.Cause: <nil>\n")
	} else {
		fmt.Fprintf(&b, "err.Cause: %T %q\n", ae.Cause, ae.Cause.Error())
	}
	b.WriteString(p1DumpContext(ae.Context))
	return b.String()
}

func p1DumpContext(ctx map[string]interface{}) string {
	keys := make([]string, 0, len(ctx))
	for k := range ctx {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&b, "err.Context[%s]: %T %#v\n", k, ctx[k], ctx[k])
	}
	return b.String()
}

func p1Golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "snapshots", "char_p1_"+name+".golden")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden %s: %v (create it with UPDATE_GOLDEN=1)", path, err)
	}
	if string(want) != got {
		t.Errorf("golden %s differs\n--- want\n%s\n--- got\n%s", path, want, got)
	}
}

type p1ReqCase struct {
	name   string
	method string
	body   interface{}
	ctx    func(t *testing.T) context.Context
	rt     p1Handler
	base   string
}

func p1Background(*testing.T) context.Context { return context.Background() }

func p1Expired(t *testing.T) context.Context {
	ctx, cancel := context.WithDeadline(context.Background(), time.Unix(0, 0))
	t.Cleanup(cancel)
	return ctx
}

func p1Canceled(t *testing.T) context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

func p1Tagged(t *testing.T) context.Context {
	ctx, cancel := appcontext.WithMinAPITimeout(context.Background(), 12400*time.Millisecond)
	t.Cleanup(cancel)
	return ctx
}

func p1ExpiredTagged(t *testing.T) context.Context {
	old := appcontext.DefaultTimeouts.API
	appcontext.DefaultTimeouts.API = 30 * time.Millisecond
	ctx, cancel := appcontext.WithAPITimeout(context.Background())
	appcontext.DefaultTimeouts.API = old
	t.Cleanup(cancel)
	for ctx.Err() == nil {
		time.Sleep(time.Millisecond)
	}
	return ctx
}

func p1Reply(status int, body string, rec *strings.Builder) func(*testing.T, *http.Request, *strings.Builder) (*http.Response, error) {
	return func(t *testing.T, r *http.Request, rec *strings.Builder) (*http.Response, error) {
		rec.WriteString(p1Wire(r))
		b := p1NewBody(body)
		t.Cleanup(func() {
			if !b.closed {
				t.Errorf("response body was not closed")
			}
		})
		return p1Response(status, b), nil
	}
}

func p1Fail(err error) func(*testing.T, *http.Request, *strings.Builder) (*http.Response, error) {
	return func(t *testing.T, r *http.Request, rec *strings.Builder) (*http.Response, error) {
		rec.WriteString(p1Wire(r))
		return nil, err
	}
}

func p1ReqCases() []p1ReqCase {
	return append(p1ReqStatusCases(), p1ReqFailureCases()...)
}

func p1ReqStatusCases() []p1ReqCase {
	return []p1ReqCase{
		{name: "get ok, untagged ctx uses default timeout", method: "GET", ctx: p1Background, rt: p1Reply(200, `{"ok":true}`, nil)},
		{name: "post with body, tagged ctx rounds timeout", method: "POST", body: map[string]string{"a": "b"}, ctx: p1Tagged, rt: p1Reply(201, "created", nil)},
		{name: "put with body", method: "PUT", body: []int{1, 2}, ctx: p1Background, rt: p1Reply(200, "", nil)},
		{name: "status 399 is success", method: "PATCH", body: "s", ctx: p1Background, rt: p1Reply(399, "three-nine-nine", nil)},
		{name: "status 400 is error", method: "DELETE", ctx: p1Background, rt: p1Reply(400, "bad request", nil)},
		{name: "status 500 with argo json", method: "GET", ctx: p1Background, rt: p1Reply(500, `{"code":2,"message":"boom"}`, nil)},
		{name: "error body of 2048 bytes is logged whole", method: "GET", ctx: p1Background, rt: p1Reply(502, strings.Repeat("x", 2048), nil)},
		{name: "error body of 2049 bytes is truncated in the log", method: "GET", ctx: p1Background, rt: p1Reply(502, strings.Repeat("x", 2049), nil)},
	}
}

func p1ReqFailureCases() []p1ReqCase {
	return []p1ReqCase{
		{name: "marshal failure sends nothing", method: "POST", body: make(chan int), ctx: p1Background, rt: p1Fail(errors.New("must not be called"))},
		{name: "invalid method fails request creation", method: "BAD METHOD", ctx: p1Background, rt: p1Fail(errors.New("must not be called"))},
		{name: "invalid url fails request creation", method: "GET", base: "http://p1\x7f.invalid", ctx: p1Background, rt: p1Fail(errors.New("must not be called"))},
		{name: "deadline exceeded wins over a net timeout", method: "GET", ctx: p1Expired, rt: p1Fail(p1NetErr{timeout: true})},
		{name: "deadline exceeded with tagged ctx", method: "GET", ctx: p1ExpiredTagged, rt: p1Fail(errors.New("p1 deadline"))},
		{name: "canceled wins over a net timeout", method: "POST", ctx: p1Canceled, rt: p1Fail(p1NetErr{timeout: true})},
		{name: "net timeout from the transport", method: "GET", ctx: p1Tagged, rt: p1Fail(p1NetErr{timeout: true})},
		{name: "net error without timeout", method: "GET", ctx: p1Background, rt: p1Fail(p1NetErr{timeout: false})},
		{name: "plain transport error", method: "DELETE", ctx: p1Background, rt: p1Fail(errors.New("p1 connection refused"))},
		{name: "body read failure", method: "GET", ctx: p1Background, rt: func(t *testing.T, r *http.Request, rec *strings.Builder) (*http.Response, error) {
			rec.WriteString(p1Wire(r))
			b := &p1Body{readErr: errors.New("p1 read failed")}
			t.Cleanup(func() {
				if !b.closed {
					t.Errorf("response body was not closed")
				}
			})
			return p1Response(200, b), nil
		}},
	}
}

func p1RunRequest(t *testing.T, tc p1ReqCase) string {
	t.Helper()
	logs := p1CaptureLogs(t)
	rec := &strings.Builder{}
	c := &Client{
		baseURL:          p1Base(tc.base),
		token:            "p1-token",
		httpClient:       p1ClientFor(t, rec, tc.rt),
		streamHTTPClient: p1WrongClient(t, "request used the stream client"),
	}
	out, err := c.request(tc.ctx(t), tc.method, "/api/v1/p1?q=1", tc.body)
	var b strings.Builder
	fmt.Fprintf(&b, "=== %s\n", tc.name)
	b.WriteString(rec.String())
	if out == nil {
		b.WriteString("result: <nil>\n")
	} else {
		fmt.Fprintf(&b, "result: %q\n", out)
	}
	b.WriteString(p1DumpErr(err))
	fmt.Fprintf(&b, "logs:\n%s\n", p1Squash(p1Plain(logs)))
	return b.String()
}

func p1Base(base string) string {
	if base != "" {
		return base
	}
	return p1BaseURL
}

type p1Handler func(t *testing.T, r *http.Request, rec *strings.Builder) (*http.Response, error)

func p1ClientFor(t *testing.T, rec *strings.Builder, h p1Handler) *http.Client {
	return &http.Client{Transport: p1RoundTrip(func(r *http.Request) (*http.Response, error) {
		return h(t, r, rec)
	})}
}

func p1WrongClient(t *testing.T, msg string) *http.Client {
	return &http.Client{Transport: p1RoundTrip(func(r *http.Request) (*http.Response, error) {
		t.Error(msg)
		return nil, errors.New("wrong client")
	})}
}

func TestChar_P1_Request(t *testing.T) {
	p1SetAPITimeout(t, 7*time.Second)
	var all strings.Builder
	for _, tc := range p1ReqCases() {
		t.Run(tc.name, func(t *testing.T) {
			all.WriteString(p1RunRequest(t, tc))
		})
	}
	p1Golden(t, "request", all.String())
}

type p1StreamCase struct {
	name string
	base string
	ctx  func(t *testing.T) context.Context
	rt   p1Handler
}

func p1StreamCases() []p1StreamCase {
	return []p1StreamCase{
		{name: "ok returns open body and headers", ctx: p1Background, rt: func(t *testing.T, r *http.Request, rec *strings.Builder) (*http.Response, error) {
			rec.WriteString(p1Wire(r))
			return p1Response(200, p1NewBody("data: one\n\n")), nil
		}},
		{name: "status 399 returns the stream", ctx: p1Background, rt: func(t *testing.T, r *http.Request, rec *strings.Builder) (*http.Response, error) {
			rec.WriteString(p1Wire(r))
			return p1Response(399, p1NewBody("data: 399\n\n")), nil
		}},
		{name: "status 400 maps the error and closes the body", ctx: p1Background, rt: p1Reply(400, "nope", nil)},
		{name: "status 401 with argo json", ctx: p1Background, rt: p1Reply(401, `{"error":"token expired"}`, nil)},
		{name: "invalid url fails request creation", base: "http://p1\x7f.invalid", ctx: p1Background, rt: p1Fail(errors.New("must not be called"))},
		{name: "deadline exceeded", ctx: p1Expired, rt: p1Fail(p1NetErr{timeout: true})},
		{name: "canceled", ctx: p1Canceled, rt: p1Fail(p1NetErr{timeout: true})},
		{name: "transport error", ctx: p1Background, rt: p1Fail(errors.New("p1 connection refused"))},
		{name: "net timeout without ctx error", ctx: p1Background, rt: p1Fail(p1NetErr{timeout: true})},
	}
}

func p1RunStream(t *testing.T, tc p1StreamCase) string {
	t.Helper()
	logs := p1CaptureLogs(t)
	rec := &strings.Builder{}
	c := &Client{
		baseURL:          p1Base(tc.base),
		token:            "p1-token",
		grpcWebRootPath:  "/root/",
		httpClient:       p1WrongClient(t, "stream used the request client"),
		streamHTTPClient: p1ClientFor(t, rec, tc.rt),
	}
	resp, err := c.Stream(tc.ctx(t), "/api/v1/stream?watch=1")
	var b strings.Builder
	fmt.Fprintf(&b, "=== %s\n", tc.name)
	b.WriteString(rec.String())
	b.WriteString(p1DumpStream(resp))
	b.WriteString(p1DumpErr(err))
	fmt.Fprintf(&b, "logs:\n%s\n", p1Plain(logs))
	return b.String()
}

func p1DumpStream(resp *StreamResponse) string {
	if resp == nil {
		return "stream: <nil>\n"
	}
	defer resp.Body.Close()
	data, readErr := io.ReadAll(resp.Body)
	return fmt.Sprintf("stream body: %q (read error: %v)\nstream headers: %v\n", data, readErr, resp.Headers)
}

func TestChar_P1_Stream(t *testing.T) {
	var all strings.Builder
	for _, tc := range p1StreamCases() {
		t.Run(tc.name, func(t *testing.T) {
			all.WriteString(p1RunStream(t, tc))
		})
	}
	p1Golden(t, "stream", all.String())
}

func TestChar_P1_CreateAPIError(t *testing.T) {
	statuses := []int{400, 401, 403, 404, 409, 418, 429, 499, 500, 502, 503, 504, 505}
	bodies := []struct{ name, body string }{
		{"empty", ""},
		{"argo message", `{"code":7,"error":"err text","message":"msg text"}`},
		{"argo error only", `{"code":16,"error":"only error"}`},
		{"json without message or error", `{"code":3}`},
		{"raw unauthorized", "Request Unauthorized here"},
		{"raw invalid token", "INVALID TOKEN"},
		{"raw authentication", "authentication needed"},
		{"raw other", "plain failure"},
		{"raw unauthorized 499 bytes", "unauthorized" + strings.Repeat("x", 487)},
		{"raw unauthorized 500 bytes", "unauthorized" + strings.Repeat("x", 488)},
		{"argo message with auth words", `{"message":"unauthorized: invalid token"}`},
		{"json without message but with auth words", `{"code":16,"detail":"authentication"}`},
	}
	c := &Client{baseURL: p1BaseURL}
	var all strings.Builder
	for _, status := range statuses {
		for _, body := range bodies {
			logs := p1CaptureLogs(t)
			err := c.createAPIError(status, body.body, p1BaseURL+"/u")
			fmt.Fprintf(&all, "=== %d %s\n", status, body.name)
			all.WriteString(p1DumpErr(err))
			fmt.Fprintf(&all, "logs:\n%s\n", p1Plain(logs))
		}
	}
	p1Golden(t, "create_api_error", all.String())
}

func p1DumpTransport(rt http.RoundTripper) string {
	tr, ok := rt.(*http.Transport)
	if !ok {
		return fmt.Sprintf("transport: %T", rt)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "transport: *http.Transport dial=%v tlsHandshake=%v responseHeader=%v idleConn=%v maxIdle=%d maxIdlePerHost=%d",
		tr.DialContext != nil, tr.TLSHandshakeTimeout, tr.ResponseHeaderTimeout, tr.IdleConnTimeout, tr.MaxIdleConns, tr.MaxIdleConnsPerHost)
	if tr.TLSClientConfig == nil {
		b.WriteString(" tls=<nil>")
	} else {
		fmt.Fprintf(&b, " tls.insecure=%v tls.serverName=%q", tr.TLSClientConfig.InsecureSkipVerify, tr.TLSClientConfig.ServerName)
	}
	return b.String()
}

type p1Custom struct {
	client *http.Client
	tr     *http.Transport
	tls    *tls.Config
}

func p1CustomClientWithTLS(t *testing.T) p1Custom {
	c := p1CustomClient(t)
	c.tls = &tls.Config{ServerName: "p1.custom"}
	c.tr.TLSClientConfig = c.tls
	return c
}

func p1CustomClient(t *testing.T) p1Custom {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	tr := &http.Transport{ResponseHeaderTimeout: 7 * time.Second, TLSHandshakeTimeout: 3 * time.Second, MaxIdleConns: 4}
	return p1Custom{
		client: &http.Client{
			Transport:     tr,
			Jar:           jar,
			Timeout:       11 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return nil },
		},
		tr: tr,
	}
}

func p1DumpClient(c *Client, custom p1Custom) string {
	var b strings.Builder
	fmt.Fprintf(&b, "fields: baseURL=%q token=%q insecure=%v grpcWebRootPath=%q\n", c.baseURL, c.token, c.insecure, c.grpcWebRootPath)
	h := c.httpClient
	fmt.Fprintf(&b, "http: timeout=%v jar=%v checkRedirect=%v sameAsCustom=%v\n", h.Timeout, h.Jar != nil, h.CheckRedirect != nil, custom.client != nil && h == custom.client)
	fmt.Fprintf(&b, "http %s\n", p1DumpTransport(h.Transport))
	s := c.streamHTTPClient
	fmt.Fprintf(&b, "stream: timeout=%v jar=%v checkRedirect=%v\n", s.Timeout, s.Jar != nil, s.CheckRedirect != nil)
	fmt.Fprintf(&b, "stream %s\n", p1DumpTransport(s.Transport))
	fmt.Fprintf(&b, "identity: streamSameAsHTTP=%v", s.Transport == h.Transport)
	if custom.tr != nil {
		fmt.Fprintf(&b, " httpTransportIsCustom=%v streamTransportIsCustom=%v", h.Transport == http.RoundTripper(custom.tr), s.Transport == http.RoundTripper(custom.tr))
		fmt.Fprintf(&b, " custom.tls=%v", custom.tr.TLSClientConfig != nil)
		if custom.tls != nil {
			ht, _ := h.Transport.(*http.Transport)
			fmt.Fprintf(&b, " custom.tls.insecure=%v httpTLSIsCustom=%v", custom.tls.InsecureSkipVerify, ht != nil && ht.TLSClientConfig == custom.tls)
		}
		fmt.Fprintf(&b, " custom.responseHeader=%v", custom.tr.ResponseHeaderTimeout)
	}
	b.WriteString("\n")
	return b.String()
}

type p1ClientSetup struct {
	name     string
	insecure bool
	custom   func(t *testing.T) p1Custom
}

func p1NoCustomClient(*testing.T) p1Custom { return p1Custom{} }

// p1CustomClientWithoutHTTP2 sets an empty TLSNextProto map: that turns off
// HTTP/2, so Transport.Clone keeps a nil TLS config instead of filling one in.
func p1CustomClientWithoutHTTP2(t *testing.T) p1Custom {
	c := p1CustomClient(t)
	c.tr.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
	return c
}

func p1CustomRoundTripper(*testing.T) p1Custom {
	rt := p1RoundTrip(func(*http.Request) (*http.Response, error) { return nil, nil })
	return p1Custom{client: &http.Client{Transport: rt, Timeout: 5 * time.Second}}
}

func p1NewClientSetups() []p1ClientSetup {
	none, withTLS, withoutTLS := p1NoCustomClient, p1CustomClientWithTLS, p1CustomClient
	noH2, otherRT := p1CustomClientWithoutHTTP2, p1CustomRoundTripper
	return []p1ClientSetup{
		{"default secure", false, none},
		{"default insecure", true, none},
		{"custom transport with tls, secure", false, withTLS},
		{"custom transport with tls, insecure", true, withTLS},
		{"custom transport without tls, secure", false, withoutTLS},
		{"custom transport without tls, insecure", true, withoutTLS},
		{"custom transport without http2 or tls, secure", false, noH2},
		{"custom transport without http2 or tls, insecure", true, noH2},
		{"custom non-transport round tripper, secure", false, otherRT},
		{"custom non-transport round tripper, insecure", true, otherRT},
	}
}

func TestChar_P1_NewClient(t *testing.T) {
	old := customHTTPClient
	t.Cleanup(func() { customHTTPClient = old })
	var all strings.Builder
	for _, s := range p1NewClientSetups() {
		custom := s.custom(t)
		customHTTPClient = custom.client
		c := NewClient(&model.Server{BaseURL: "https://p1.example", Token: "tok", Insecure: s.insecure, GrpcWebRootPath: "/grpc"})
		fmt.Fprintf(&all, "=== %s\n%s\n", s.name, p1DumpClient(c, custom))
	}
	p1Golden(t, "new_client", all.String())
}
