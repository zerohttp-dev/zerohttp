package runner

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	cweReferencePattern  = regexp.MustCompile(`(?i)\bCWE-([0-9]+)\b`)
	asvsReferencePattern = regexp.MustCompile(`(?i)\bASVS(?:\s+|-)([0-9][0-9.]*)`)
)

// CoverageReport summarizes which groups and referenced controls the corpus
// covers. Controls are extracted from case reference strings.
type CoverageReport struct {
	Cases  int               `json:"cases"`
	Groups []CoverageGroup   `json:"groups"`
	CWEs   []CoverageControl `json:"cwes"`
	ASVS   []CoverageControl `json:"asvs"`
}

// CoverageGroup describes one behavior group's case counts and references.
type CoverageGroup struct {
	Group          string   `json:"group"`
	Cases          int      `json:"cases"`
	GuardingCases  int      `json:"guardingCases"`
	HighOrCritical int      `json:"highOrCritical"`
	CWEs           []string `json:"cwes"`
	ASVS           []string `json:"asvs"`
}

// CoverageControl describes the cases that cite one control identifier.
type CoverageControl struct {
	ID              string   `json:"id"`
	Cases           int      `json:"cases"`
	Groups          []string `json:"groups"`
	HighestSeverity string   `json:"highestSeverity"`
}

// BuildCoverage derives a coverage report from the loaded corpus.
func BuildCoverage(cases []*Case) CoverageReport {
	report := CoverageReport{Cases: len(cases)}

	type groupState struct {
		entry CoverageGroup
		cwes  stringSet
		asvs  stringSet
	}

	groups := make(map[string]*groupState)
	cwes := make(map[string]*controlState)
	asvs := make(map[string]*controlState)

	getGroup := func(name string) *groupState {
		state, ok := groups[name]
		if !ok {
			state = &groupState{
				entry: CoverageGroup{Group: name},
				cwes:  newStringSet(),
				asvs:  newStringSet(),
			}
			groups[name] = state
		}
		return state
	}
	getControl := func(index map[string]*controlState, id string) *controlState {
		state, ok := index[id]
		if !ok {
			state = &controlState{
				entry:  CoverageControl{ID: id},
				groups: newStringSet(),
			}
			index[id] = state
		}
		return state
	}

	for _, c := range cases {
		if c == nil {
			continue
		}
		group := getGroup(c.Group)
		group.entry.Cases++
		if !c.NegativeExempt() {
			group.entry.GuardingCases++
		}
		if SeverityRank(c.Severity) >= SeverityRank("high") {
			group.entry.HighOrCritical++
		}

		caseCWEs := newStringSet()
		caseASVS := newStringSet()
		for _, reference := range c.References {
			for _, match := range cweReferencePattern.FindAllStringSubmatch(reference, -1) {
				caseCWEs.add("CWE-" + match[1])
			}
			for _, match := range asvsReferencePattern.FindAllStringSubmatch(reference, -1) {
				caseASVS.add("ASVS-" + strings.TrimSuffix(match[1], "."))
			}
		}

		for _, id := range caseCWEs.sortedByCWE() {
			group.cwes[id] = true
			control := getControl(cwes, id)
			control.entry.Cases++
			control.groups[c.Group] = true
			control.highest = higherSeverity(control.highest, c.Severity)
		}
		for _, id := range caseASVS.sorted() {
			group.asvs[id] = true
			control := getControl(asvs, id)
			control.entry.Cases++
			control.groups[c.Group] = true
			control.highest = higherSeverity(control.highest, c.Severity)
		}
	}

	report.Groups = make([]CoverageGroup, 0, len(groups))
	for _, state := range groups {
		state.entry.CWEs = state.cwes.sortedByCWE()
		state.entry.ASVS = state.asvs.sorted()
		report.Groups = append(report.Groups, state.entry)
	}
	sort.Slice(report.Groups, func(i, j int) bool {
		return report.Groups[i].Group < report.Groups[j].Group
	})

	report.CWEs = controlsFrom(cwes)
	report.ASVS = controlsFrom(asvs)
	return report
}

// WriteCoverageMarkdown writes the coverage report as Markdown tables.
func WriteCoverageMarkdown(w io.Writer, report CoverageReport) error {
	groups := len(report.Groups)
	if _, err := fmt.Fprintf(w, "# secprobe coverage\n\n%d cases across %d groups.\n\n", report.Cases, groups); err != nil {
		return err
	}

	if _, err := io.WriteString(w, "## Groups\n\n| Group | Cases | Guarding | High or critical | CWE | ASVS |\n| --- | ---: | ---: | ---: | --- | --- |\n"); err != nil {
		return err
	}
	for _, group := range report.Groups {
		if _, err := fmt.Fprintf(w, "| %s | %d | %d | %d | %s | %s |\n",
			group.Group, group.Cases, group.GuardingCases, group.HighOrCritical,
			joinOrDash(group.CWEs), joinOrDash(group.ASVS)); err != nil {
			return err
		}
	}

	if _, err := io.WriteString(w, "\n## CWE coverage\n\n"); err != nil {
		return err
	}
	if len(report.CWEs) == 0 {
		if _, err := io.WriteString(w, "_No CWE references are present in the corpus._\n"); err != nil {
			return err
		}
	} else {
		if _, err := io.WriteString(w, "| CWE | Cases | Groups | Highest severity |\n| --- | ---: | --- | --- |\n"); err != nil {
			return err
		}
		for _, control := range report.CWEs {
			if _, err := fmt.Fprintf(w, "| %s | %d | %s | %s |\n",
				control.ID, control.Cases, joinOrDash(control.Groups), control.HighestSeverity); err != nil {
				return err
			}
		}
	}

	if _, err := io.WriteString(w, "\n## OWASP ASVS coverage\n\n"); err != nil {
		return err
	}
	if len(report.ASVS) == 0 {
		if _, err := io.WriteString(w, "_No ASVS references are present in the corpus._\n"); err != nil {
			return err
		}
	} else {
		if _, err := io.WriteString(w, "| ASVS | Cases | Groups | Highest severity |\n| --- | ---: | --- | --- |\n"); err != nil {
			return err
		}
		for _, control := range report.ASVS {
			if _, err := fmt.Fprintf(w, "| %s | %d | %s | %s |\n",
				control.ID, control.Cases, joinOrDash(control.Groups), control.HighestSeverity); err != nil {
				return err
			}
		}
	}
	_, err := io.WriteString(w, "\n")
	return err
}

// WriteCoverageJSON writes the coverage report as indented JSON.
func WriteCoverageJSON(w io.Writer, report CoverageReport) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(report)
}

func controlsFrom(index map[string]*controlState) []CoverageControl {
	controls := make([]CoverageControl, 0, len(index))
	for _, state := range index {
		state.entry.Groups = state.groups.sorted()
		state.entry.HighestSeverity = state.highest
		controls = append(controls, state.entry)
	}
	sort.Slice(controls, func(i, j int) bool {
		left, right := controls[i].ID, controls[j].ID
		leftNumber, leftErr := strconv.Atoi(strings.TrimPrefix(left, "CWE-"))
		rightNumber, rightErr := strconv.Atoi(strings.TrimPrefix(right, "CWE-"))
		if leftErr == nil && rightErr == nil && strings.HasPrefix(left, "CWE-") && strings.HasPrefix(right, "CWE-") {
			return leftNumber < rightNumber
		}
		return left < right
	})
	return controls
}

func higherSeverity(current, candidate string) string {
	if SeverityRank(candidate) > SeverityRank(current) {
		return candidate
	}
	return current
}

func joinOrDash(values []string) string {
	if len(values) == 0 {
		return "-"
	}
	return strings.Join(values, ", ")
}

type controlState struct {
	entry   CoverageControl
	groups  stringSet
	highest string
}

type stringSet map[string]bool

func newStringSet() stringSet {
	return make(stringSet)
}

func (s stringSet) add(value string) {
	s[value] = true
}

func (s stringSet) sorted() []string {
	values := make([]string, 0, len(s))
	for value := range s {
		values = append(values, value)
	}
	sort.Strings(values)
	return values
}

func (s stringSet) sortedByCWE() []string {
	values := s.sorted()
	sort.SliceStable(values, func(i, j int) bool {
		left, leftErr := strconv.Atoi(strings.TrimPrefix(values[i], "CWE-"))
		right, rightErr := strconv.Atoi(strings.TrimPrefix(values[j], "CWE-"))
		if leftErr != nil || rightErr != nil {
			return values[i] < values[j]
		}
		return left < right
	})
	return values
}
