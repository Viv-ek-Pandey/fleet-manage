package agent

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const maxResponseBody = 1 << 20

type Fetcher interface {
	Fetch(context.Context, *State, *Rejected) Response
}

type HTTPClient struct {
	config Config
	client *http.Client
}

func NewHTTPClient(config Config) *HTTPClient {
	return &HTTPClient{
		config: config,
		client: &http.Client{},
	}
}

func (c *HTTPClient) Fetch(ctx context.Context, state *State, rejected *Rejected) Response {
	requestURL, err := c.configURL()
	if err != nil {
		return Response{TransportError: true}
	}
	requestURL.RawQuery = ""
	if c.config.Wait > 0 {
		query := requestURL.Query()
		query.Set("wait", strconv.Itoa(c.config.Wait))
		requestURL.RawQuery = query.Encode()
	}

	requestTimeout := c.config.HTTPTimeout + time.Duration(c.config.Wait)*time.Second
	requestCtx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, requestURL.String(), nil)
	if err != nil {
		return Response{TransportError: true}
	}
	if etag := ETagForRequest(state, rejected); etag != "" {
		request.Header.Set("If-None-Match", etag)
	}

	response, err := c.client.Do(request)
	if err != nil {
		return Response{TransportError: true}
	}

	body, readErr := io.ReadAll(io.LimitReader(response.Body, maxResponseBody+1))
	_, drainErr := io.Copy(io.Discard, response.Body)
	closeErr := response.Body.Close()
	if readErr != nil || drainErr != nil || closeErr != nil {
		return Response{TransportError: true}
	}
	if len(body) > maxResponseBody {
		body = []byte("{")
	}

	return Response{
		StatusCode: response.StatusCode,
		ETag:       response.Header.Get("ETag"),
		DeviceType: response.Header.Get("X-Device-Type"),
		Body:       body,
	}
}

func (c *HTTPClient) configURL() (*url.URL, error) {
	base, err := url.Parse(c.config.APIURL)
	if err != nil || base.Scheme == "" || base.Host == "" {
		return nil, fmt.Errorf("invalid API URL")
	}
	base.Path = strings.TrimRight(base.Path, "/") + "/api/v1/devices/" + url.PathEscape(c.config.DeviceID) + "/config"
	return base, nil
}

func (c *HTTPClient) CloseIdleConnections() {
	if c != nil && c.client != nil {
		c.client.CloseIdleConnections()
	}
}
