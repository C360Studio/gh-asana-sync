// Package asana reads and writes one Asana project over the REST API.
package asana

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultBaseURL is the Asana API. Only tests use another address: the token
// goes wherever this points.
const DefaultBaseURL = "https://app.asana.com/api/1.0"

const (
	maxAttempts    = 5
	attemptTimeout = 30 * time.Second
	maxRetryAfter  = 2 * time.Minute
)

// Client calls the Asana API with one access token. GIDs passed to its methods
// must be digits, as the config loader ensures.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
	sleep   func(context.Context, time.Duration) error
}

// New returns a client that authenticates with a personal access token.
func New(baseURL, token string) *Client {
	return &Client{
		baseURL: baseURL,
		token:   strings.TrimSpace(token), // a pasted secret often ends in a line break
		http: &http.Client{
			Timeout: attemptTimeout,
			// The API does not redirect, and following one could turn a write into a read.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		sleep: sleep,
	}
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// do sends one request, repeating it for as long as that is safe, and decodes
// the response into out unless out is nil.
func (c *Client) do(ctx context.Context, method, path string, data, out any) error {
	return c.request(ctx, method, path, data, out, true)
}

// create posts a new object and returns its GID. Asana has no idempotency key,
// so a create that may have succeeded is never repeated.
func (c *Client) create(ctx context.Context, path string, data any) (string, error) {
	var out struct {
		Data struct {
			GID string `json:"gid"`
		} `json:"data"`
	}
	if err := c.request(ctx, http.MethodPost, path, data, &out, false); err != nil {
		return "", err
	}
	if out.Data.GID == "" {
		return "", fmt.Errorf("asana: POST %s: %w", path, mayExist(errors.New("response has no GID")))
	}
	return out.Data.GID, nil
}

func mayExist(err error) error {
	return fmt.Errorf("%w (it may have been created; run again to pick it up)", err)
}

func (c *Client) request(ctx context.Context, method, path string, data, out any, repeatable bool) error {
	name, _, _ := strings.Cut(path, "?") // for errors, without the long field list
	var body []byte
	if data != nil {
		var err error
		if body, err = json.Marshal(map[string]any{"data": data}); err != nil {
			return fmt.Errorf("asana: %s %s: %w", method, name, err)
		}
	}
	for attempt := 1; ; attempt++ {
		resp, answer, err := c.send(ctx, method, path, body)
		wait := backoff(attempt)
		retry := repeatable
		rejected := false // Asana certainly did not act on the request
		switch {
		case err != nil && ctx.Err() != nil:
			err, retry = ctx.Err(), false
		case err != nil:
		case resp.StatusCode/100 == 2:
			if out == nil {
				return nil
			}
			if err = json.Unmarshal(answer, out); err == nil {
				return nil
			}
			err, retry = fmt.Errorf("unreadable response: %w", err), false
		case resp.StatusCode == http.StatusTooManyRequests:
			err, retry, rejected = statusError(resp, answer), true, true
			// Retrying before Retry-After counts against the quota again.
			if secs, convErr := strconv.Atoi(resp.Header.Get("Retry-After")); convErr == nil && secs >= 0 {
				if secs > int(maxRetryAfter/time.Second) {
					err, retry = fmt.Errorf("%w (asked to wait %d seconds, more than the limit of %s)", err, secs, maxRetryAfter), false
				}
				wait = time.Duration(secs) * time.Second
			}
		case resp.StatusCode >= 500:
			err = statusError(resp, answer)
		default:
			err, retry, rejected = statusError(resp, answer), false, true
		}
		if !repeatable && !rejected {
			err = mayExist(err)
		}
		if retry && attempt == maxAttempts {
			err, retry = fmt.Errorf("%w (gave up after %d attempts)", err, attempt), false
		}
		if retry {
			if err = c.sleep(ctx, wait); err == nil {
				continue
			}
		}
		return fmt.Errorf("asana: %s %s: %w", method, name, err)
	}
}

// send makes one attempt and reads the whole response.
func (c *Client) send(ctx context.Context, method, path string, body []byte) (*http.Response, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		// url.Error repeats the method and address, which request adds itself.
		if ue, ok := errors.AsType[*url.Error](err); ok {
			err = ue.Err
		}
		return nil, nil, err
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(resp.Body)
	return resp, answer, err
}

// backoff is 1, 2, 4, then 8 seconds, plus up to half as much again.
func backoff(attempt int) time.Duration {
	d := time.Second << (attempt - 1)
	return d + rand.N(d/2+1)
}

// statusError describes a failed request on one line.
func statusError(resp *http.Response, answer []byte) error {
	var out struct {
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	msg := resp.Status
	if json.Unmarshal(answer, &out) == nil {
		for _, e := range out.Errors {
			msg += ": " + strings.Join(strings.Fields(e.Message), " ")
		}
	}
	return errors.New(msg)
}
