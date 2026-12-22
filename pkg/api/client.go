package api

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	cblog "github.com/charmbracelet/log"
	appcontext "github.com/darksworm/argonaut/pkg/context"
	apperrors "github.com/darksworm/argonaut/pkg/errors"
	"github.com/darksworm/argonaut/pkg/model"
	"github.com/darksworm/argonaut/pkg/retry"
)

type Client struct {
	baseURL          string
	token            string
	httpClient       *http.Client
	streamHTTPClient *http.Client
	insecure         bool
	grpcWebRootPath  string
}

var customHTTPClient *http.Client

func SetHTTPClient(client *http.Client) {
	customHTTPClient = client
}

func NewClient(server *model.Server) *Client {
	var httpClient *http.Client

	if customHTTPClient != nil {
		httpClient = newCustomRequestClient(server)
	} else {
		httpClient = newDefaultRequestClient(server)
	}

	return &Client{
		baseURL:          server.BaseURL,
		token:            server.Token,
		httpClient:       httpClient,
		streamHTTPClient: newStreamHTTPClient(server, httpClient),
		insecure:         server.Insecure,
		grpcWebRootPath:  server.GrpcWebRootPath,
	}
}

func newCustomRequestClient(server *model.Server) *http.Client {
	httpClient := &http.Client{
		Transport:     customHTTPClient.Transport,
		CheckRedirect: customHTTPClient.CheckRedirect,
		Jar:           customHTTPClient.Jar,
		Timeout:       customHTTPClient.Timeout,
	}

	if server.Insecure {
		if transport, ok := httpClient.Transport.(*http.Transport); ok {
			httpClient.Transport = insecureTransportClone(transport)
		}
	}
	return httpClient
}

func insecureTransportClone(transport *http.Transport) *http.Transport {
	clonedTransport := transport.Clone()
	if clonedTransport.TLSClientConfig == nil {
		clonedTransport.TLSClientConfig = &tls.Config{}
	} else {
		clonedTLSConfig := clonedTransport.TLSClientConfig.Clone()
		clonedTransport.TLSClientConfig = clonedTLSConfig
	}
	clonedTransport.TLSClientConfig.InsecureSkipVerify = true
	return clonedTransport
}

func newDefaultRequestClient(server *model.Server) *http.Client {
	transport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		IdleConnTimeout:       30 * time.Second,
		MaxIdleConns:          10,
		MaxIdleConnsPerHost:   2,
	}

	if server.Insecure {
		transport.TLSClientConfig = &tls.Config{
			InsecureSkipVerify: true,
		}
	}

	return &http.Client{
		Transport: transport,
	}
}

func newStreamHTTPClient(server *model.Server, httpClient *http.Client) *http.Client {
	streamTransport := newDefaultStreamTransport(server)
	if customHTTPClient != nil {
		if transport, ok := httpClient.Transport.(*http.Transport); ok {
			streamTransport = transport.Clone()
			streamTransport.ResponseHeaderTimeout = 0
		}
	}
	return &http.Client{
		Transport: streamTransport,
	}
}

func newDefaultStreamTransport(server *model.Server) *http.Transport {
	streamTransport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
		IdleConnTimeout:     30 * time.Second,
		MaxIdleConns:        10,
		MaxIdleConnsPerHost: 2,
	}
	if server.Insecure {
		streamTransport.TLSClientConfig = &tls.Config{
			InsecureSkipVerify: true,
		}
	}
	return streamTransport
}

func sanitizeURL(rawURL string) string {
	if u, err := url.Parse(rawURL); err == nil && u.User != nil {
		u.User = nil
		return u.String()
	}
	return rawURL
}

func (c *Client) buildURL(path string) string {
	if c.grpcWebRootPath != "" {
		rootPath := strings.TrimRight(strings.TrimLeft(c.grpcWebRootPath, "/"), "/")
		return fmt.Sprintf("%s/%s%s", c.baseURL, rootPath, path)
	}
	return c.baseURL + path
}

// Get performs a GET request with retry logic.
// Callers are responsible for setting a timeout on ctx (e.g. via appcontext.WithAPITimeout
// or WithMinAPITimeout). Do not add a timeout here — it would undercut WithMinAPITimeout
// callers that need a longer deadline for slow operations like diffs and rollbacks.
func (c *Client) Get(ctx context.Context, path string) ([]byte, error) {
	var result []byte
	err := retry.RetryNetworkOperation(ctx, fmt.Sprintf("GET %s", path), func(attempt int) error {
		var opErr error
		result, opErr = c.request(ctx, "GET", path, nil)
		return opErr
	})

	return result, err
}

func (c *Client) Post(ctx context.Context, path string, body interface{}) ([]byte, error) {
	return c.request(ctx, "POST", path, body)
}

func (c *Client) Put(ctx context.Context, path string, body interface{}) ([]byte, error) {
	return c.request(ctx, "PUT", path, body)
}

func (c *Client) Patch(ctx context.Context, path string, body interface{}) ([]byte, error) {
	return c.request(ctx, "PATCH", path, body)
}

func (c *Client) Delete(ctx context.Context, path string) ([]byte, error) {
	return c.request(ctx, "DELETE", path, nil)
}

func (c *Client) Stream(ctx context.Context, path string) (*StreamResponse, error) {
	url := c.buildURL(path)

	req, err := c.newStreamRequest(ctx, url)
	if err != nil {
		return nil, err
	}

	cblog.With("component", "api", "op", "stream").Debug("Making stream request",
		"method", "GET",
		"url", sanitizeURL(url),
		"type", "SSE",
	)

	resp, err := c.streamHTTPClient.Do(req)
	if err != nil {
		return nil, streamDoError(ctx, url, err)
	}

	if resp.StatusCode >= 400 {
		return nil, c.streamStatusError(resp, url, path)
	}

	return &StreamResponse{
		Body:    resp.Body,
		Headers: resp.Header,
	}, nil
}

func (c *Client) newStreamRequest(ctx context.Context, url string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, apperrors.Wrap(err, apperrors.ErrorNetwork, "REQUEST_CREATE_FAILED",
			"Failed to create stream request").
			WithContext("url", url).
			WithUserAction("Check the server URL and try again")
	}

	c.authorize(req)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Cache-Control", "no-cache")
	return req, nil
}

func (c *Client) authorize(req *http.Request) {
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
}

func (c *Client) streamStatusError(resp *http.Response, url, path string) *apperrors.ArgonautError {
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	return c.createAPIError(resp.StatusCode, string(body), url).
		WithContext("method", "GET").
		WithContext("path", path)
}

func streamDoError(ctx context.Context, url string, err error) *apperrors.ArgonautError {
	if timeoutErr := appcontext.HandleTimeout(ctx, appcontext.OpStream); timeoutErr != nil {
		return timeoutErr.WithContext("url", url)
	}

	cblog.With("component", "api", "op", "http").Warn("HTTP request failed",
		"method", "GET",
		"url", sanitizeURL(url),
		"error", err.Error(),
	)

	return apperrors.Wrap(err, apperrors.ErrorNetwork, "STREAM_REQUEST_FAILED",
		fmt.Sprintf("Stream request failed: %v", err)).
		WithContext("url", url).
		AsRecoverable().
		WithUserAction("Check your network connection and ArgoCD server status")
}

type requestTarget struct {
	method  string
	path    string
	url     string
	timeout string
}

func (c *Client) request(ctx context.Context, method, path string, body interface{}) ([]byte, error) {
	target := requestTarget{
		method:  method,
		path:    path,
		timeout: requestTimeoutString(ctx),
		url:     c.buildURL(path),
	}

	req, err := c.newJSONRequest(ctx, target, body)
	if err != nil {
		return nil, err
	}

	cblog.With("component", "api", "op", "http").Debug("Making HTTP request",
		"method", method,
		"url", sanitizeURL(target.url),
		"timeout", target.timeout,
	)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, requestDoError(ctx, target, err)
	}
	defer resp.Body.Close()

	return c.readResponse(resp, target)
}

// requestTimeoutString retrieves the original timeout duration for accurate error messages.
// Uses the value stored by WithAPITimeout/WithMinAPITimeout at context
// creation time, avoiding time.Until(deadline) which drifts on retries.
func requestTimeoutString(ctx context.Context) string {
	if d, ok := appcontext.GetTimeoutDuration(ctx); ok {
		return d.Round(time.Second).String()
	}
	return appcontext.DefaultTimeouts.API.String()
}

func (c *Client) newJSONRequest(ctx context.Context, target requestTarget, body interface{}) (*http.Request, error) {
	reqBody, err := marshalRequestBody(target, body)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, target.method, target.url, reqBody)
	if err != nil {
		return nil, apperrors.Wrap(err, apperrors.ErrorNetwork, "REQUEST_CREATE_FAILED",
			"Failed to create HTTP request").
			WithContext("method", target.method).
			WithContext("url", target.url).
			WithUserAction("Check the server URL and try again")
	}

	c.authorize(req)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	return req, nil
}

func marshalRequestBody(target requestTarget, body interface{}) (io.Reader, error) {
	if body == nil {
		return nil, nil
	}
	jsonData, err := json.Marshal(body)
	if err != nil {
		return nil, apperrors.Wrap(err, apperrors.ErrorValidation, "JSON_MARSHAL_FAILED",
			"Failed to marshal request body").
			WithContext("method", target.method).
			WithContext("path", target.path).
			WithUserAction("Check the request data format")
	}
	return bytes.NewReader(jsonData), nil
}

func requestDoError(ctx context.Context, target requestTarget, err error) *apperrors.ArgonautError {
	if ctx.Err() == context.DeadlineExceeded {
		return requestTimeoutError(target, err)
	}

	if ctx.Err() == context.Canceled {
		return requestCanceledError(target, err)
	}

	if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
		return networkTimeoutError(target, err)
	}

	return requestFailedError(target, err)
}

func requestTimeoutError(target requestTarget, err error) *apperrors.ArgonautError {
	cblog.With("component", "api", "op", "http").Warn("Request timed out",
		"method", target.method,
		"url", sanitizeURL(target.url),
		"timeout", "context deadline exceeded",
		"error", err.Error(),
	)
	return apperrors.TimeoutError("REQUEST_TIMEOUT",
		fmt.Sprintf("Request timed out after %s - server did not respond in time", target.timeout)).
		WithContext("method", target.method).
		WithContext("url", target.url).
		WithContext("timeout", target.timeout).
		WithUserAction("Check network connection and server status. For slow servers, increase request_timeout in config")
}

func requestCanceledError(target requestTarget, err error) *apperrors.ArgonautError {
	cblog.With("component", "api", "op", "http").Warn("Request was canceled",
		"method", target.method,
		"url", sanitizeURL(target.url),
		"error", err.Error(),
	)
	return apperrors.New(apperrors.ErrorInternal, "REQUEST_CANCELLED",
		"Request was cancelled").
		WithContext("method", target.method).
		WithContext("url", target.url)
}

func networkTimeoutError(target requestTarget, err error) *apperrors.ArgonautError {
	cblog.With("component", "api", "op", "http").Warn("Network timeout",
		"method", target.method,
		"url", sanitizeURL(target.url),
		"timeout", "network/transport layer",
		"error", err.Error(),
	)
	return apperrors.TimeoutError("NETWORK_TIMEOUT",
		fmt.Sprintf("Network connection timed out after %s", target.timeout)).
		WithContext("method", target.method).
		WithContext("url", target.url).
		WithContext("timeout", target.timeout).
		WithUserAction("Check network/firewall settings and TLS configuration. Increase request_timeout if needed")
}

func requestFailedError(target requestTarget, err error) *apperrors.ArgonautError {
	cblog.With("component", "api", "op", "http").Warn("HTTP request failed",
		"method", target.method,
		"url", sanitizeURL(target.url),
		"error", err.Error(),
	)

	return apperrors.Wrap(err, apperrors.ErrorNetwork, "HTTP_REQUEST_FAILED",
		fmt.Sprintf("HTTP request failed: %v", err)).
		WithContext("method", target.method).
		WithContext("url", target.url).
		AsRecoverable().
		WithUserAction("Check your network connection and ArgoCD server status")
}

func (c *Client) readResponse(resp *http.Response, target requestTarget) ([]byte, error) {
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, responseReadError(resp.StatusCode, target, err)
	}

	if resp.StatusCode >= 400 {
		return nil, c.statusError(resp.StatusCode, respBody, target)
	}

	return respBody, nil
}

func (c *Client) statusError(statusCode int, respBody []byte, target requestTarget) *apperrors.ArgonautError {
	cblog.With("component", "api", "op", "http").Error("http error",
		"method", target.method,
		"url", sanitizeURL(target.url),
		"status", statusCode,
		"len", len(respBody),
	)
	body := string(respBody)
	const maxLen = 2048
	if len(body) > maxLen {
		body = body[:maxLen] + "…"
	}
	cblog.With("component", "api").Debug("response body", "body", body)

	return c.createAPIError(statusCode, string(respBody), target.url).
		WithContext("method", target.method).
		WithContext("path", target.path)
}

func responseReadError(statusCode int, target requestTarget, err error) *apperrors.ArgonautError {
	readErr := apperrors.Wrap(err, apperrors.ErrorNetwork, "RESPONSE_READ_FAILED",
		"Failed to read response body").
		WithContext("method", target.method).
		WithContext("url", target.url).
		WithUserAction("Try the request again")
	if statusCode >= http.StatusBadRequest {
		return readErr.WithContext("statusCode", statusCode)
	}
	return readErr
}

type argocdRuntimeError struct {
	Code    int    `json:"code"`
	Error   string `json:"error"`
	Message string `json:"message"`
}

func parseArgocdError(responseBody string) *argocdRuntimeError {
	if responseBody == "" {
		return nil
	}
	var runtimeErr argocdRuntimeError
	if err := json.Unmarshal([]byte(responseBody), &runtimeErr); err != nil {
		return nil
	}
	if runtimeErr.Message != "" || runtimeErr.Error != "" {
		return &runtimeErr
	}
	return nil
}

type apiErrorFields struct {
	category    apperrors.ErrorCategory
	code        string
	message     string
	userAction  string
	recoverable bool
}

func (c *Client) createAPIError(statusCode int, responseBody, url string) *apperrors.ArgonautError {
	fields := apiErrorFieldsForStatus(statusCode)

	argoErr := parseArgocdError(responseBody)

	if argoErr != nil {
		fields.applyArgoMessage(argoErr, statusCode)
	} else if responseBody != "" && len(responseBody) < 500 {
		fields.applyRawAuthPatterns(responseBody)
	}

	err := apperrors.New(fields.category, fields.code, fields.message).
		WithSeverity(apperrors.SeverityMedium).
		WithDetails(responseBody).
		WithContext("statusCode", statusCode).
		WithContext("url", url).
		WithUserAction(fields.userAction)

	if fields.recoverable {
		err.AsRecoverable()
	}

	return err
}

func apiErrorFieldsForStatus(statusCode int) apiErrorFields {
	switch statusCode {
	case 401:
		return apiErrorFields{apperrors.ErrorAuth, "UNAUTHORIZED", "Authentication required or token expired", "Please run 'argocd login' to authenticate", false}
	case 403:
		return apiErrorFields{apperrors.ErrorPermission, "FORBIDDEN", "Insufficient permissions for this operation", "Check your ArgoCD user permissions", false}
	case 404:
		return apiErrorFields{apperrors.ErrorAPI, "NOT_FOUND", "Requested resource not found", "Verify the resource exists and the path is correct", false}
	case 409:
		return apiErrorFields{apperrors.ErrorValidation, "CONFLICT", "Request conflicts with current state", "Check the current state and adjust your request", true}
	case 429:
		return apiErrorFields{apperrors.ErrorAPI, "RATE_LIMITED", "Too many requests - rate limited", "Wait a moment and try again", true}
	case 500, 502, 503, 504:
		return apiErrorFields{apperrors.ErrorAPI, "SERVER_ERROR", "ArgoCD server error", "Check ArgoCD server status and try again", true}
	default:
		return apiErrorFields{apperrors.ErrorAPI, "API_ERROR", fmt.Sprintf("API request failed with status %d", statusCode), "Check the request and try again", true}
	}
}

func (f *apiErrorFields) applyArgoMessage(argoErr *argocdRuntimeError, statusCode int) {
	argoMessage := argoErr.Message
	if argoMessage == "" {
		argoMessage = argoErr.Error
	}
	if argoMessage != "" {
		f.message = argoMessage
		cblog.With("component", "api").Debug("Parsed ArgoCD error",
			"code", argoErr.Code, "message", argoMessage, "statusCode", statusCode)
	}
}

func (f *apiErrorFields) applyRawAuthPatterns(responseBody string) {
	if strings.Contains(strings.ToLower(responseBody), "unauthorized") ||
		strings.Contains(strings.ToLower(responseBody), "invalid token") ||
		strings.Contains(strings.ToLower(responseBody), "authentication") {
		f.category = apperrors.ErrorAuth
		f.code = "AUTHENTICATION_FAILED"
		f.userAction = "Please run 'argocd login' to authenticate"
	}
}
