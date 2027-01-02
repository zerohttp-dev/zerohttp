package fixture

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/compress"
	"go.zerohttp.dev/zerohttp/v2/middleware/etag"
)

// staticFiles is the embedded tree served by FilesFS. Embedded files have a
// zero modification time, so their ETags are derived from content.
//
//go:embed testdata/static
var staticFiles embed.FS

var staticDir = struct {
	sync.Once
	public string
}{}

// registerStatic mounts the static handlers used by the static case group.
// The direct static routes are not middleware-backed, so disabling a group
// never removes them. The composition route opts into ETag and compression
// through a group so the negative control can disable each layer.
func (s *State) registerStatic(app *zh.Server) {
	sub, err := fs.Sub(staticFiles, "testdata/static")
	if err != nil {
		panic(err)
	}
	app.FilesFS("/tests/static/fs", sub, "")
	app.FilesDir("/tests/static/dir", staticPublicDir())
	app.Group(func(g zh.Router) {
		g.Use(
			s.middleware("etag", etag.New()),
			s.middleware("compress", compress.New(compress.Config{})),
		)
		g.FilesFS("/tests/composition/static-etag-compress", sub, "")
	})
}

// staticPublicDir builds an on-disk tree with a symlink that escapes its root.
// The tree is created once per process because FilesDir opens the directory on
// every request and the negative control builds many servers.
func staticPublicDir() string {
	staticDir.Do(func() {
		root, err := os.MkdirTemp("", "secprobe-static-")
		if err != nil {
			panic(err)
		}
		public := filepath.Join(root, "public")
		if err := os.MkdirAll(filepath.Join(public, "sub"), 0o755); err != nil {
			panic(err)
		}
		if err := os.MkdirAll(filepath.Join(public, "listing"), 0o755); err != nil {
			panic(err)
		}
		files := map[string]string{
			filepath.Join(root, "secret.txt"):          "do not serve",
			filepath.Join(public, "hello.txt"):         "hello static\n",
			filepath.Join(public, "sub", "index.html"): "<h1>sub</h1>\n",
			filepath.Join(public, "listing", "a.txt"):  "a\n",
			filepath.Join(public, "file.probe"):        "probe\n",
		}
		for name, content := range files {
			if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
				panic(err)
			}
		}
		if err := os.Symlink(filepath.Join("..", "secret.txt"), filepath.Join(public, "escape.txt")); err != nil {
			panic(err)
		}
		staticDir.public = public
	})
	return staticDir.public
}
