package github

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// EventEnvelope is a handled event. Milestone events set Milestone, release
// events set Release, and issue events set Issue. GitHub also sends issue events
// when a pull request joins or leaves a milestone: those set only Milestone.
type EventEnvelope struct {
	Name   string // as in GITHUB_EVENT_NAME
	Action string
	Repo   string // full name
	// On an issue event, Milestone is the one whose counts the event may have
	// changed: the removed one for demilestoned, else the issue's own, or nil.
	Milestone *Milestone
	Issue     *Issue
	Release   *Release
}

var handledActions = map[string][]string{
	"milestone": {"created", "edited", "closed", "opened", "deleted"},
	"issues":    {"opened", "edited", "closed", "reopened", "labeled", "unlabeled", "milestoned", "demilestoned"},
	"release":   {"published"},
}

// ParseEvent reads the payload of the named GitHub Actions event. handled is
// false, without an error, for an event that the sync does not use.
func ParseEvent(name string, payload []byte) (env EventEnvelope, handled bool, err error) {
	actions, ok := handledActions[name]
	if !ok {
		return EventEnvelope{}, false, nil
	}
	var p struct {
		Action     string        `json:"action"`
		Repository apiRepo       `json:"repository"`
		Milestone  *apiMilestone `json:"milestone"`
		Issue      *apiIssue     `json:"issue"`
		Release    *apiRelease   `json:"release"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return EventEnvelope{}, false, fmt.Errorf("%s event: %w", name, err)
	}
	if p.Action == "" {
		return EventEnvelope{}, false, fmt.Errorf("%s event: payload has no action", name)
	}
	if !slices.Contains(actions, p.Action) {
		return EventEnvelope{}, false, nil
	}

	env = EventEnvelope{Name: name, Action: p.Action, Repo: p.Repository.FullName}
	milestone := p.Milestone
	switch name {
	case "milestone":
		if milestone == nil {
			err = errors.New("payload has no milestone")
		}
	case "issues":
		if p.Issue == nil || p.Issue.Number == 0 {
			err = errors.New("payload has no issue number")
			break
		}
		if milestone == nil {
			milestone = p.Issue.Milestone
		}
		if p.Issue.PullRequest == nil {
			issue := p.Issue.normalize()
			env.Issue = &issue
		} else if milestone == nil {
			return EventEnvelope{}, false, nil
		}
	case "release":
		if p.Release == nil || p.Release.TagName == "" {
			err = errors.New("payload has no release tag")
			break
		}
		release := p.Release.normalize()
		env.Release = &release
	}
	if milestone != nil {
		if milestone.Number == 0 {
			err = errors.New("payload has no milestone number")
		}
		m := milestone.normalize()
		env.Milestone = &m
	}
	if env.Repo == "" {
		err = errors.New("payload has no repository name")
	}
	if err != nil {
		return EventEnvelope{}, false, fmt.Errorf("%s %s event: %w", name, p.Action, err)
	}
	return env, true, nil
}
