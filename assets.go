package zerohttp

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"path"
	"reflect"
	"strings"
)

const (
	defaultAssetHashLength = 10
	minAssetHashLength     = 8
	maxAssetHashLength     = sha256.Size * 2

	// assetImmutableCacheControl is sent for fingerprinted asset URLs whose
	// hash matches the manifest. The URL changes whenever the content does, so
	// it can be cached indefinitely.
	assetImmutableCacheControl = "public, max-age=31536000, immutable"

	// assetRevalidateCacheControl is sent for logical asset URLs. Browsers keep
	// the response but must revalidate it with the ETag before reusing it, so a
	// deploy that removes an old fingerprinted file never leaves a stale
	// reference behind.
	assetRevalidateCacheControl = "no-cache"
)

// AssetConfig configures [NewAssets].
type AssetConfig struct {
	// Dir selects a subdirectory of the filesystem to scan and serve. An empty
	// Dir or "." uses the filesystem root. Leading and trailing slashes and
	// "." segments are cleaned, so "public/", "./public", and "/public" are
	// equivalent. ".." segments are rejected.
	// Default: "" (root)
	Dir string

	// Prefix is the URL path prefix used both for URLs returned by
	// [Assets.URL] and for mounting with [AssetRegisterer.AssetsFS]. A leading
	// slash is added when missing and a trailing slash is always applied. Only
	// letters, digits, "-._~", and "/" are allowed; other characters are
	// rejected so the prefix is safe in URLs and ServeMux patterns.
	//
	// Mounting at "/" conflicts with StaticFS and StaticDir roots; use a
	// dedicated prefix such as "/public/".
	// Default: "/"
	Prefix string

	// HashLength is the number of hexadecimal SHA-256 characters included in
	// fingerprinted file names. It must be between 8 and 64.
	// Default: 10
	HashLength int
}

// Assets is an immutable manifest of fingerprinted files built by [NewAssets].
// It maps logical asset names, such as "style.css", to content-addressed names,
// such as "style-9f2c1a7b3e.css", and produces the public URLs for them.
//
// Register an Assets value with [AssetRegisterer.AssetsFS] to serve it, and
// use [Assets.URL] from templates and handlers to build URLs. An Assets value
// is safe for concurrent use.
//
// The manifest is a snapshot taken by NewAssets, while file contents are read
// from the live filesystem. A fingerprinted URL is served only while the
// file's current content still hashes to its manifest name. If a file changes
// after NewAssets, stale fingerprinted URLs and not-yet-built new fingerprinted
// URLs return NotFound until NewAssets runs again; unhashed logical paths serve
// the new content with no-cache and a fresh ETag.
type Assets struct {
	prefix     string
	fsys       fs.FS
	hashLength int
	byLogical  map[string]string
	byHashed   map[string]string
}

// NewAssets walks fsys once, hashes each eligible file with SHA-256, and
// records the logical name to fingerprinted name mapping used by [Assets.URL]
// and [AssetRegisterer.AssetsFS].
//
// A file is eligible when it has an extension and no path segment starts with
// ".". Its hash prefix is inserted before the final extension, and the
// directory structure is left unchanged so relative URLs inside CSS keep
// resolving. Non-regular files and root-level names starting with a backslash
// are skipped. The whole tree is walked eagerly: a missing or non-directory
// Dir, an unreadable file, or an ambiguous name fails at startup instead of at
// request time, and every replica hashes the same content identically.
//
// A name in the tree that is shaped like a fingerprint of a known asset, or
// that equals the fingerprinted name of another asset, is rejected as
// ambiguous so a stale hash can never shadow a real file.
//
// The caller owns the filesystem's confinement. For disk-backed content, pass
// a confined filesystem such as os.Root.FS(), matching [StaticRegisterer.FilesFS].
//
// It returns an error when fsys is nil, cfg is invalid, the walk fails, or the
// tree contains an ambiguous fingerprint-shaped path.
func NewAssets(fsys fs.FS, cfg AssetConfig) (*Assets, error) {
	if isNilAssetFS(fsys) {
		return nil, errors.New("zerohttp: NewAssets requires a non-nil filesystem")
	}

	hashLength := cfg.HashLength
	if hashLength == 0 {
		hashLength = defaultAssetHashLength
	}
	if hashLength < minAssetHashLength || hashLength > maxAssetHashLength {
		return nil, fmt.Errorf("zerohttp: asset HashLength must be between %d and %d, got %d",
			minAssetHashLength, maxAssetHashLength, hashLength)
	}

	prefix, err := normalizeAssetPrefix(cfg.Prefix)
	if err != nil {
		return nil, err
	}

	dir, err := normalizeAssetDir(cfg.Dir)
	if err != nil {
		return nil, err
	}

	sub, err := subFS(fsys, dir)
	if err != nil {
		return nil, fmt.Errorf("zerohttp: asset directory %q: %w", cfg.Dir, err)
	}
	rootInfo, err := fs.Stat(sub, ".")
	if err != nil {
		return nil, fmt.Errorf("zerohttp: asset directory %q: %w", cfg.Dir, err)
	}
	if !rootInfo.IsDir() {
		return nil, fmt.Errorf("zerohttp: asset directory %q is not a directory", cfg.Dir)
	}

	assets := &Assets{
		prefix:     prefix,
		fsys:       sub,
		hashLength: hashLength,
		byLogical:  make(map[string]string),
		byHashed:   make(map[string]string),
	}

	allPaths := make(map[string]struct{})
	err = fs.WalkDir(sub, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		allPaths[name] = struct{}{}
		if hasDotPathSegment(name) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.IsDir() || !entry.Type().IsRegular() {
			return nil
		}
		if !strings.Contains(name, "/") && strings.HasPrefix(name, `\`) {
			return nil
		}
		ext := path.Ext(name)
		if ext == "" || ext == "." {
			return nil
		}

		sum, err := hashAssetFile(sub, name, hashLength)
		if err != nil {
			return err
		}
		hashed := fingerprintAssetName(name, sum)
		assets.byLogical[name] = hashed
		assets.byHashed[hashed] = name
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("zerohttp: walk assets: %w", err)
	}

	for logical, hashed := range assets.byLogical {
		if _, exists := allPaths[hashed]; exists {
			return nil, fmt.Errorf("zerohttp: asset %q fingerprints to %q, which is also a logical asset path",
				logical, hashed)
		}
	}
	for name := range allPaths {
		base, ok := assets.fingerprintBase(name)
		if !ok {
			continue
		}
		if _, exists := assets.byLogical[base]; exists {
			return nil, fmt.Errorf("zerohttp: asset path %q is shaped like a fingerprint of %q; rename it so it cannot shadow the logical asset",
				name, base)
		}
	}

	return assets, nil
}

// URL returns the public URL path for a logical asset name, for example
// "/public/style-9f2c1a7b3e.css". Leading slashes are ignored and the name is
// cleaned. Path segments are percent-escaped so names with spaces or reserved
// characters produce a valid URL. If name is not a known asset, the cleaned,
// escaped logical path under the prefix is returned; names that are empty,
// resolve to the root, or escape the tree return the prefix alone. Use
// [Assets.Lookup] to detect unknown names.
func (a *Assets) URL(name string) string {
	u, _ := a.Lookup(name)
	return u
}

// Lookup returns the URL path for name, matching [Assets.URL], and reports
// whether name is a known fingerprinted asset.
func (a *Assets) Lookup(name string) (string, bool) {
	clean := normalizeAssetName(name)
	if clean == "" {
		return a.prefix, false
	}
	if hashed, ok := a.byLogical[clean]; ok {
		return a.prefix + escapeAssetPath(hashed), true
	}
	return a.prefix + escapeAssetPath(clean), false
}

// verify reports whether content, positioned at the start and left at the
// start, still hashes to the manifest name for logical. It always hashes the
// live content; metadata such as modtime and size cannot prove immutability
// because a same-size rewrite may preserve both.
func (a *Assets) verify(logical string, content io.ReadSeeker) (bool, error) {
	if _, err := content.Seek(0, io.SeekStart); err != nil {
		return false, err
	}
	h := sha256.New()
	if _, err := io.Copy(h, content); err != nil {
		return false, err
	}
	if _, err := content.Seek(0, io.SeekStart); err != nil {
		return false, err
	}

	sum := hex.EncodeToString(h.Sum(nil))[:a.hashLength]
	return fingerprintAssetName(logical, sum) == a.byLogical[logical], nil
}

// assetResolution classifies a request name against the manifest.
type assetResolution int

const (
	// assetLogical is a name that is not a fingerprint in the manifest and
	// should be served as a logical file.
	assetLogical assetResolution = iota
	// assetFingerprinted is a name in the manifest; serve its logical file
	// with the immutable cache policy.
	assetFingerprinted
	// assetStale is shaped like a fingerprint of a known logical file but is
	// not the manifest's current name for it; reject it.
	assetStale
)

// resolve classifies a request name within the manifest. A name in the
// manifest is a valid fingerprint. A name shaped like a fingerprint of a known
// logical file, but not matching the manifest, is stale. Everything else is a
// normal logical lookup.
func (a *Assets) resolve(name string) (assetResolution, string) {
	if a == nil {
		return assetLogical, ""
	}
	if logical, ok := a.byHashed[name]; ok {
		return assetFingerprinted, logical
	}
	if base, ok := a.fingerprintBase(name); ok {
		if _, exists := a.byLogical[base]; exists {
			return assetStale, ""
		}
	}
	return assetLogical, ""
}

// fingerprintBase removes a trailing "-<hash>" before the final extension when
// the suffix is exactly hashLength lowercase hex characters, returning the
// candidate logical name.
func (a *Assets) fingerprintBase(name string) (string, bool) {
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if len(stem) < a.hashLength+1 || stem[len(stem)-a.hashLength-1] != '-' {
		return "", false
	}
	suffix := stem[len(stem)-a.hashLength:]
	for i := range len(suffix) {
		c := suffix[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return "", false
		}
	}
	return stem[:len(stem)-a.hashLength-1] + ext, true
}

// AssetsFS serves the fingerprinted asset manifest built by [NewAssets].
//
// The URL prefix and filesystem come from the manifest. Requests for a
// fingerprinted name in the manifest receive the logical file with
// Cache-Control: public, max-age=31536000, immutable. Requests for an unhashed
// logical path, and directory indexes, receive Cache-Control: no-cache so
// browsers revalidate with the file's ETag.
//
// A name shaped like "<base>-<HashLength hex><ext>" is treated as a
// fingerprint request when "<base><ext>" is a known asset. If the name is not
// that asset's current fingerprinted name, it uses the NotFound handler, so a
// stale or mistyped hash can never be served. NewAssets rejects trees that
// contain a real path with such a name. Names whose base is not a known asset
// are served as ordinary logical files when present. AssetsFS never applies an
// SPA fallback.
//
// A fingerprinted response is immutable only while the file's current content
// still hashes to the manifest name. If the content changed after NewAssets,
// the stale fingerprinted URL uses the NotFound handler until NewAssets runs
// again.
//
// Content types follow Config.StaticContentTypes, and directory listings
// follow Config.StaticDirectoryListings, matching FilesFS. Directory listing
// responses on asset routes use Cache-Control: no-cache.
// Config.StaticCacheControl is not consulted because AssetsFS owns the cache
// policy for its routes.
//
// The caller owns the filesystem's confinement, matching FilesFS. When
// registered through a versioning group, add the asset prefix to the
// versioning Config.ExcludedPaths so version negotiation does not rewrite
// asset requests.
//
// Mounting at "/" conflicts with StaticFS and StaticDir; use a dedicated
// prefix such as "/public/".
func (r *defaultRouter) AssetsFS(assets *Assets) {
	if assets == nil {
		panic("zerohttp: AssetsFS requires a non-nil *Assets")
	}
	if assets.prefix == "" || assets.fsys == nil {
		panic("zerohttp: AssetsFS requires an *Assets built by NewAssets")
	}

	prefix := assets.prefix
	handler := r.newStaticHandler(staticHandlerConfig{
		fsys:          assets.fsys,
		stripPrefix:   prefix,
		allowListings: true,
		assets:        assets,
	})

	chain := r.fullChain()
	if prefix == "/" {
		r.checkAndMarkRoot("AssetsFS()", handler)
		r.trackRoute("/{path...}", chain, handler)
		r.match.add("GET /{$}", "/")
		r.mux.Handle("GET /{$}", applyMiddleware(handler, chain))
		r.match.add("GET /{path...}", "/{path...}")
		r.mux.Handle("GET /{path...}", applyMiddleware(handler, chain))
		return
	}

	r.trackRoute(prefix+"{path...}", chain, handler)
	r.match.add("GET "+prefix, prefix+"{path...}")
	r.mux.Handle("GET "+prefix, applyMiddleware(handler, chain))
}

// isNilAssetFS reports whether fsys is nil or a typed nil pointer, such as the
// fs.FS returned by a nil *os.Root. Nil map filesystems are valid empty trees
// and are not rejected.
func isNilAssetFS(fsys fs.FS) bool {
	if fsys == nil {
		return true
	}
	v := reflect.ValueOf(fsys)
	return v.Kind() == reflect.Pointer && v.IsNil()
}

// normalizeAssetDir cleans cfg.Dir for fs.Sub and returns "" for the root.
func normalizeAssetDir(dir string) (string, error) {
	if dir == "" {
		return "", nil
	}
	for part := range strings.SplitSeq(dir, "/") {
		if part == ".." {
			return "", fmt.Errorf("zerohttp: asset directory %q must not contain \"..\"", dir)
		}
	}
	cleaned := path.Clean(strings.TrimLeft(dir, "/"))
	if cleaned == "." {
		return "", nil
	}
	if !fs.ValidPath(cleaned) {
		return "", fmt.Errorf("zerohttp: asset directory %q is not a valid path", dir)
	}
	return cleaned, nil
}

// normalizeAssetPrefix validates prefix and returns it with a leading slash
// and a trailing slash. Only unreserved URL characters (letters, digits, and
// "-._~") and "/" are accepted, so the prefix is safe both as a ServeMux
// pattern and as a URL path without escaping or wildcard interpretation.
func normalizeAssetPrefix(prefix string) (string, error) {
	if prefix == "" {
		prefix = "/"
	}
	if !strings.HasPrefix(prefix, "/") {
		prefix = "/" + prefix
	}
	for _, r := range prefix {
		switch {
		case r == '/', r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '-', r == '_', r == '.', r == '~':
		default:
			return "", fmt.Errorf("zerohttp: asset prefix %q contains invalid character %q", prefix, r)
		}
	}
	for part := range strings.SplitSeq(prefix, "/") {
		if part == ".." {
			return "", fmt.Errorf("zerohttp: asset prefix %q must not contain \"..\"", prefix)
		}
	}
	cleaned := path.Clean(prefix)
	if !strings.HasSuffix(cleaned, "/") {
		cleaned += "/"
	}
	return cleaned, nil
}

// normalizeAssetName converts a caller-provided logical name to a clean
// fs.FS path. It returns "" when the name is empty, resolves to the root, or
// escapes the tree.
func normalizeAssetName(name string) string {
	name = strings.TrimLeft(name, "/")
	if name == "" {
		return ""
	}
	clean := path.Clean(name)
	if clean == "." || !fs.ValidPath(clean) {
		return ""
	}
	return clean
}

// escapeAssetPath percent-escapes each segment of a cleaned fs path.
func escapeAssetPath(name string) string {
	parts := strings.Split(name, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

// hasDotPathSegment reports whether any segment of name starts with ".".
// Dotfiles and dot directories are never fingerprinted.
func hasDotPathSegment(name string) bool {
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(part, ".") {
			return true
		}
	}
	return false
}

// hashAssetFile returns the first hashLength hex characters of the SHA-256
// digest of the file's content.
func hashAssetFile(fsys fs.FS, name string, hashLength int) (string, error) {
	file, err := fsys.Open(name)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, copyErr := io.Copy(h, file)
	closeErr := file.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	return hex.EncodeToString(h.Sum(nil))[:hashLength], nil
}

// fingerprintAssetName inserts "-<hash>" before the final extension of name:
// "images/today-light.webp" becomes "images/today-light-<hash>.webp".
func fingerprintAssetName(name, hash string) string {
	ext := path.Ext(name)
	return strings.TrimSuffix(name, ext) + "-" + hash + ext
}
