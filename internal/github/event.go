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
	RepoID int64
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

	env = EventEnvelope{Name: name, Action: p.Action, RepoID: p.Repository.ID, Repo: p.Repository.FullName}
	fail := func(err error) (EventEnvelope, bool, error) {
		return EventEnvelope{}, false, fmt.Errorf("%s %s event: %w", name, p.Action, err)
	}
	if err := p.Repository.check(); err != nil {
		return fail(err)
	}
	var milestone *apiMilestone
	switch name {
	case "milestone":
		if p.Milestone == nil {
			return fail(errors.New("payload has no milestone"))
		}
		if err := p.Milestone.check(); err != nil {
			return fail(err)
		}
		milestone = p.Milestone
	case "issues":
		if p.Issue == nil {
			return fail(errors.New("payload has no issue"))
		}
		if err := p.Issue.check(); err != nil {
			return fail(err)
		}
		if p.Milestone != nil {
			if err := p.Milestone.checkNumber(); err != nil {
				return fail(err)
			}
		}
		if milestone, err = affectedMilestone(p.Action, p.Milestone, p.Issue.Milestone.value); err != nil {
			return fail(err)
		}
		if p.Issue.PullRequest == nil {
			issue := p.Issue.normalize()
			env.Issue = &issue
		} else if milestone == nil {
			return EventEnvelope{}, false, nil
		}
	case "release":
		if p.Release == nil {
			return fail(errors.New("payload has no release"))
		}
		if p.Release.isDraft() {
			return fail(errors.New("payload says the release is still a draft"))
		}
		if err := p.Release.check(); err != nil {
			return fail(err)
		}
		release := p.Release.normalize()
		env.Release = &release
	}
	if milestone != nil {
		m := milestone.normalize()
		env.Milestone = &m
	}
	return env, true, nil
}

// affectedMilestone picks the milestone whose counts an issue event may have
// changed. changed is the one the issue joined or left, which GitHub sends beside
// the issue; current is the issue's own.
func affectedMilestone(action string, changed, current *apiMilestone) (*apiMilestone, error) {
	switch action {
	case "milestoned":
		if changed == nil || current == nil || changed.Number != current.Number {
			return nil, errors.New("payload does not say which milestone the issue joined")
		}
		return changed, nil
	case "demilestoned":
		// The issue may already be in another milestone, but not still in this one.
		if changed == nil || current != nil && changed.Number == current.Number {
			return nil, errors.New("payload does not say which milestone the issue left")
		}
		return changed, nil
	}
	return current, nil
}
