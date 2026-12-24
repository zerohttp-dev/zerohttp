// Command zhclient generates standalone clients from OpenAPI 3.1 documents.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"go.zerohttp.dev/zerohttp/v2/openapi"
	"go.zerohttp.dev/zerohttp/v2/openapi/clientgen"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, os.Stdin))
}

func run(args []string, stdout, stderr io.Writer, stdin io.Reader) int {
	if len(args) < 1 {
		usage(stderr)
		return 2
	}

	switch args[0] {
	case "generate":
		if err := generate(args[1:], stderr, stdin); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return 1
		}
	case "version":
		_, _ = fmt.Fprintln(stdout, clientgen.Version)
	case "help", "-h", "--help":
		usage(stderr)
	default:
		_, _ = fmt.Fprintf(stderr, "zhclient: unknown command %q\n\n", args[0])
		usage(stderr)
		return 2
	}
	return 0
}

func generate(args []string, stderr io.Writer, stdin io.Reader) error {
	flags := flag.NewFlagSet("generate", flag.ContinueOnError)
	flags.SetOutput(io.Discard)

	spec := flags.String("spec", "", "OpenAPI JSON file, or - for stdin")
	out := flags.String("out", "", "output directory")
	pkg := flags.String("package", "", "Go package name")
	module := flags.String("module", "", "module path for a new go.mod")
	lang := flags.String("lang", "go", "output language")
	check := flags.Bool("check", false, "verify output instead of writing it")
	allowAny := flags.Bool("allow-any", false, "emit json.RawMessage for unconstrained schemas")

	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			usage(stderr)
			return nil
		}
		return fmt.Errorf("zhclient: %w", err)
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("zhclient: unexpected arguments: %v", flags.Args())
	}
	if *spec == "" {
		return fmt.Errorf("zhclient: -spec is required")
	}
	if *out == "" {
		return fmt.Errorf("zhclient: -out is required")
	}
	if *pkg == "" {
		return fmt.Errorf("zhclient: -package is required")
	}

	data, err := readSpec(*spec, stdin)
	if err != nil {
		return err
	}

	var doc openapi.Document
	if err := json.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("zhclient: parse %s as OpenAPI JSON: %w", *spec, err)
	}

	return clientgen.Generate(&doc, clientgen.Options{
		Language: *lang,
		Out:      *out,
		Package:  *pkg,
		Module:   *module,
		Check:    *check,
		AllowAny: *allowAny,
	})
}

func readSpec(path string, stdin io.Reader) ([]byte, error) {
	if path == "-" {
		data, err := io.ReadAll(stdin)
		if err != nil {
			return nil, fmt.Errorf("zhclient: read stdin: %w", err)
		}
		return data, nil
	}
	data, err := os.ReadFile(path) //nolint:gosec // the caller chooses the spec path
	if err != nil {
		return nil, fmt.Errorf("zhclient: read spec: %w", err)
	}
	return data, nil
}

func usage(w io.Writer) {
	_, _ = fmt.Fprint(w, `zhclient generates standalone clients from OpenAPI 3.1 documents.

Usage:
  zhclient generate -spec openapi.json -out ./client -package client [options]
  zhclient version

Generate options:
  -spec path      OpenAPI JSON document, or - for stdin (required)
  -out dir        output directory (required)
  -package name   Go package name (required)
  -module path    module path for a new go.mod
  -lang name      output language (default "go")
  -check          verify output instead of writing it
  -allow-any      emit json.RawMessage for unconstrained schemas
`)
}
