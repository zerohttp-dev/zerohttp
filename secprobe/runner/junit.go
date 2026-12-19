package runner

import (
	"encoding/xml"
	"io"
	"strconv"
	"strings"
	"time"
)

// WriteJUnit writes results as a JUnit XML report with one testcase per case.
// Assertion failures become <failure> elements, runner errors become <error>,
// and skipped cases become <skipped>. Durations cover each case's reset and
// execution time.
func WriteJUnit(w io.Writer, results []CaseResult) error {
	suite := junitTestSuite{
		Name:  "secprobe",
		Tests: len(results),
	}
	var total time.Duration
	for _, result := range results {
		total += result.Duration

		testCase := junitTestCase{
			ClassName: result.Group(),
			Name:      result.Name(),
			Time:      junitSeconds(result.Duration),
		}
		if result.Case != nil && result.Case.Severity != "" {
			testCase.Properties = &junitProperties{Properties: []junitProperty{{
				Name:  "severity",
				Value: result.Case.Severity,
			}}}
		}

		switch {
		case result.Skipped:
			suite.Skipped++
			testCase.Skipped = &junitMessage{Message: result.SkipReason}
		case result.Err != nil:
			suite.Errors++
			testCase.Error = junitOutcome(result.FailureLines())
		case len(result.Failures) > 0:
			suite.Failures++
			testCase.Failure = junitOutcome(result.FailureLines())
		}

		suite.TestCases = append(suite.TestCases, testCase)
	}
	suite.Time = junitSeconds(total)

	if _, err := io.WriteString(w, xml.Header); err != nil {
		return err
	}
	encoder := xml.NewEncoder(w)
	encoder.Indent("", "  ")
	if err := encoder.Encode(suite); err != nil {
		return err
	}
	_, err := io.WriteString(w, "\n")
	return err
}

// Group returns the case group, or an empty string when the result has no case.
func (r CaseResult) Group() string {
	if r.Case == nil {
		return ""
	}
	return r.Case.Group
}

// Name returns the case ID, or an empty string when the result has no case.
func (r CaseResult) Name() string {
	if r.Case == nil {
		return ""
	}
	return r.Case.ID
}

// FailureLines combines step failures and a runner error into report text.
func (r CaseResult) FailureLines() []string {
	lines := append([]string(nil), r.Failures...)
	if r.Err != nil {
		lines = append(lines, r.Err.Error())
	}
	return lines
}

func junitOutcome(lines []string) *junitMessage {
	body := strings.Join(lines, "\n")
	message := body
	if first, _, ok := strings.Cut(body, "\n"); ok {
		message = first
	}
	return &junitMessage{Message: message, Body: body}
}

func junitSeconds(d time.Duration) string {
	return strconv.FormatFloat(d.Seconds(), 'f', 3, 64)
}

type junitTestSuite struct {
	XMLName   xml.Name        `xml:"testsuite"`
	Name      string          `xml:"name,attr"`
	Tests     int             `xml:"tests,attr"`
	Failures  int             `xml:"failures,attr"`
	Errors    int             `xml:"errors,attr"`
	Skipped   int             `xml:"skipped,attr"`
	Time      string          `xml:"time,attr"`
	TestCases []junitTestCase `xml:"testcase"`
}

type junitTestCase struct {
	ClassName  string           `xml:"classname,attr"`
	Name       string           `xml:"name,attr"`
	Time       string           `xml:"time,attr"`
	Properties *junitProperties `xml:"properties,omitempty"`
	Failure    *junitMessage    `xml:"failure,omitempty"`
	Error      *junitMessage    `xml:"error,omitempty"`
	Skipped    *junitMessage    `xml:"skipped,omitempty"`
}

type junitProperties struct {
	Properties []junitProperty `xml:"property"`
}

type junitProperty struct {
	Name  string `xml:"name,attr"`
	Value string `xml:"value,attr"`
}

type junitMessage struct {
	Message string `xml:"message,attr"`
	Body    string `xml:",chardata"`
}
