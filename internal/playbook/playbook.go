// Package playbook loads versioned GST and BAS rule-out playbooks and
// records each step a registered agent takes. The files under books/ are
// the rules. Checks decide the deterministic steps. A person confirms the rest.
// Nothing in this package lodges, pays, or finalises.
package playbook

import (
	"embed"
	"fmt"
	"io/fs"
	"net/url"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	ScopeItem       = "item"
	ScopeBASPeriod  = "bas_period"
	RoleRegistered  = "registered_agent"
	OutcomeRuledOut = "ruled_out"
	OutcomePresent  = "present"
	OutcomeBlocked  = "blocked"
	Disposition     = "working_paper"
	Lodgement       = "not_performed"
)

//go:embed books/*.yaml
var bookFS embed.FS

// Source is an ATO page the step wording follows.
type Source struct {
	Title   string `json:"title" yaml:"title"`
	URL     string `json:"url" yaml:"url"`
	UsedFor string `json:"used_for" yaml:"used_for"`
}

// OutcomeChoice is one answer a registered agent may record on a human step.
type OutcomeChoice struct {
	ID    string `json:"id" yaml:"id"`
	Label string `json:"label" yaml:"label"`
}

// Deterministic names the check that decides the step.
type Deterministic struct {
	Check string `json:"check" yaml:"check"`
}

// Human is a step the agent must confirm. ConfirmationRequired is always true.
type Human struct {
	ConfirmationRequired bool            `json:"confirmation_required" yaml:"confirmation_required"`
	Outcomes             []OutcomeChoice `json:"outcomes" yaml:"outcomes"`
}

// Step is one question in the fixed order.
type Step struct {
	ID            string         `json:"id" yaml:"id"`
	Question      string         `json:"question" yaml:"question"`
	Deterministic *Deterministic `json:"deterministic,omitempty" yaml:"deterministic,omitempty"`
	Human         *Human         `json:"human,omitempty" yaml:"human,omitempty"`
}

// Resolution is "deterministic" or "human".
func (s Step) Resolution() string {
	if s.Human != nil {
		return "human"
	}
	return "deterministic"
}

// Playbook is one version of a rule-out walk.
type Playbook struct {
	ID            string    `json:"id" yaml:"id"`
	Title         string    `json:"title" yaml:"title"`
	Version       string    `json:"version" yaml:"version"`
	EffectiveFrom string    `json:"effective_from" yaml:"effective_from"`
	effective     time.Time `json:"-" yaml:"-"`
	Scope         string    `json:"scope" yaml:"scope"`
	CaseType      string    `json:"case_type" yaml:"case_type"`
	Boundary      string    `json:"boundary" yaml:"boundary"`
	Sources       []Source  `json:"sources" yaml:"sources"`
	Steps         []Step    `json:"steps" yaml:"steps"`
}

// EffectiveDate is the first day this version applies.
func (p Playbook) EffectiveDate() time.Time { return p.effective }

// Catalog is every embedded version.
type Catalog struct {
	books []Playbook
}

// Load reads the embedded playbook files.
func Load() (*Catalog, error) {
	entries, err := fs.ReadDir(bookFS, "books")
	if err != nil {
		return nil, err
	}
	var books []Playbook
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".yaml") {
			continue
		}
		raw, err := bookFS.ReadFile("books/" + entry.Name())
		if err != nil {
			return nil, err
		}
		book, err := Parse(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		books = append(books, book)
	}
	if len(books) == 0 {
		return nil, fmt.Errorf("playbook: no playbooks embedded")
	}
	sort.Slice(books, func(i, j int) bool {
		if books[i].ID != books[j].ID {
			return books[i].ID < books[j].ID
		}
		return books[i].effective.Before(books[j].effective)
	})
	seen := map[string]bool{}
	for _, book := range books {
		key := book.ID + "@" + book.Version
		if seen[key] {
			return nil, fmt.Errorf("playbook: duplicate %s", key)
		}
		seen[key] = true
	}
	return &Catalog{books: books}, nil
}

// Parse decodes and validates one playbook file.
func Parse(raw []byte) (Playbook, error) {
	dec := yaml.NewDecoder(strings.NewReader(string(raw)))
	dec.KnownFields(true)
	var book Playbook
	if err := dec.Decode(&book); err != nil {
		return Playbook{}, err
	}
	if err := validate(&book); err != nil {
		return Playbook{}, err
	}
	return book, nil
}

func validate(book *Playbook) error {
	if strings.TrimSpace(book.ID) == "" || strings.TrimSpace(book.Version) == "" {
		return fmt.Errorf("id and version are required")
	}
	when, err := time.Parse("2006-01-02", strings.TrimSpace(book.EffectiveFrom))
	if err != nil {
		return fmt.Errorf("effective_from: %w", err)
	}
	book.effective = when
	book.EffectiveFrom = when.Format("2006-01-02")
	switch book.Scope {
	case ScopeItem, ScopeBASPeriod:
	default:
		return fmt.Errorf("scope %q", book.Scope)
	}
	if book.Scope == ScopeItem && book.CaseType != "gst_review" {
		return fmt.Errorf("item playbook case_type must be gst_review")
	}
	if book.Scope == ScopeBASPeriod && book.CaseType != "bas_prep" {
		return fmt.Errorf("period playbook case_type must be bas_prep")
	}
	if strings.TrimSpace(book.Boundary) == "" {
		return fmt.Errorf("boundary is required")
	}
	if len(book.Sources) == 0 {
		return fmt.Errorf("at least one ATO source is required")
	}
	for i, src := range book.Sources {
		if strings.TrimSpace(src.Title) == "" {
			return fmt.Errorf("source %d needs a title", i)
		}
		u, err := url.Parse(src.URL)
		if err != nil || u.Scheme != "https" || u.Host != "www.ato.gov.au" || u.Path == "" {
			return fmt.Errorf("source %d must be an https://www.ato.gov.au page", i)
		}
	}
	if len(book.Steps) == 0 {
		return fmt.Errorf("at least one step is required")
	}
	ids := map[string]bool{}
	for i := range book.Steps {
		step := &book.Steps[i]
		step.Question = strings.TrimSpace(step.Question)
		step.ID = strings.TrimSpace(step.ID)
		if step.ID == "" || step.Question == "" {
			return fmt.Errorf("step %d needs an id and a question", i)
		}
		if ids[step.ID] {
			return fmt.Errorf("duplicate step %s", step.ID)
		}
		ids[step.ID] = true
		hasCheck := step.Deterministic != nil
		hasHuman := step.Human != nil
		if hasCheck == hasHuman {
			return fmt.Errorf("step %s needs a check or a human confirmation, not both and not neither", step.ID)
		}
		if hasCheck {
			step.Deterministic.Check = strings.TrimSpace(step.Deterministic.Check)
			if !knownCheck(step.Deterministic.Check) {
				return fmt.Errorf("step %s check %s is not implemented", step.ID, step.Deterministic.Check)
			}
		}
		if hasHuman {
			if !step.Human.ConfirmationRequired {
				return fmt.Errorf("step %s human confirmation is required", step.ID)
			}
			if len(step.Human.Outcomes) < 2 {
				return fmt.Errorf("step %s needs at least two confirmation outcomes", step.ID)
			}
			choices := map[string]bool{}
			for _, choice := range step.Human.Outcomes {
				if choice.ID == "" || choice.Label == "" {
					return fmt.Errorf("step %s has a blank confirmation", step.ID)
				}
				if choices[choice.ID] {
					return fmt.Errorf("step %s repeats confirmation %s", step.ID, choice.ID)
				}
				choices[choice.ID] = true
			}
		}
	}
	return nil
}

// Effective returns the newest version of id whose effective date is on or before asOf.
func (c *Catalog) Effective(id string, asOf time.Time) (Playbook, bool) {
	asOf = time.Date(asOf.Year(), asOf.Month(), asOf.Day(), 0, 0, 0, 0, time.UTC)
	var found Playbook
	ok := false
	for _, book := range c.books {
		if book.ID != id || book.effective.After(asOf) {
			continue
		}
		if !ok || book.effective.After(found.effective) {
			found = book
			ok = true
		}
	}
	return found, ok
}

// List returns the effective version of each playbook on asOf, ordered by id.
func (c *Catalog) List(asOf time.Time) []Playbook {
	ids := map[string]bool{}
	for _, book := range c.books {
		ids[book.ID] = true
	}
	var out []Playbook
	for id := range ids {
		if book, ok := c.Effective(id, asOf); ok {
			out = append(out, book)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Error is a client error with an HTTP status.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

func errStatus(status int, format string, args ...any) error {
	return &Error{Status: status, Message: fmt.Sprintf(format, args...)}
}
