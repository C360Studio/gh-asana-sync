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

// ErrRejected matches errors for a request that Asana refused, so that sending it
// again would not help. It is not used for rate limits or faults.
var ErrRejected = errors.New("rejected")

// rejection marks err as ErrRejected without changing its text.
type rejection struct{ error }

func (rejection) Is(target error) bool { return target == ErrRejected }

// isGID reports whether s is a usable GID: the config loader accepts only digits.
func isGID(s string) bool { return s != "" && strings.Trim(s, "0123456789") == "" }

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
// the data in the response into out unless out is nil.
func (c *Client) do(ctx context.Context, method, path string, data, out any) error {
	_, err := c.request(ctx, method, path, data, out, true)
	return err
}

// create posts a new object and returns its GID. Asana has no idempotency key,
// so a create that may have succeeded is never repeated.
func (c *Client) create(ctx context.Context, path string, data any) (string, error) {
	var out Ref
	if _, err := c.request(ctx, http.MethodPost, path, data, &out, false); err != nil {
		return "", err
	}
	if !isGID(out.GID) {
		return "", c.fail(http.MethodPost, path, mayExist(errors.New("unexpected response: no valid GID")))
	}
	return out.GID, nil
}

func mayExist(err error) error {
	return fmt.Errorf("%w (it may have been created; run again to pick it up)", err)
}

// fail names the request in an error. Asana's answers can end up in err, so
// this is also where a token echoed in one is taken out.
func (c *Client) fail(method, path string, err error) error {
	name, _, _ := strings.Cut(path, "?") // without the long field list
	if c.token != "" && strings.Contains(err.Error(), c.token) {
		clean := errors.New(strings.ReplaceAll(err.Error(), c.token, "[token]"))
		if errors.Is(err, ErrRejected) {
			clean = rejection{clean}
		}
		err = clean
	}
	return fmt.Errorf("asana: %s %s: %w", method, name, err)
}

// nextPage says where a list continues.
type nextPage struct {
	Offset string `json:"offset"`
}

// decode reads a successful response. Asana always sends data, empty or not, so
// an answer without it did not come from the API or is damaged.
func decode(answer []byte, out any) (*nextPage, error) {
	var env struct {
		Data     json.RawMessage `json:"data"`
		NextPage *nextPage       `json:"next_page"`
	}
	err := json.Unmarshal(answer, &env)
	if err == nil && (len(env.Data) == 0 || string(env.Data) == "null") {
		err = errors.New("no data")
	}
	if err == nil && out != nil {
		err = json.Unmarshal(env.Data, out)
	}
	if err != nil {
		return nil, fmt.Errorf("unexpected response: %w", err)
	}
	return env.NextPage, nil
}

func (c *Client) request(ctx context.Context, method, path string, data, out any, repeatable bool) (*nextPage, error) {
	var body []byte
	if data != nil {
		var err error
		if body, err = json.Marshal(map[string]any{"data": data}); err != nil {
			return nil, c.fail(method, path, err)
		}
	}
	for attempt := 1; ; attempt++ {
		// err can come with a resp: the status arrived but the body broke off.
		resp, answer, err := c.send(ctx, method, path, body)
		wait := backoff(attempt)
		retry := repeatable
		// Asana certainly did not act on the request.
		rejected := resp != nil && resp.StatusCode >= 300 && resp.StatusCode < 500
		switch {
		case err != nil && ctx.Err() != nil:
			err, retry = ctx.Err(), false
		case resp == nil || resp.StatusCode/100 == 2 && err != nil:
		case resp.StatusCode/100 == 2:
			next, decodeErr := decode(answer, out)
			if decodeErr == nil {
				return next, nil
			}
			err, retry = decodeErr, false
		case resp.StatusCode == http.StatusTooManyRequests:
			err, retry = statusError(resp, answer), true
			// Retrying before Retry-After counts against the quota again. Atoi
			// returns the largest int for a number out of range.
			secs, convErr := strconv.Atoi(resp.Header.Get("Retry-After"))
			if secs >= 0 && (convErr == nil || errors.Is(convErr, strconv.ErrRange)) {
				if secs > int(maxRetryAfter/time.Second) {
					err, retry = fmt.Errorf("%w (asked to wait %d seconds, more than the limit of %s)", err, secs, maxRetryAfter), false
				}
				wait = time.Duration(secs) * time.Second
			}
		case resp.StatusCode >= 500:
			err = statusError(resp, answer)
		case resp.StatusCode >= 400:
			err, retry = rejection{statusError(resp, answer)}, false
		default:
			err, retry = statusError(resp, answer), false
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
		return nil, c.fail(method, path, err)
	}
}

// send makes one attempt and reads the whole response. When the body breaks off,
// it returns the response along with the error.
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
		// url.Error repeats the method and address, which fail adds.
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
