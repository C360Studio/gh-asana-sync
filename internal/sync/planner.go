package sync

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/C360Studio/gh-asana-sync/internal/asana"
	"github.com/C360Studio/gh-asana-sync/internal/config"
	"github.com/C360Studio/gh-asana-sync/internal/github"
)

const (
	// Asana allows a task this many dependencies and dependents combined.
	linkLimit = 30
	// maxBlockers leaves room on a gate for links people add.
	maxBlockers = 20
)

// gateKey matches the correlation key of a gate of any repository. GitHub numbers
// everything from 1; milestone 0 would stand for issues without a milestone.
var gateKey = regexp.MustCompile(`^[1-9]\d*#milestone:[1-9]\d*$`)

// Plan returns the changes that bring the project in step with the repository,
// in the order to make them. It is empty when there is nothing to do. Warnings
// name the tasks that Asana's limit keeps from being linked; they come back on
// every run until someone removes a link.
//
// complete says that state is the whole repository, so that what it lacks is
// gone from GitHub. Otherwise state holds only what an event was about; pass a
// deleted milestone as a closed one.
func Plan(cfg *config.Config, state *github.RepoState, complete bool, snap *asana.Snapshot) (plan []Mutation, warnings []string, err error) {
	if state.RepoID <= 0 {
		return nil, nil, errors.New("plan: the repository has no ID")
	}
	p := &planner{
		cfg: cfg, state: state, complete: complete,
		fields:       map[string]asana.CustomField{},
		tasks:        map[string]*asana.Task{},
		sections:     slices.Clone(snap.Sections),
		gates:        map[int]gate{},
		foreignGates: map[string]bool{},
	}
	for _, f := range snap.CustomFields {
		p.fields[f.GID] = f
	}
	if err := p.checkFields(); err != nil {
		return nil, nil, err
	}
	p.index(snap.Tasks)

	if cfg.Filters.SyncMilestones {
		p.planGates()
	}
	if cfg.Filters.Issues != nil {
		p.planIssues()
	}
	if cfg.Filters.SyncMilestones && cfg.Filters.Issues != nil {
		p.planLinks(snap.Tasks)
	}
	return slices.Concat(p.sectionOps, p.taskOps, p.unlinks, p.links), p.warnings, nil
}

type planner struct {
	cfg      *config.Config
	state    *github.RepoState
	complete bool

	fields       map[string]asana.CustomField
	tasks        map[string]*asana.Task // this repository's, by correlation key
	sections     []asana.Ref            // as they will be after the plan
	gates        map[int]gate           // by milestone number, as after the plan
	foreignGates map[string]bool        // sections holding a gate of another repository
	gateSections map[string]bool        // sections holding any gate after the plan; set by planIssues

	sectionOps, taskOps, unlinks, links []Mutation
	warnings                            []string
}

// gate is a milestone's gate. task is nil when the plan creates it.
type gate struct {
	id, name, section string
	task              *asana.Task
}

func (p *planner) milestoneKey(n int) string {
	return fmt.Sprintf("%d#milestone:%d", p.state.RepoID, n)
}
func (p *planner) issueKey(n int) string { return fmt.Sprintf("%d#issue:%d", p.state.RepoID, n) }

// index finds this repository's tasks. People can copy a task, key included, so
// the lowest GID, which is the oldest task, wins.
func (p *planner) index(tasks []asana.Task) {
	prefix := fmt.Sprintf("%d#", p.state.RepoID)
	for i := range tasks {
		t := &tasks[i]
		key := t.CustomFields[p.cfg.Mappings.CorrelationFieldGID].Text
		if strings.HasPrefix(key, prefix) {
			if old := p.tasks[key]; old == nil || compareGIDs(t.GID, old.GID) < 0 {
				p.tasks[key] = t
			}
		} else if gateKey.MatchString(key) {
			p.foreignGates[t.SectionGID] = true
		}
	}
	for _, n := range p.taskNumbers(p.milestoneKey) {
		t := p.tasks[p.milestoneKey(n)]
		p.gates[n] = gate{id: t.GID, name: t.Name, section: t.SectionGID, task: t}
	}
}

func compareGIDs(a, b string) int {
	return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b))
}

// taskNumbers lists, in order, the milestones or issues that have a task.
func (p *planner) taskNumbers(key func(int) string) []int {
	var numbers []int
	for k := range p.tasks {
		n, err := strconv.Atoi(k[strings.LastIndex(k, ":")+1:])
		if err == nil && n > 0 && k == key(n) {
			numbers = append(numbers, n)
		}
	}
	slices.Sort(numbers)
	return numbers
}

func (p *planner) planGates() {
	seen := map[int]bool{}
	for _, m := range byNumber(p.state.Milestones, func(m github.Milestone) int { return m.Number }) {
		seen[m.Number] = true
		p.planGate(m)
	}
	if !p.complete {
		return
	}
	for _, n := range p.taskNumbers(p.milestoneKey) {
		if !seen[n] {
			g := p.gates[n]
			p.update(g.task, asana.TaskFields{Completed: ptr(true)}, nil)
		}
	}
}

// byNumber sorts items. GitHub can list one twice when it moves between pages,
// and planning it twice would create two tasks.
func byNumber[T any](items []T, number func(T) int) []T {
	sorted := slices.SortedStableFunc(slices.Values(items), func(a, b T) int { return cmp.Compare(number(a), number(b)) })
	return slices.CompactFunc(sorted, func(a, b T) bool { return number(a) == number(b) })
}

func (p *planner) planGate(m github.Milestone) {
	key, title := p.milestoneKey(m.Number), strings.TrimSpace(m.Title)
	t := p.tasks[key]
	if t == nil && m.Closed {
		return
	}
	repo := p.state.Repo[strings.LastIndex(p.state.Repo, "/")+1:]
	want := asana.TaskFields{
		Name:            ptr(fmt.Sprintf("[Gate] %s: %s", repo, title)),
		DueOn:           &m.DueOn,
		ResourceSubtype: ptr("milestone"),
	}
	if done := m.Closed || p.released(title); done || p.complete || !p.cfg.Filters.SyncReleases {
		want.Completed = &done
	} // else a release this state does not show may have finished it

	custom := p.commonFields(m.URL)
	if gid := p.cfg.Mappings.MilestoneProgressFieldGID; gid != nil {
		custom[*gid] = asana.Value{Number: ptr(p.progress(m, p.fields[*gid].Format))}
	}

	g := gate{id: "new:" + key, name: *want.Name, section: p.milestoneSection(m.Number, title), task: t}
	if t == nil {
		p.create(key, g.section, want, custom)
	} else {
		g.id = t.GID
		p.update(t, want, custom)
		p.move(t, *want.Name, g.section)
	}
	p.gates[m.Number] = g
}

func (p *planner) progress(m github.Milestone, format string) float64 {
	total := m.OpenIssues + m.ClosedIssues
	if total == 0 {
		return 0
	}
	percent := math.Round(100 * float64(m.ClosedIssues) / float64(total))
	if format == "percentage" {
		return percent / 100 // Asana shows 0.25 as 25%
	}
	return percent
}

// released reports whether a published release finishes the milestone.
func (p *planner) released(title string) bool {
	version := func(s string) string {
		if s != "" && (s[0] == 'v' || s[0] == 'V') {
			return s[1:]
		}
		return s
	}
	return p.cfg.Filters.SyncReleases && slices.ContainsFunc(p.state.Releases, func(r github.Release) bool {
		return !r.Prerelease && strings.EqualFold(version(r.Tag), version(title))
	})
}

// milestoneSection returns the section for a milestone, renaming or creating it
// if needed.
func (p *planner) milestoneSection(number int, title string) string {
	old, hasGate := p.gates[number]
	at := -1
	for i, s := range p.sections {
		if s.Name == title && (at < 0 || hasGate && s.GID == old.section) {
			at = i
		}
	}
	if at >= 0 {
		return p.sections[at].GID
	}
	if hasGate {
		at = slices.IndexFunc(p.sections, func(s asana.Ref) bool { return s.GID == old.section })
	}
	if at >= 0 && p.ownsSection(number, p.sections[at]) {
		p.sections[at].Name = title
		p.sectionOps = append(p.sectionOps, Mutation{Op: RenameSection, ID: old.section, Name: title})
		return old.section
	}
	id := "new:section:" + title
	p.sections = append(p.sections, asana.Ref{GID: id, Name: title})
	p.sectionOps = append(p.sectionOps, Mutation{Op: CreateSection, ID: id, Name: title})
	return id
}

// ownsSection reports whether a section was made for this milestone alone, going
// by the title in the gate's old name. If people moved the gate to a section of
// their own, the names differ.
func (p *planner) ownsSection(number int, s asana.Ref) bool {
	_, oldTitle, _ := strings.Cut(p.gates[number].name, ": ") // repository names have no colon
	if s.Name != oldTitle || p.foreignGates[s.GID] {
		return false
	}
	for n, g := range p.gates {
		if n != number && g.section == s.GID {
			return false
		}
	}
	return true
}

func (p *planner) planIssues() {
	// Only where gates end up counts. Counting where one is moved from would make
	// the next run decide differently.
	p.gateSections = maps.Clone(p.foreignGates)
	for _, g := range p.gates {
		p.gateSections[g.section] = true
	}
	seen := map[int]bool{}
	for _, i := range p.issues() {
		seen[i.Number] = true
		key := p.issueKey(i.Number)
		t := p.tasks[key]
		if t == nil {
			if !i.Closed && p.eligible(i) {
				want, custom := p.issueFields(i, nil)
				p.create(key, p.issueSection(i, nil), want, custom)
			}
			continue
		}
		want, custom := p.issueFields(i, t)
		p.update(t, want, custom)
		p.move(t, *want.Name, p.issueSection(i, t))
	}
	if !p.complete {
		return
	}
	for _, n := range p.taskNumbers(p.issueKey) {
		if !seen[n] {
			custom := map[string]asana.Value{}
			if s := p.cfg.Mappings.StatusField; s != nil {
				custom[s.CustomFieldGID] = option(s.ClosedOptionGID)
			}
			p.update(p.tasks[p.issueKey(n)], asana.TaskFields{Completed: ptr(true)}, custom)
		}
	}
}

func (p *planner) issues() []github.Issue {
	return byNumber(p.state.Issues, func(i github.Issue) int { return i.Number })
}

// issueSection returns the section for an issue. t is its task, or nil if it has
// none yet.
func (p *planner) issueSection(i github.Issue, t *asana.Task) string {
	if p.cfg.Filters.SyncMilestones {
		if g, ok := p.gates[i.Milestone]; ok {
			return g.section
		}
		// No gate: either the milestone was closed before the first sync, or this
		// is an event that does not show it.
		unseen := i.Milestone != 0 && !p.complete
		if t != nil && (unseen || !p.gateSections[t.SectionGID]) {
			return t.SectionGID
		}
	} else if t != nil {
		return t.SectionGID
	}
	return p.home()
}

// home returns the first section without a gate, for issues without a milestone.
// It adds one if every section has a gate, unless sections are not synced: then
// it returns "", which leaves the choice to Asana.
func (p *planner) home() string {
	for _, s := range p.sections {
		if !p.gateSections[s.GID] {
			return s.GID
		}
	}
	if !p.cfg.Filters.SyncMilestones {
		return ""
	}
	s := asana.Ref{GID: "new:home", Name: "No milestone"}
	p.sections = append(p.sections, s)
	p.sectionOps = append(p.sectionOps, Mutation{Op: CreateSection, ID: s.GID, Name: s.Name})
	return s.GID
}

func (p *planner) eligible(i github.Issue) bool {
	f := p.cfg.Filters.Issues
	return (i.Milestone != 0 || !f.RequireMilestone) && !p.excluded(i) &&
		(len(f.IncludeLabels) == 0 || slices.ContainsFunc(f.IncludeLabels, func(l string) bool { return hasLabel(i, l) }))
}

func (p *planner) excluded(i github.Issue) bool {
	return slices.ContainsFunc(p.cfg.Filters.Issues.ExcludeLabels, func(l string) bool { return hasLabel(i, l) })
}

func hasLabel(i github.Issue, label string) bool {
	return slices.ContainsFunc(i.Labels, func(l string) bool { return strings.EqualFold(l, label) })
}

func (p *planner) issueFields(i github.Issue, t *asana.Task) (asana.TaskFields, map[string]asana.Value) {
	done := i.Closed || p.excluded(i)
	want := asana.TaskFields{Name: ptr(strings.TrimSpace(i.Title)), Completed: &done}
	custom := p.commonFields(i.URL)
	if s := p.cfg.Mappings.StatusField; s != nil {
		status := s.OpenOptionGID
		if done {
			status = s.ClosedOptionGID
		} else if s.InProgressLabel != nil && hasLabel(i, *s.InProgressLabel) {
			status = *s.InProgressOptionGID
		}
		custom[s.CustomFieldGID] = option(status)
	}
	for _, f := range p.cfg.Mappings.LabelFields {
		var current []string
		if t != nil {
			current = t.CustomFields[f.CustomFieldGID].OptionGIDs
		}
		custom[f.CustomFieldGID] = asana.Value{OptionGIDs: p.labelOptions(i, f.CustomFieldGID, current)}
	}
	return want, custom
}

// labelOptions returns a field's options for an issue's labels, from every
// label_fields entry for that field. Options that no label maps to were chosen by
// people and stay, unless a single-choice field needs to hold a mapped one.
func (p *planner) labelOptions(i github.Issue, gid string, current []string) []string {
	var matched, mapped []string
	for _, f := range p.cfg.Mappings.LabelFields {
		if f.CustomFieldGID != gid {
			continue
		}
		for _, l := range slices.Sorted(maps.Keys(f.Labels)) {
			mapped = append(mapped, f.Labels[l])
			if hasLabel(i, l) && !slices.Contains(matched, f.Labels[l]) {
				matched = append(matched, f.Labels[l])
			}
		}
	}
	if p.fields[gid].Type == "enum" && len(matched) > 0 {
		return matched[:1]
	}
	for _, o := range current {
		if !slices.Contains(mapped, o) {
			matched = append(matched, o)
		}
	}
	return matched
}

// planLinks makes open issues block their milestone's gate.
func (p *planner) planLinks(tasks []asana.Task) {
	// Asana's limit counts links at both ends. Dependents are not in a snapshot,
	// but those in the project show up as other tasks' dependencies.
	used := map[string]int{}
	for _, t := range tasks {
		used[t.GID] += len(t.DependencyGIDs)
		for _, d := range t.DependencyGIDs {
			used[d]++
		}
	}
	numbers := map[string]int{} // issue task GID -> issue number
	for _, n := range p.taskNumbers(p.issueKey) {
		numbers[p.tasks[p.issueKey(n)].GID] = n
	}
	type blocker struct{ id, name string }
	known := map[int]bool{}
	blockers := map[int][]blocker{} // by milestone number, in order of issue number
	for _, i := range p.issues() {
		known[i.Number] = true
		if i.Closed || !p.eligible(i) {
			continue
		}
		b := blocker{"new:" + p.issueKey(i.Number), strings.TrimSpace(i.Title)}
		if t := p.tasks[p.issueKey(i.Number)]; t != nil {
			b.id = t.GID
		}
		blockers[i.Milestone] = append(blockers[i.Milestone], b)
	}
	gates := slices.Sorted(maps.Keys(p.gates))

	// Every removal is decided before any addition, since it frees a link on an
	// issue that moves to another gate.
	linked := map[int][]string{}
	for _, n := range gates {
		g := p.gates[n]
		if g.task == nil {
			continue
		}
		var keep, remove []string
		for _, d := range g.task.DependencyGIDs {
			number, ours := numbers[d]
			if !ours {
				continue
			}
			wanted := slices.ContainsFunc(blockers[n], func(b blocker) bool { return b.id == d })
			if wanted || !known[number] && !p.complete {
				keep = append(keep, d)
			} else {
				remove = append(remove, d)
			}
		}
		// Only a full sync sees every link's issue, so only it can choose.
		if p.complete && len(keep) > maxBlockers {
			slices.SortFunc(keep, func(a, b string) int { return cmp.Compare(numbers[a], numbers[b]) })
			remove = append(remove, keep[maxBlockers:]...)
			keep = keep[:maxBlockers]
		}
		linked[n] = keep
		if len(remove) > 0 {
			used[g.id] -= len(remove)
			for _, d := range remove {
				used[d]--
			}
			p.unlinks = append(p.unlinks, Mutation{Op: RemoveDependencies, ID: g.id, Name: g.name, Dependencies: remove})
		}
	}

	for _, n := range gates {
		g := p.gates[n]
		var add []string
		gateFull := false
		for _, b := range blockers[n] {
			if slices.Contains(linked[n], b.id) {
				continue
			}
			if used[b.id] >= linkLimit {
				p.warnings = append(p.warnings, fmt.Sprintf("task %s %q cannot block %q: it already has %d links, the most Asana allows; remove one", b.id, b.name, g.name, used[b.id]))
				continue
			}
			if len(linked[n])+len(add) >= maxBlockers {
				continue
			}
			if used[g.id] >= linkLimit {
				gateFull = true
				continue
			}
			add = append(add, b.id)
			used[g.id]++
			used[b.id]++
		}
		if gateFull {
			p.warnings = append(p.warnings, fmt.Sprintf("task %s %q is not blocked by all its open issues: it already has %d links, the most Asana allows; remove some", g.id, g.name, used[g.id]))
		}
		if len(add) > 0 {
			p.links = append(p.links, Mutation{Op: AddDependencies, ID: g.id, Name: g.name, Dependencies: add})
		}
	}
}

// commonFields are the custom fields that gates and issue tasks share.
func (p *planner) commonFields(url string) map[string]asana.Value {
	m := p.cfg.Mappings
	custom := map[string]asana.Value{}
	if m.GHURLFieldGID != nil {
		custom[*m.GHURLFieldGID] = asana.Value{Text: url}
	}
	if m.RepoField != nil {
		custom[m.RepoField.CustomFieldGID] = option(m.RepoField.OptionGID)
	}
	return custom
}

func (p *planner) create(key, section string, want asana.TaskFields, custom map[string]asana.Value) {
	custom[p.cfg.Mappings.CorrelationFieldGID] = asana.Value{Text: key}
	fields := p.diff(&asana.Task{}, want, custom)
	p.taskOps = append(p.taskOps, Mutation{Op: CreateTask, ID: "new:" + key, Name: *want.Name, Section: section, Fields: fields})
}

func (p *planner) update(t *asana.Task, want asana.TaskFields, custom map[string]asana.Value) {
	name := t.Name
	if want.Name != nil {
		name = *want.Name
	}
	if fields := p.diff(t, want, custom); fields != nil {
		p.taskOps = append(p.taskOps, Mutation{Op: UpdateTask, ID: t.GID, Name: name, Fields: fields})
	}
}

func (p *planner) move(t *asana.Task, name, section string) {
	if section != "" && section != t.SectionGID {
		p.taskOps = append(p.taskOps, Mutation{Op: MoveTask, ID: t.GID, Name: name, Section: section})
	}
}

// diff returns the wanted fields that differ from the task's, or nil if none do.
func (p *planner) diff(t *asana.Task, want asana.TaskFields, custom map[string]asana.Value) *asana.TaskFields {
	out := asana.TaskFields{
		Name:            changed(t.Name, want.Name),
		Completed:       changed(t.Completed, want.Completed),
		DueOn:           changed(t.DueOn, want.DueOn),
		ResourceSubtype: changed(t.ResourceSubtype, want.ResourceSubtype),
	}
	for gid, v := range custom {
		if !sameValue(t.CustomFields[gid], v) {
			if out.CustomFields == nil {
				out.CustomFields = map[string]any{}
			}
			out.CustomFields[gid] = p.fieldValue(gid, v)
		}
	}
	if out.Name == nil && out.Completed == nil && out.DueOn == nil && out.ResourceSubtype == nil && out.CustomFields == nil {
		return nil
	}
	return &out
}

func changed[T comparable](current T, want *T) *T {
	if want == nil || *want == current {
		return nil
	}
	return want
}

func sameValue(a, b asana.Value) bool {
	sameNumber := a.Number == b.Number || a.Number != nil && b.Number != nil && *a.Number == *b.Number
	return a.Text == b.Text && sameNumber &&
		slices.Equal(slices.Sorted(slices.Values(a.OptionGIDs)), slices.Sorted(slices.Values(b.OptionGIDs)))
}

// fieldValue is v in the form asana.TaskFields takes for the field's type.
func (p *planner) fieldValue(gid string, v asana.Value) any {
	switch {
	case v.Number != nil:
		return *v.Number
	case v.Text != "":
		return v.Text
	case len(v.OptionGIDs) == 0:
		return nil
	case p.fields[gid].Type == "multi_enum":
		return v.OptionGIDs
	}
	return v.OptionGIDs[0]
}

// checkFields reports every configured field or option that Asana would reject,
// before anything is written.
func (p *planner) checkFields() error {
	var problems []string
	const labelFields = "mappings.label_fields["
	usedBy := map[string]string{} // field GID -> path of the first setting that names it
	check := func(path, gid string, types []string, options ...string) {
		f, ok := p.fields[gid]
		if first := usedBy[gid]; first == "" {
			usedBy[gid] = path
		} else if f.Type != "multi_enum" || !strings.HasPrefix(first, labelFields) || !strings.HasPrefix(path, labelFields) {
			problems = append(problems, fmt.Sprintf("%s: field %s is already used by %s", path, gid, first))
		}
		if !ok {
			problems = append(problems, fmt.Sprintf("%s: the project has no field %s", path, gid))
			return
		}
		if !slices.Contains(types, f.Type) {
			problems = append(problems, fmt.Sprintf("%s: field %s must be of type %s, not %s", path, gid, strings.Join(types, " or "), f.Type))
			return
		}
		for _, o := range options {
			if !slices.ContainsFunc(f.EnumOptions, func(e asana.EnumOption) bool { return e.GID == o && e.Enabled }) {
				problems = append(problems, fmt.Sprintf("%s: field %s has no enabled option %s", path, gid, o))
			}
		}
	}
	m := p.cfg.Mappings
	check("mappings.correlation_field_gid", m.CorrelationFieldGID, []string{"text"})
	if m.RepoField != nil {
		check("mappings.repo_field", m.RepoField.CustomFieldGID, []string{"enum"}, m.RepoField.OptionGID)
	}
	if m.MilestoneProgressFieldGID != nil {
		check("mappings.milestone_progress_field_gid", *m.MilestoneProgressFieldGID, []string{"number"})
	}
	if m.GHURLFieldGID != nil {
		check("mappings.gh_url_field_gid", *m.GHURLFieldGID, []string{"text"})
	}
	if s := m.StatusField; s != nil {
		options := []string{s.OpenOptionGID, s.ClosedOptionGID}
		if s.InProgressOptionGID != nil {
			options = append(options, *s.InProgressOptionGID)
		}
		check("mappings.status_field", s.CustomFieldGID, []string{"enum"}, options...)
	}
	for i, f := range m.LabelFields {
		check(fmt.Sprintf("%s%d]", labelFields, i), f.CustomFieldGID, []string{"enum", "multi_enum"},
			slices.Compact(slices.Sorted(maps.Values(f.Labels)))...)
	}
	if len(problems) > 0 {
		return fmt.Errorf("the config does not fit the Asana project:\n%s", strings.Join(problems, "\n"))
	}
	return nil
}

func option(gid string) asana.Value { return asana.Value{OptionGIDs: []string{gid}} }

func ptr[T any](v T) *T { return &v }
