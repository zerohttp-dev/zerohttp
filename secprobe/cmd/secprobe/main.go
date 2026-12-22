// Command secprobe loads and runs security testkit cases against a fixture.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.zerohttp.dev/secprobe/runner"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "run":
		err = runCommand(os.Args[2:])
	case "validate":
		err = validateCommand(os.Args[2:])
	case "negative":
		err = negativeCommand(os.Args[2:])
	case "list":
		err = listCommand(os.Args[2:])
	case "coverage":
		err = coverageCommand(os.Args[2:])
	case "-h", "--help", "help":
		usage()
		return
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "secprobe:", err)
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `secprobe runs security conformance cases against a test fixture.

Usage:
  secprobe run --base-url http://127.0.0.1:8099 --cases ./cases [--manifest fixture.json] [--profile http|tls|mtls] [--compat compat/adapter.json] [--fail-on high] [--junit report.xml] [--sarif report.sarif] [--shard 1/4] [-v]
  secprobe validate --cases ./cases [--manifest fixture.json] [--profile http|tls|mtls]
  secprobe negative --manifest fixture.json --server-cmd "go run ./cmd/fixture" --cases ./cases [--base-url URL]
  secprobe list --cases ./cases [--group cors] [--severity high]
  secprobe coverage --cases ./cases [--format markdown|json] [--output coverage.md]
`)
}

func runCommand(args []string) error {
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	baseURL := flags.String("base-url", "http://127.0.0.1:8099", "fixture base URL")
	casesDir := flags.String("cases", "cases", "directory containing case files")
	failOn := flags.String("fail-on", "high", "minimum severity that fails the run")
	verbose := flags.Bool("v", false, "print every case result")
	noReset := flags.Bool("no-reset", false, "do not reset the fixture before each case")
	manifestPath := flags.String("manifest", "", "fixture manifest for capability filtering")
	profile := flags.String("profile", "http", "transport profile: http, tls, or mtls")
	compatPath := flags.String("compat", "", "compat file with declared per-case overrides")
	junitPath := flags.String("junit", "", "write a JUnit XML report to this file")
	sarifPath := flags.String("sarif", "", "write a SARIF 2.1.0 report to this file")
	shard := flags.String("shard", "", "run one shard of the corpus as index/count, for example 1/4")
	if err := flags.Parse(args); err != nil {
		return err
	}
	threshold := runner.SeverityRank(*failOn)
	if threshold < 0 {
		return fmt.Errorf("invalid --fail-on severity %q", *failOn)
	}
	shardIndex, shardCount, err := parseShard(*shard)
	if err != nil {
		return err
	}
	manifest, err := loadManifest(*manifestPath)
	if err != nil {
		return err
	}
	compat, err := loadCompat(*compatPath)
	if err != nil {
		return err
	}

	results, err := runner.Run(context.Background(), runner.Options{
		BaseURL:    *baseURL,
		CasesDir:   *casesDir,
		NoReset:    *noReset,
		Manifest:   manifest,
		Profile:    *profile,
		Compat:     compat,
		ShardIndex: shardIndex,
		ShardCount: shardCount,
	})
	if err != nil {
		return err
	}

	if *junitPath != "" {
		file, err := os.Create(*junitPath)
		if err != nil {
			return fmt.Errorf("create junit report: %w", err)
		}
		if err := runner.WriteJUnit(file, results); err != nil {
			_ = file.Close()
			return fmt.Errorf("write junit report: %w", err)
		}
		if err := file.Close(); err != nil {
			return fmt.Errorf("close junit report: %w", err)
		}
	}

	if *sarifPath != "" {
		file, err := os.Create(*sarifPath)
		if err != nil {
			return fmt.Errorf("create sarif report: %w", err)
		}
		if err := runner.WriteSARIF(file, results); err != nil {
			_ = file.Close()
			return fmt.Errorf("write sarif report: %w", err)
		}
		if err := file.Close(); err != nil {
			return fmt.Errorf("close sarif report: %w", err)
		}
	}

	passed, failed, skipped, failedAtThreshold := 0, 0, 0, 0
	for _, result := range results {
		if result.Skipped {
			skipped++
			if *verbose {
				fmt.Println(runner.DescribeSkip(result))
			}
			continue
		}
		if result.Passed() {
			passed++
			if *verbose {
				fmt.Printf("PASS %s (%s)\n", result.Case.ID, result.Case.Severity)
			}
			continue
		}
		failed++
		if runner.SeverityRank(result.Case.Severity) >= threshold {
			failedAtThreshold++
		}
		fmt.Println(runner.DescribeFailure(result))
	}

	fmt.Printf("\n%d passed, %d failed, %d skipped (%d failed at or above %s)\n",
		passed, failed, skipped, failedAtThreshold, *failOn)
	if failedAtThreshold > 0 {
		os.Exit(1)
	}
	return nil
}

func validateCommand(args []string) error {
	flags := flag.NewFlagSet("validate", flag.ContinueOnError)
	casesDir := flags.String("cases", "cases", "directory containing case files")
	manifestPath := flags.String("manifest", "", "fixture manifest to check case coverage")
	profile := flags.String("profile", "http", "transport profile: http, tls, or mtls")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if !runner.ValidProfile(*profile) {
		return fmt.Errorf("invalid --profile %q", *profile)
	}
	cases, err := runner.LoadDir(*casesDir)
	if err != nil {
		return err
	}
	groups := make(map[string]int)
	for _, c := range cases {
		groups[c.Group]++
	}
	fmt.Printf("%d cases valid (%d groups)\n", len(cases), len(groups))
	if *manifestPath == "" {
		return nil
	}
	manifest, err := runner.LoadManifest(*manifestPath)
	if err != nil {
		return err
	}
	runnable, skipped := 0, 0
	for _, c := range cases {
		if !c.AllowsProfile(*profile) {
			continue
		}
		if len(manifest.MissingCapabilities(c)) == 0 {
			runnable++
		} else {
			skipped++
		}
	}
	fmt.Printf("%d runnable under profile %s, %d skipped by manifest %s\n", runnable, *profile, skipped, manifest.Name)

	unguarded := manifest.UnguardedCapabilities(cases)
	if len(unguarded) > 0 {
		return fmt.Errorf("manifest %s declares capabilities with no guarding cases: %s",
			manifest.Name, strings.Join(unguarded, ", "))
	}
	fmt.Printf("%d declared capabilities have guarding cases\n", len(manifest.Capabilities))
	return nil
}

func negativeCommand(args []string) error {
	flags := flag.NewFlagSet("negative", flag.ContinueOnError)
	baseURL := flags.String("base-url", "http://127.0.0.1:8099", "fixture base URL")
	casesDir := flags.String("cases", "cases", "directory containing case files")
	manifestPath := flags.String("manifest", "", "fixture manifest")
	compatPath := flags.String("compat", "", "compat file with declared per-case overrides")
	serverCmd := flags.String("server-cmd", "", "command that starts the fixture on --base-url")
	disableEnv := flags.String("disable-env", "", "environment variable used to disable a group")
	readyTimeout := flags.Duration("ready-timeout", 20*time.Second, "time to wait for each fixture start")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *manifestPath == "" {
		return fmt.Errorf("negative control requires --manifest")
	}
	if *serverCmd == "" {
		return fmt.Errorf("negative control requires --server-cmd")
	}
	manifest, err := runner.LoadManifest(*manifestPath)
	if err != nil {
		return err
	}
	compat, err := loadCompat(*compatPath)
	if err != nil {
		return err
	}

	results, err := runner.RunNegative(context.Background(), runner.NegativeOptions{
		BaseURL:      *baseURL,
		CasesDir:     *casesDir,
		ServerCmd:    *serverCmd,
		DisableEnv:   *disableEnv,
		Manifest:     manifest,
		Compat:       compat,
		ReadyTimeout: *readyTimeout,
		Output:       os.Stderr,
	})
	if err != nil {
		return err
	}

	passed := 0
	skipped := 0
	failed := 0
	for _, result := range results {
		fmt.Println(runner.DescribeNegative(result))
		switch {
		case result.SkippedResult():
			skipped++
		case result.Passed():
			passed++
		default:
			failed++
		}
	}
	fmt.Printf("\n%d groups passed, %d failed, %d skipped\n", passed, failed, skipped)
	if failed > 0 {
		os.Exit(1)
	}
	return nil
}

func parseShard(value string) (int, int, error) {
	if value == "" {
		return 0, 0, nil
	}
	parts := strings.Split(value, "/")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("invalid --shard %q (want index/count)", value)
	}
	index, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, 0, fmt.Errorf("invalid --shard index %q", parts[0])
	}
	count, err := strconv.Atoi(parts[1])
	if err != nil {
		return 0, 0, fmt.Errorf("invalid --shard count %q", parts[1])
	}
	if count < 1 || index < 1 || index > count {
		return 0, 0, fmt.Errorf("invalid --shard %q (want 1 <= index <= count)", value)
	}
	return index, count, nil
}

func loadManifest(path string) (*runner.Manifest, error) {
	if path == "" {
		return nil, nil
	}
	return runner.LoadManifest(path)
}

func loadCompat(path string) (*runner.Compat, error) {
	if path == "" {
		return nil, nil
	}
	return runner.LoadCompat(path)
}

func coverageCommand(args []string) error {
	flags := flag.NewFlagSet("coverage", flag.ContinueOnError)
	casesDir := flags.String("cases", "cases", "directory containing case files")
	format := flags.String("format", "markdown", "report format: markdown or json")
	outputPath := flags.String("output", "", "write the report to this file instead of stdout")
	if err := flags.Parse(args); err != nil {
		return err
	}

	cases, err := runner.LoadDir(*casesDir)
	if err != nil {
		return err
	}
	report := runner.BuildCoverage(cases)

	write := func(output *os.File) error {
		switch *format {
		case "markdown", "md":
			return runner.WriteCoverageMarkdown(output, report)
		case "json":
			return runner.WriteCoverageJSON(output, report)
		default:
			return fmt.Errorf("invalid --format %q (want markdown or json)", *format)
		}
	}

	if *outputPath == "" {
		return write(os.Stdout)
	}
	file, err := os.Create(*outputPath)
	if err != nil {
		return fmt.Errorf("create coverage report: %w", err)
	}
	writeErr := write(file)
	if closeErr := file.Close(); writeErr == nil {
		writeErr = closeErr
	}
	return writeErr
}

func listCommand(args []string) error {
	flags := flag.NewFlagSet("list", flag.ContinueOnError)
	casesDir := flags.String("cases", "cases", "directory containing case files")
	group := flags.String("group", "", "only list this behavior group")
	severity := flags.String("severity", "", "only list this severity")
	if err := flags.Parse(args); err != nil {
		return err
	}
	cases, err := runner.LoadDir(*casesDir)
	if err != nil {
		return err
	}
	sort.Slice(cases, func(i, j int) bool { return cases[i].ID < cases[j].ID })
	for _, c := range cases {
		if *group != "" && c.Group != *group {
			continue
		}
		if *severity != "" && c.Severity != *severity {
			continue
		}
		fmt.Printf("%-40s %-16s %s\n", c.ID, c.Group, c.Severity)
	}
	return nil
}
