package runner

import (
	"encoding/json"
	"io"
	"path/filepath"
	"sort"
	"strings"
)

const (
	sarifSchemaVersion = "2.1.0"
	sarifSchemaURL     = "https://json.schemastore.org/sarif-2.1.0.json"
	sarifToolName      = "secprobe"
)

// WriteSARIF writes results as a SARIF 2.1.0 log for code scanning. Passed
// cases are omitted, failures and runner errors become results, and skipped
// cases are reported with level "none" so downstream coverage stays visible.
func WriteSARIF(w io.Writer, results []CaseResult) error {
	rules := make(map[string]sarifRule, len(results))
	var ruleIDs []string
	payload := make([]sarifResult, 0, len(results))

	for _, result := range results {
		if result.Passed() {
			continue
		}
		ruleID := "secprobe"
		if result.Case != nil {
			ruleID = result.Case.ID
		}
		if _, ok := rules[ruleID]; !ok {
			rules[ruleID] = sarifRuleFor(ruleID, result)
			ruleIDs = append(ruleIDs, ruleID)
		}
		payload = append(payload, sarifResultFor(ruleID, result))
	}

	sort.Strings(ruleIDs)
	orderedRules := make([]sarifRule, 0, len(ruleIDs))
	for _, id := range ruleIDs {
		orderedRules = append(orderedRules, rules[id])
	}

	log := sarifLog{
		Schema:  sarifSchemaURL,
		Version: sarifSchemaVersion,
		Runs: []sarifRun{{
			Tool: sarifTool{Driver: sarifDriver{
				Name:  sarifToolName,
				Rules: orderedRules,
			}},
			Results: payload,
		}},
	}

	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(log)
}

func sarifRuleFor(ruleID string, result CaseResult) sarifRule {
	rule := sarifRule{
		ID:   ruleID,
		Name: ruleID,
	}
	if result.Case == nil {
		rule.ShortDescription = sarifMessage{Text: "secprobe runner result"}
		rule.DefaultConfiguration = sarifConfiguration{Level: "error"}
		return rule
	}
	rule.ShortDescription = sarifMessage{Text: result.Case.Name}
	rule.DefaultConfiguration = sarifConfiguration{Level: sarifLevel(result.Case.Severity)}
	properties := map[string]any{
		"severity":          result.Case.Severity,
		"group":             result.Case.Group,
		"security-severity": sarifSecuritySeverity(result.Case.Severity),
	}
	if len(result.Case.References) > 0 {
		tags := append([]string{"security"}, result.Case.References...)
		properties["tags"] = tags
	}
	rule.Properties = properties
	return rule
}

func sarifResultFor(ruleID string, result CaseResult) sarifResult {
	level := sarifLevel(caseSeverity(result))
	status := "failed"
	message := strings.Join(result.FailureLines(), "\n")
	switch {
	case result.Skipped:
		level = "none"
		status = "skipped"
		message = "Skipped: " + result.SkipReason
	case result.Err != nil:
		level = "error"
		status = "error"
	case message == "":
		message = "case failed without a detail"
	}

	payload := sarifResult{
		RuleID:  ruleID,
		Level:   level,
		Message: sarifMessage{Text: message},
		Properties: map[string]any{
			"status": status,
		},
	}
	if result.Case != nil {
		payload.Properties["group"] = result.Case.Group
		payload.Properties["severity"] = result.Case.Severity
		if source := result.Case.SourcePath(); source != "" {
			payload.Locations = []sarifLocation{{
				PhysicalLocation: sarifPhysicalLocation{
					ArtifactLocation: sarifArtifactLocation{URI: filepath.ToSlash(source)},
					Region:           sarifRegion{StartLine: 1},
				},
			}}
		}
	}
	return payload
}

func caseSeverity(result CaseResult) string {
	if result.Case == nil {
		return ""
	}
	return result.Case.Severity
}

func sarifLevel(severity string) string {
	switch severity {
	case "critical", "high":
		return "error"
	case "medium":
		return "warning"
	case "low":
		return "note"
	default:
		return "none"
	}
}

func sarifSecuritySeverity(severity string) string {
	switch severity {
	case "critical":
		return "9.5"
	case "high":
		return "8.0"
	case "medium":
		return "5.5"
	case "low":
		return "3.0"
	default:
		return "0.0"
	}
}

type sarifLog struct {
	Schema  string     `json:"$schema"`
	Version string     `json:"version"`
	Runs    []sarifRun `json:"runs"`
}

type sarifRun struct {
	Tool    sarifTool     `json:"tool"`
	Results []sarifResult `json:"results"`
}

type sarifTool struct {
	Driver sarifDriver `json:"driver"`
}

type sarifDriver struct {
	Name  string      `json:"name"`
	Rules []sarifRule `json:"rules"`
}

type sarifRule struct {
	ID                   string             `json:"id"`
	Name                 string             `json:"name,omitempty"`
	ShortDescription     sarifMessage       `json:"shortDescription"`
	DefaultConfiguration sarifConfiguration `json:"defaultConfiguration"`
	Properties           map[string]any     `json:"properties,omitempty"`
}

type sarifConfiguration struct {
	Level string `json:"level"`
}

type sarifResult struct {
	RuleID     string          `json:"ruleId"`
	Level      string          `json:"level"`
	Message    sarifMessage    `json:"message"`
	Locations  []sarifLocation `json:"locations,omitempty"`
	Properties map[string]any  `json:"properties,omitempty"`
}

type sarifMessage struct {
	Text string `json:"text"`
}

type sarifLocation struct {
	PhysicalLocation sarifPhysicalLocation `json:"physicalLocation"`
}

type sarifPhysicalLocation struct {
	ArtifactLocation sarifArtifactLocation `json:"artifactLocation"`
	Region           sarifRegion           `json:"region"`
}

type sarifArtifactLocation struct {
	URI string `json:"uri"`
}

type sarifRegion struct {
	StartLine int `json:"startLine"`
}
