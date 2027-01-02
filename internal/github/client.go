package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ErrNotFound matches errors for something that does not exist, or that the
// token may not see: GitHub answers both the same way.
var ErrNotFound = errors.New("not found")

// requestTimeout covers one request, reply included. Tests shorten it.
var requestTimeout = 30 * time.Second

var (
	repoName = regexp.MustCompile(`^[\w.-]+/[\w.-]+$`)
	nextLink = regexp.MustCompile(`(?i)<([^>]*)>[^<,]*;\s*rel="?next\b`)
)

// Client reads from the GitHub REST API. It does not retry.
type Client struct {
	BaseURL string // GITHUB_API_URL in GitHub Actions
	Token   string // optional for public repositories
}

// State reads the whole repository, given as owner/name. It returns no state on
// any failure, since a part of one would look like deleted issues.
func (c *Client) State(ctx context.Context, repo string) (*RepoState, error) {
	if !repoName.MatchString(repo) {
		return nil, fmt.Errorf("repository %q: must be owner/name", repo)
	}
	r, err := c.repo(ctx, "/repos/"+repo)
	if err != nil {
		return nil, err
	}
	return c.state(ctx, r.ID, r.FullName)
}

// StateByID is State for a repository known by its ID.
func (c *Client) StateByID(ctx context.Context, id int64) (*RepoState, error) {
	name, err := c.RepoName(ctx, id)
	if err != nil {
		return nil, err
	}
	return c.state(ctx, id, name)
}

func (c *Client) state(ctx context.Context, id int64, name string) (*RepoState, error) {
	base := idPath(id)

	// Oldest first, so that edits do not move issues between pages. Issues come
	// before milestones, so that a milestone added meanwhile is still found.
	issues, err := list[apiIssue](ctx, c, base+"/issues?state=all&sort=created&direction=asc&per_page=100")
	if err != nil {
		return nil, err
	}
	milestones, err := list[apiMilestone](ctx, c, base+"/milestones?state=all&per_page=100")
	if err != nil {
		return nil, err
	}
	releases, err := list[apiRelease](ctx, c, base+"/releases?per_page=100")
	if err != nil {
		return nil, err
	}

	state := &RepoState{RepoID: id, Repo: name}
	for _, i := range issues {
		if i.PullRequest == nil {
			state.Issues = append(state.Issues, i.normalize())
		}
	}
	for _, m := range milestones {
		state.Milestones = append(state.Milestones, m.normalize())
	}
	for _, r := range releases {
		if !r.isDraft() {
			state.Releases = append(state.Releases, r.normalize())
		}
	}
	return state, nil
}

// RepoName reads the full name that a repository has now.
func (c *Client) RepoName(ctx context.Context, id int64) (string, error) {
	r, err := c.repo(ctx, idPath(id))
	if err == nil && r.ID != id {
		err = fmt.Errorf("repository %d: GitHub's reply is about repository %d", id, r.ID)
	}
	return r.FullName, err
}

func (c *Client) repo(ctx context.Context, path string) (r apiRepo, err error) {
	if _, err = c.get(ctx, c.url(path), &r); err != nil {
		return r, err
	}
	if err = r.check(); err != nil {
		err = fmt.Errorf("GET %s: %w", c.url(path), err)
	}
	return r, err
}

// idPath is the address of a repository that GitHub's own redirects and next-page
// links use. Everything but the first look at a typed name is read from it: after
// a rename or a transfer another repository can take the name, even between two
// requests, and its data would end up in this one's tasks.
func idPath(id int64) string { return fmt.Sprintf("/repositories/%d", id) }

// Milestone reads one milestone with its current counts. The error matches
// ErrNotFound when the milestone was deleted.
func (c *Client) Milestone(ctx context.Context, repoID int64, number int) (*Milestone, error) {
	var m apiMilestone
	if _, err := c.get(ctx, c.url(fmt.Sprintf("%s/milestones/%d", idPath(repoID), number)), &m); err != nil {
		return nil, err
	}
	if m.Number != number {
		return nil, fmt.Errorf("milestone %d of repository %d: GitHub's reply is about milestone %d", number, repoID, m.Number)
	}
	if err := m.check(); err != nil {
		return nil, fmt.Errorf("milestone %d of repository %d: %w", number, repoID, err)
	}
	out := m.normalize()
	return &out, nil
}

func (c *Client) url(path string) string { return strings.TrimSuffix(c.BaseURL, "/") + path }

func list[T interface{ check() error }](ctx context.Context, c *Client, path string) ([]T, error) {
	var all []T
	for next := c.url(path); next != ""; {
		var page []T
		var err error
		if next, err = c.get(ctx, next, &page); err != nil {
			return nil, err
		}
		for _, item := range page {
			if err := item.check(); err != nil {
				return nil, fmt.Errorf("GET %s: %w", c.url(path), err)
			}
		}
		all = append(all, page...)
	}
	return all, nil
}

// get decodes the reply into out and returns the URL of the next page, if any.
func (c *Client) get(ctx context.Context, target string, out any) (next string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	client := http.Client{
		Timeout: requestTimeout,
		// GitHub redirects a renamed repository. Go would keep the token on a
		// redirect to another port, to plain HTTP or to a subdomain.
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			return sameHost(req.URL, r.URL)
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GET %s: %w", target, statusError(resp))
	}
	// Unmarshal, unlike a Decoder, rejects anything after the first value. A null
	// would decode as an empty list or item.
	body, err := io.ReadAll(resp.Body)
	if err == nil {
		err = json.Unmarshal(body, out)
	}
	if err == nil && bytes.Equal(bytes.TrimSpace(body), []byte("null")) {
		err = errors.New("it is null")
	}
	if err != nil {
		return "", fmt.Errorf("GET %s: reading the reply: %w", target, err)
	}

	match := nextLink.FindStringSubmatch(strings.Join(resp.Header.Values("Link"), ", "))
	if match == nil {
		return "", nil
	}
	u, err := resp.Request.URL.Parse(match[1])
	if err == nil {
		err = sameHost(req.URL, u)
	}
	if err != nil {
		return "", fmt.Errorf("GET %s: next page: %w", target, err)
	}
	return u.String(), nil
}

// sameHost keeps the token at the API address it was meant for.
func sameHost(from, to *url.URL) error {
	if from.Scheme != to.Scheme || from.Host != to.Host {
		return fmt.Errorf("refusing to go from %s://%s to %s://%s", from.Scheme, from.Host, to.Scheme, to.Host)
	}
	return nil
}

func statusError(resp *http.Response) error {
	if resp.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	msg := resp.Status
	var body struct {
		Message string `json:"message"`
	}
	// The message is a bonus: a proxy's error page may not be JSON.
	if json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&body) == nil && body.Message != "" {
		msg += ": " + body.Message
	}
	if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusTooManyRequests {
		return errors.New(msg)
	}
	if after := resp.Header.Get("Retry-After"); after != "" {
		return fmt.Errorf("%s (rate limited; Retry-After: %s)", msg, after)
	}
	reset, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64)
	if err == nil && resp.Header.Get("X-RateLimit-Remaining") == "0" {
		return fmt.Errorf("%s (rate limited; try again after %s)", msg, time.Unix(reset, 0).UTC().Format(time.RFC3339))
	}
	return errors.New(msg)
}
