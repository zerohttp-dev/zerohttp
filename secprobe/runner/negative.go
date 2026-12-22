package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// NegativeOptions configures a runner-driven negative control. The runner
// starts the fixture once per claimed group with the group disabled and
// requires every non-exempt case guarding the group to fail.
type NegativeOptions struct {
	BaseURL      string
	CasesDir     string
	ServerCmd    string
	DisableEnv   string
	Manifest     *Manifest
	Compat       *Compat
	Client       *http.Client
	ReadyTimeout time.Duration
	Output       io.Writer
}

// GroupResult is the negative-control outcome for one group.
type GroupResult struct {
	Group             string
	GuardingCases     int
	GuardFailures     int
	GuardPasses       int
	GuardSkipped      int
	Exempt            int
	UnexpectedPasses  []string
	OutsideFailures   int
	OutsideFailureIDs []string
	PassedCases       int
	Skipped           int
	GroupSkipped      bool
	SkipReason        string
	StartErr          error
	RunErr            error
	MetadataErr       error
}

// Passed reports whether every non-skipped guarding case failed when the
// group was disabled, without breaking cases outside the group.
func (r GroupResult) Passed() bool {
	return r.StartErr == nil && r.RunErr == nil && r.MetadataErr == nil &&
		!r.GroupSkipped &&
		r.OutsideFailures == 0 && r.GuardPasses == 0 && r.GuardFailures > 0
}

// SkippedResult reports whether the group produced no negative evidence but
// also no failures. A skipped group is not a pass.
func (r GroupResult) SkippedResult() bool {
	return r.StartErr == nil && r.RunErr == nil && r.MetadataErr == nil &&
		r.GroupSkipped && r.OutsideFailures == 0 && r.GuardPasses == 0
}

// SummarizeNegative evaluates one disabled-group run. A case must fail only
// when the disabled group is one of its negative guards. Skipped cases cannot
// provide evidence, so a group with no runnable guards is reported as skipped
// rather than passed.
func SummarizeNegative(group string, results []CaseResult) GroupResult {
	result := GroupResult{Group: group}
	for _, caseResult := range results {
		c := caseResult.Case
		guardsGroup := slices.Contains(c.NegativeGuards(), group)
		if guardsGroup {
			result.GuardingCases++
		}
		if c.NegativeExempt() && c.Group == group {
			result.Exempt++
		}

		switch {
		case caseResult.Skipped:
			result.Skipped++
			if guardsGroup {
				result.GuardSkipped++
			}
		case caseResult.Passed():
			result.PassedCases++
			if guardsGroup {
				result.GuardPasses++
				result.UnexpectedPasses = append(result.UnexpectedPasses, c.ID)
			}
		default:
			if guardsGroup {
				result.GuardFailures++
			} else {
				result.OutsideFailures++
				result.OutsideFailureIDs = append(result.OutsideFailureIDs, c.ID)
			}
		}
	}

	switch {
	case result.GuardingCases == 0 && result.Exempt > 0:
		result.GroupSkipped = true
		result.SkipReason = "every case in the group declares a negative-control exemption"
	case result.GuardingCases == 0:
		result.RunErr = fmt.Errorf("no case declares %s as a negative guard", group)
	case result.GuardFailures == 0 && result.GuardPasses == 0:
		result.GroupSkipped = true
		result.SkipReason = "all guarding cases were skipped under this profile"
	}
	return result
}

func (o *NegativeOptions) normalize() {
	if o.BaseURL == "" {
		o.BaseURL = "http://127.0.0.1:8099"
	}
	if o.CasesDir == "" {
		o.CasesDir = "cases"
	}
	if o.DisableEnv == "" && o.Manifest != nil {
		o.DisableEnv = o.Manifest.DisableEnv
	}
	if o.DisableEnv == "" {
		o.DisableEnv = "SECPROBE_DISABLE_MIDDLEWARE"
	}
	if o.Client == nil {
		o.Client = &http.Client{Timeout: 20 * time.Second}
	}
	if o.ReadyTimeout <= 0 {
		o.ReadyTimeout = 20 * time.Second
	}
	if o.Output == nil {
		o.Output = os.Stderr
	}
}

// RunNegative executes the negative control for every root capability in the
// manifest. The server command must listen on BaseURL and honor DisableEnv.
func RunNegative(ctx context.Context, opts NegativeOptions) ([]GroupResult, error) {
	opts.normalize()
	if opts.ServerCmd == "" {
		return nil, errors.New("negative control requires a server command")
	}
	if opts.Manifest == nil {
		return nil, errors.New("negative control requires a manifest")
	}

	groups := opts.Manifest.Groups()
	if len(groups) == 0 {
		return nil, errors.New("manifest declares no middleware groups")
	}

	results := make([]GroupResult, 0, len(groups))
	for _, group := range groups {
		if err := ctx.Err(); err != nil {
			return results, err
		}
		results = append(results, runNegativeGroup(ctx, opts, group))
	}
	return results, nil
}

func runNegativeGroup(ctx context.Context, opts NegativeOptions, group string) GroupResult {
	result := GroupResult{Group: group}

	groupCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	cmd := exec.CommandContext(groupCtx, "sh", "-c", opts.ServerCmd)
	configureProcess(cmd)
	cmd.Env = append(os.Environ(), opts.DisableEnv+"="+group)
	cmd.Stdout = opts.Output
	cmd.Stderr = opts.Output

	if err := cmd.Start(); err != nil {
		result.StartErr = fmt.Errorf("start fixture: %w", err)
		return result
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()

	meta, err := waitForFixture(groupCtx, opts.Client, opts.BaseURL, group, opts.ReadyTimeout)
	if err != nil {
		result.MetadataErr = err
		stopCommand(cmd, waitCh)
		return result
	}
	if !containsFold(meta.Disabled, group) {
		result.MetadataErr = fmt.Errorf(
			"fixture did not report disabled group %q (reported %v)",
			group, meta.Disabled,
		)
		stopCommand(cmd, waitCh)
		return result
	}

	runResults, err := Run(ctx, Options{
		BaseURL:       opts.BaseURL,
		CasesDir:      opts.CasesDir,
		Client:        opts.Client,
		Manifest:      opts.Manifest,
		Compat:        opts.Compat,
		AllowDisabled: true,
	})
	stopCommand(cmd, waitCh)
	if err != nil {
		result.RunErr = err
		return result
	}

	return SummarizeNegative(group, runResults)
}

func waitForFixture(
	ctx context.Context,
	client *http.Client,
	baseURL string,
	group string,
	timeout time.Duration,
) (*fixtureMetadata, error) {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		meta, err := fetchFixtureMetadata(ctx, client, baseURL)
		if err == nil {
			if containsFold(meta.Disabled, group) {
				return meta, nil
			}
			return meta, nil
		}
		lastErr = err
		if time.Now().After(deadline) {
			if lastErr == nil {
				lastErr = errors.New("timed out")
			}
			return nil, fmt.Errorf("fixture did not become ready within %s: %w", timeout, lastErr)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// stopCommand asks the fixture to shut down and falls back to killing it.
func stopCommand(cmd *exec.Cmd, waitCh <-chan error) {
	if cmd.Process == nil {
		return
	}
	terminateCommand(cmd)
	select {
	case <-waitCh:
		return
	case <-time.After(3 * time.Second):
		killCommand(cmd)
		<-waitCh
	}
}

func containsFold(values []string, target string) bool {
	for _, value := range values {
		if strings.EqualFold(value, target) {
			return true
		}
	}
	return false
}

// Decode negative result reporting helpers for the CLI.

// DescribeNegative formats one group outcome.
func DescribeNegative(result GroupResult) string {
	switch {
	case result.StartErr != nil:
		return fmt.Sprintf("FAIL %s (start): %v", result.Group, result.StartErr)
	case result.MetadataErr != nil:
		return fmt.Sprintf("FAIL %s (metadata): %v", result.Group, result.MetadataErr)
	case result.RunErr != nil:
		return fmt.Sprintf("FAIL %s (run): %v", result.Group, result.RunErr)
	case result.OutsideFailures > 0:
		return fmt.Sprintf("FAIL %s: disabling it broke %d case(s) outside the group: %s",
			result.Group, result.OutsideFailures, strings.Join(result.OutsideFailureIDs, ", "))
	case result.GuardPasses > 0:
		return fmt.Sprintf("FAIL %s: %d guarding case(s) still passed: %s",
			result.Group, result.GuardPasses, strings.Join(result.UnexpectedPasses, ", "))
	case result.SkippedResult():
		if result.GuardSkipped > 0 {
			return fmt.Sprintf("SKIP %s: %s (%d guarding case(s) skipped)",
				result.Group, result.SkipReason, result.GuardSkipped)
		}
		return fmt.Sprintf("SKIP %s: %s (%d exempt case(s))",
			result.Group, result.SkipReason, result.Exempt)
	case result.GuardFailures == 0:
		return fmt.Sprintf("FAIL %s: no guarding case failed", result.Group)
	default:
		return fmt.Sprintf("PASS %s: %d/%d guarding case(s) failed, %d exempt, 0 outside, %d passed, %d skipped",
			result.Group, result.GuardFailures, result.GuardingCases, result.Exempt, result.PassedCases, result.Skipped)
	}
}
