# SDK repository example

This directory shows how to keep a generated zerohttp client in its own
repository, verify it, and publish it as a Go module.

The server owns generation. The SDK repository owns its `go.mod`, release tags,
and CI.

## Layout

```
api-server/
  cmd/sdk/main.go            collects the document and writes the SDK
  go.mod                     pins the zerohttp version

users-sdk/
  go.mod                     module example.com/sdk/users
  usersapi/
    client.gen.go
    doc.gen.go
    models.gen.go
    params.gen.go
    zhclient.lock
  .github/workflows/verify.yaml
```

Keep the generated package in a subdirectory when the repository may hold more
than one package. Tag it as `usersapi/v1.2.0`. If the repository holds exactly
one package, the generated files may live at the repository root and be tagged
as `v1.2.0`. The lock file records the input document hash; set
`Options.IncludeDocument` if you also want a copy of the spec.

## Generate from the server

The server already has the document after `openapi.Collect`. A small command in
the server repository writes the SDK checkout:

```go
// cmd/sdk/main.go
func main() {
    check := flag.Bool("check", false, "verify generated output")
    flag.Parse()

    doc, err := api.Document()
    if err != nil {
        log.Fatal(err)
    }
    err = clientgen.Generate(doc, clientgen.Options{
        Out:     "../users-sdk/usersapi",
        Package: "usersapi",
        Check:   *check,
    })
    if err != nil {
        log.Fatal(err)
    }
}
```

`api.Document()` is the server's document builder. It must return the same
`*openapi.Document` that `openapi.Collect` produces for the running server.
Generation therefore sees the handlers, structs, and validation tags directly,
with no exported spec and no second source of truth.

Run `go run ./cmd/sdk` locally to write the SDK, and commit the result in the
SDK repository. The server's CI checks out the SDK and runs
`go run ./cmd/sdk -check`; that call reads the committed files and fails without
writing when they are out of date.

## SDK repository setup

```sh
mkdir users-sdk && cd users-sdk
git init
go mod init example.com/sdk/users
```

The first server-side generation creates `usersapi/` and its generated files.
Do not pass `Module`: the output is a package below the repository root, so the
root `go.mod` is the module. Run `go mod tidy` and commit the generated files.

## CI

Copy [`verify.yaml`](.github/workflows/verify.yaml) into the SDK repository. It
builds, vets, and tests the package on every pull request.

Drift is checked by the server repository, because generation runs from server
code. The SDK repository does not need the generator or a spec file.

## Release

```sh
go test ./...
git tag usersapi/v1.2.0
git push origin usersapi/v1.2.0
```

Consumers then use a normal module requirement:

```sh
go get example.com/sdk/users/usersapi@v1.2.0
```

Generated code requires a minimum `go.zerohttp.dev/client/v2` version, recorded
in `go.mod` and `zhclient.lock`. Bump the runtime deliberately with
`go get go.zerohttp.dev/client/v2@v2.5.0` and run the SDK tests.

## Consumers

```go
import usersapi "example.com/sdk/users/usersapi"

c, err := usersapi.NewClient(
    zhclient.WithBaseURL("https://api.example.com"),
    zhclient.WithSecurityBearerToken(usersapi.SecurityBearerAuth, token),
)
```

The generated package never imports the server application, so the SDK can be
published from a separate repository and consumed from any Go program.
