package runner

import (
	"encoding/json"
	"fmt"
	"os"
)

// Compat is an adapter's declared deviations from the case corpus.
type Compat struct {
	Adapter         string              `json:"adapter,omitempty"`
	ContractVersion int                 `json:"contractVersion"`
	Overrides       map[string]Override `json:"overrides"`
}

// Override replaces selected assertions for one case. Unmentioned assertions
// still run against the case file.
type Override struct {
	Status  *int                       `json:"status,omitempty"`
	Headers map[string]HeaderAssertion `json:"headers,omitempty"`
	Body    *BodyAssertion             `json:"body,omitempty"`
	Skip    bool                       `json:"skip,omitempty"`
	Reason  string                     `json:"reason"`
	Issue   string                     `json:"issue,omitempty"`
}

// LoadCompat reads and validates a compat file.
func LoadCompat(path string) (*Compat, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var c Compat
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := c.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &c, nil
}

func (c *Compat) validate() error {
	if c.ContractVersion != 1 {
		return fmt.Errorf("unsupported contractVersion %d", c.ContractVersion)
	}
	for id, override := range c.Overrides {
		if id == "" {
			return fmt.Errorf("override case id is empty")
		}
		if override.Reason == "" {
			return fmt.Errorf("override %q must set a reason", id)
		}
		if override.Skip && (override.Status != nil || len(override.Headers) > 0 || override.Body != nil) {
			return fmt.Errorf("override %q cannot combine skip with assertion overrides", id)
		}
		if override.Status != nil && (*override.Status < 100 || *override.Status > 599) {
			return fmt.Errorf("override %q has invalid status %d", id, *override.Status)
		}
		for name, assertion := range override.Headers {
			if err := validateHeaderAssertion(name, assertion); err != nil {
				return fmt.Errorf("override %q: %w", id, err)
			}
		}
		if override.Body != nil {
			if err := override.Body.validate(); err != nil {
				return fmt.Errorf("override %q: %w", id, err)
			}
		}
	}
	return nil
}

// ValidateCases ensures every override names a loaded case and does not turn a
// rejection into a success.
func (c *Compat) ValidateCases(cases []*Case) error {
	if c == nil {
		return nil
	}
	byID := make(map[string]*Case, len(cases))
	for _, c := range cases {
		byID[c.ID] = c
	}
	for id, override := range c.Overrides {
		target, ok := byID[id]
		if !ok {
			return fmt.Errorf("compat override references unknown case %q", id)
		}
		if override.Skip || override.Status == nil {
			continue
		}
		for _, expect := range target.expects() {
			if expect.Status >= 400 && *override.Status < 400 {
				return fmt.Errorf(
					"compat override %q would turn a rejection (%d) into a success (%d)",
					id, expect.Status, *override.Status,
				)
			}
		}
	}
	return nil
}

// Apply mutates a case with this compat override. It reports whether the case
// should be skipped.
func (c *Compat) Apply(target *Case) (skip bool, reason string, err error) {
	if c == nil {
		return false, "", nil
	}
	override, ok := c.Overrides[target.ID]
	if !ok {
		return false, "", nil
	}
	if override.Skip {
		return true, override.Reason, nil
	}
	for _, expect := range target.expects() {
		if override.Status != nil {
			expect.Status = *override.Status
		}
		if len(override.Headers) > 0 {
			if expect.Headers == nil {
				expect.Headers = make(map[string]HeaderAssertion, len(override.Headers))
			}
			for name, assertion := range override.Headers {
				expect.Headers[name] = assertion
			}
		}
		if override.Body != nil {
			body := *override.Body
			expect.Body = &body
		}
	}
	return false, "", nil
}

// OverrideCount returns the number of declared overrides.
func (c *Compat) OverrideCount() int {
	if c == nil {
		return 0
	}
	return len(c.Overrides)
}

// expects returns every expectation in a case.
func (c *Case) expects() []*Expect {
	if c.Expect != nil {
		return []*Expect{c.Expect}
	}
	expects := make([]*Expect, 0, len(c.Steps))
	for i := range c.Steps {
		expects = append(expects, &c.Steps[i].Expect)
	}
	return expects
}
