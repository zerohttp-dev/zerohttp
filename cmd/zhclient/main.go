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
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	switch os.Args[1] {
	case "generate":
		if err := generate(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "version":
		fmt.Println(clientgen.Version)
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "zhclient: unknown command %q\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func generate(args []string) error {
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
			usage()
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

	data, err := readSpec(*spec)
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

func readSpec(path string) ([]byte, error) {
	if path == "-" {
		data, err := io.ReadAll(os.Stdin)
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

func usage() {
	fmt.Fprint(os.Stderr, `zhclient generates standalone clients from OpenAPI 3.1 documents.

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
