package zerohttp

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func assetHash(t *testing.T, content string, length int) string {
	t.Helper()
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])[:length]
}

func TestNewAssets_FingerprintedNames(t *testing.T) {
	fsys := fstest.MapFS{
		"style.css":                        &fstest.MapFile{Data: []byte("body{}")},
		"theme.js":                         &fstest.MapFile{Data: []byte("console.log(1)")},
		"app.min.js":                       &fstest.MapFile{Data: []byte("var a=1")},
		"images/retrobot/today-light.webp": &fstest.MapFile{Data: []byte("RIFFwebp")},
		"index.html":                       &fstest.MapFile{Data: []byte("<html></html>")},
		"README":                           &fstest.MapFile{Data: []byte("no extension")},
		"foo.":                             &fstest.MapFile{Data: []byte("trailing dot")},
		".env":                             &fstest.MapFile{Data: []byte("SECRET=1")},
		".well-known/security.txt":         &fstest.MapFile{Data: []byte("contact")},
		"dir/.hidden.css":                  &fstest.MapFile{Data: []byte("hidden")},
		`\escaped.css`:                     &fstest.MapFile{Data: []byte("backslash")},
	}

	assets, err := NewAssets(fsys, AssetConfig{Prefix: "/public/", HashLength: 10})
	zhtest.AssertNoError(t, err)

	styleURL := "/public/style-" + assetHash(t, "body{}", 10) + ".css"
	tests := []struct {
		name string
		want string
	}{
		{"style.css", styleURL},
		{"/style.css", styleURL},
		{"theme.js", "/public/theme-" + assetHash(t, "console.log(1)", 10) + ".js"},
		{"app.min.js", "/public/app.min-" + assetHash(t, "var a=1", 10) + ".js"},
		{
			"images/retrobot/today-light.webp",
			"/public/images/retrobot/today-light-" + assetHash(t, "RIFFwebp", 10) + ".webp",
		},
		{"index.html", "/public/index-" + assetHash(t, "<html></html>", 10) + ".html"},
	}
	for _, tc := range tests {
		got, ok := assets.Lookup(tc.name)
		zhtest.AssertTrue(t, ok)
		zhtest.AssertEqual(t, tc.want, got)
		zhtest.AssertEqual(t, tc.want, assets.URL(tc.name))
	}

	skipped := map[string]string{
		"README":                   "/public/README",
		"foo.":                     "/public/foo.",
		".env":                     "/public/.env",
		".well-known/security.txt": "/public/.well-known/security.txt",
		"dir/.hidden.css":          "/public/dir/.hidden.css",
		"missing.css":              "/public/missing.css",
		"images":                   "/public/images",
		`\escaped.css`:             "/public/%5Cescaped.css",
	}
	for name, want := range skipped {
		got, ok := assets.Lookup(name)
		zhtest.AssertFalse(t, ok)
		zhtest.AssertEqual(t, want, got)
		zhtest.AssertEqual(t, want, assets.URL(name))
	}
}

func TestNewAssets_Defaults(t *testing.T) {
	fsys := fstest.MapFS{"style.css": &fstest.MapFile{Data: []byte("body{}")}}

	assets, err := NewAssets(fsys, AssetConfig{})
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, "/style-"+assetHash(t, "body{}", defaultAssetHashLength)+".css", assets.URL("style.css"))
}

func TestNewAssets_HashLength(t *testing.T) {
	fsys := fstest.MapFS{"a.css": &fstest.MapFile{Data: []byte("a")}}

	tests := []struct {
		name    string
		length  int
		want    int
		wantErr bool
	}{
		{"default", 0, defaultAssetHashLength, false},
		{"minimum", 8, 8, false},
		{"custom", 16, 16, false},
		{"maximum", 64, 64, false},
		{"too short", 7, 0, true},
		{"too long", 65, 0, true},
		{"negative", -1, 0, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assets, err := NewAssets(fsys, AssetConfig{HashLength: tc.length})
			if tc.wantErr {
				zhtest.AssertError(t, err)
				return
			}
			zhtest.AssertNoError(t, err)
			zhtest.AssertEqual(t, "/a-"+assetHash(t, "a", tc.want)+".css", assets.URL("a.css"))
		})
	}
}

func TestNewAssets_PrefixNormalization(t *testing.T) {
	fsys := fstest.MapFS{"a.css": &fstest.MapFile{Data: []byte("a")}}

	tests := []struct {
		prefix string
		want   string
	}{
		{"", "/"},
		{"/", "/"},
		{"public", "/public/"},
		{"/public", "/public/"},
		{"/public/", "/public/"},
		{"//assets//", "/assets/"},
		{"my-assets_1.0~beta", "/my-assets_1.0~beta/"},
	}
	for _, tc := range tests {
		assets, err := NewAssets(fsys, AssetConfig{Prefix: tc.prefix})
		zhtest.AssertNoError(t, err)
		zhtest.AssertEqual(t, tc.want+"a-"+assetHash(t, "a", defaultAssetHashLength)+".css", assets.URL("a.css"))
	}

	for _, prefix := range []string{"/a?b", "/a#b", `/a\b`, "/a/../b", "/a{b}/", "/a b/", "/100%/"} {
		_, err := NewAssets(fsys, AssetConfig{Prefix: prefix})
		zhtest.AssertError(t, err)
	}
}

func TestNewAssets_Dir(t *testing.T) {
	fsys := fstest.MapFS{
		"public/style.css": &fstest.MapFile{Data: []byte("body{}")},
		"other/secret.css": &fstest.MapFile{Data: []byte("secret")},
	}

	for _, dir := range []string{"public", "public/", "./public", "/public"} {
		assets, err := NewAssets(fsys, AssetConfig{Dir: dir, Prefix: "/public/"})
		zhtest.AssertNoError(t, err)

		_, ok := assets.Lookup("style.css")
		zhtest.AssertTrue(t, ok)
		_, ok = assets.Lookup("other/secret.css")
		zhtest.AssertFalse(t, ok)
		zhtest.AssertEqual(t, "/public/style-"+assetHash(t, "body{}", defaultAssetHashLength)+".css", assets.URL("style.css"))
	}
}

func TestNewAssets_URLNormalizationAndEscaping(t *testing.T) {
	fsys := fstest.MapFS{
		"dir/my file.css": &fstest.MapFile{Data: []byte("space")},
		"hash#tag.txt":    &fstest.MapFile{Data: []byte("hash")},
		"café.css":        &fstest.MapFile{Data: []byte("unicode")},
	}
	assets, err := NewAssets(fsys, AssetConfig{Prefix: "/assets/"})
	zhtest.AssertNoError(t, err)

	zhtest.AssertEqual(t,
		"/assets/dir/my%20file-"+assetHash(t, "space", defaultAssetHashLength)+".css",
		assets.URL("dir/my file.css"))
	zhtest.AssertEqual(t, assets.URL("dir/my file.css"), assets.URL("/dir/./my file.css"))
	zhtest.AssertEqual(t,
		"/assets/hash%23tag-"+assetHash(t, "hash", defaultAssetHashLength)+".txt",
		assets.URL("hash#tag.txt"))
	zhtest.AssertEqual(t,
		"/assets/caf%C3%A9-"+assetHash(t, "unicode", defaultAssetHashLength)+".css",
		assets.URL("café.css"))

	// Unknown but valid names return their escaped logical path.
	got, ok := assets.Lookup("unknown file.txt")
	zhtest.AssertFalse(t, ok)
	zhtest.AssertEqual(t, "/assets/unknown%20file.txt", got)

	// Empty, root, and escaping names collapse to the prefix.
	for _, name := range []string{"", "/", ".", "a/..", "../escape.css", "dir/../../escape.css"} {
		got, ok := assets.Lookup(name)
		zhtest.AssertFalse(t, ok)
		zhtest.AssertEqual(t, "/assets/", got)
	}
}

func TestNewAssets_IdenticalContentKeepsDistinctPaths(t *testing.T) {
	fsys := fstest.MapFS{
		"a/one.css": &fstest.MapFile{Data: []byte("same")},
		"b/two.css": &fstest.MapFile{Data: []byte("same")},
	}
	assets, err := NewAssets(fsys, AssetConfig{Prefix: "/public/"})
	zhtest.AssertNoError(t, err)

	hash := assetHash(t, "same", defaultAssetHashLength)
	zhtest.AssertEqual(t, "/public/a/one-"+hash+".css", assets.URL("a/one.css"))
	zhtest.AssertEqual(t, "/public/b/two-"+hash+".css", assets.URL("b/two.css"))
}

type failingAssetFS struct{}

func (failingAssetFS) Open(string) (fs.File, error) {
	return nil, fs.ErrPermission
}

type nilAssetFS struct{}

func (*nilAssetFS) Open(string) (fs.File, error) {
	return nil, fs.ErrNotExist
}

func TestNewAssets_Errors(t *testing.T) {
	valid := fstest.MapFS{"a.css": &fstest.MapFile{Data: []byte("a")}}

	_, err := NewAssets(nil, AssetConfig{})
	zhtest.AssertError(t, err)

	var typedNil *nilAssetFS
	_, err = NewAssets(typedNil, AssetConfig{})
	zhtest.AssertError(t, err)

	_, err = NewAssets(valid, AssetConfig{Dir: "missing"})
	zhtest.AssertError(t, err)

	_, err = NewAssets(fstest.MapFS{"public": &fstest.MapFile{Data: []byte("iam a file")}}, AssetConfig{Dir: "public"})
	zhtest.AssertErrorContains(t, err, "is not a directory")

	_, err = NewAssets(failingAssetFS{}, AssetConfig{})
	zhtest.AssertError(t, err)

	_, err = NewAssets(valid, AssetConfig{Dir: "../outside"})
	zhtest.AssertError(t, err)

	_, err = NewAssets(valid, AssetConfig{Dir: "a/../b"})
	zhtest.AssertError(t, err)

	var empty fstest.MapFS
	emptyAssets, err := NewAssets(empty, AssetConfig{})
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, "/x.css", emptyAssets.URL("x.css"))
}

func TestNewAssets_FingerprintCollidesWithLogicalPath(t *testing.T) {
	content := "body{}"
	hash := assetHash(t, content, 10)
	fsys := fstest.MapFS{
		"style.css":              &fstest.MapFile{Data: []byte(content)},
		"style-" + hash + ".css": &fstest.MapFile{Data: []byte("real file")},
	}

	_, err := NewAssets(fsys, AssetConfig{HashLength: 10})
	zhtest.AssertErrorContains(t, err, "also a logical asset path")

	dirFS := fstest.MapFS{
		"style.css":                         &fstest.MapFile{Data: []byte(content)},
		"style-" + hash + ".css/index.html": &fstest.MapFile{Data: []byte("<html></html>")},
	}
	_, err = NewAssets(dirFS, AssetConfig{HashLength: 10})
	zhtest.AssertErrorContains(t, err, "also a logical asset path")
}

func TestNewAssets_RejectsAmbiguousFingerprintShapedPath(t *testing.T) {
	content := "body{}"
	hash := assetHash(t, content, 10)
	other := "0000000000"
	if other == hash {
		other = "1111111111"
	}

	tests := []struct {
		name string
		fsys fstest.MapFS
	}{
		{
			name: "file",
			fsys: fstest.MapFS{
				"style.css":               &fstest.MapFile{Data: []byte(content)},
				"style-" + other + ".css": &fstest.MapFile{Data: []byte("artifact")},
			},
		},
		{
			name: "directory",
			fsys: fstest.MapFS{
				"style.css":                          &fstest.MapFile{Data: []byte(content)},
				"style-" + other + ".css/index.html": &fstest.MapFile{Data: []byte("<html></html>")},
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewAssets(tc.fsys, AssetConfig{HashLength: 10})
			zhtest.AssertErrorContains(t, err, "shaped like a fingerprint")
		})
	}
}

func TestAssets_Deterministic(t *testing.T) {
	fsys := fstest.MapFS{
		"style.css": &fstest.MapFile{Data: []byte("body{}")},
		"app.js":    &fstest.MapFile{Data: []byte("var a=1")},
	}
	first, err := NewAssets(fsys, AssetConfig{Prefix: "/public/"})
	zhtest.AssertNoError(t, err)
	second, err := NewAssets(fsys, AssetConfig{Prefix: "/public/"})
	zhtest.AssertNoError(t, err)

	for _, name := range []string{"style.css", "app.js"} {
		zhtest.AssertEqual(t, first.URL(name), second.URL(name))
		zhtest.AssertTrue(t, strings.Contains(first.URL(name), "-"))
	}
}
