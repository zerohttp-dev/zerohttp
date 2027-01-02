package zerohttp

import (
	"bytes"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"io/fs"
	"maps"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/internal/conditional"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/middleware/etag"
)

// StaticConfig configures StaticFS and StaticDir.
type StaticConfig struct {
	// Fallback serves index.html for requests that do not resolve to a file,
	// which is useful for a single-page application. Existing files are still
	// served, and paths under APIPrefixes never receive the fallback.
	// Default: false
	Fallback bool

	// APIPrefixes are path prefixes that never receive the SPA fallback.
	// A prefix matches by path segment, so "/api/" excludes "/api",
	// "/api/", and "/api/users" but not "/apix". Existing files under a
	// prefix are still served.
	// Default: nil
	APIPrefixes []string
}

// defaultStaticContentTypes maps common web assets that Go's mime package does
// not know. Minimal container images usually have no mime.types file, so these
// would otherwise be served as application/octet-stream or text/plain.
var defaultStaticContentTypes = map[string]string{
	".webmanifest": httpx.MIMEApplicationManifestJSON,
	".woff":        httpx.MIMEFontWOFF,
	".woff2":       httpx.MIMEFontWOFF2,
	".ttf":         httpx.MIMEFontTTF,
	".otf":         httpx.MIMEFontOTF,
	".eot":         httpx.MIMEApplicationVndMSFontObject,
	".map":         httpx.MIMEApplicationJSON,
	".rss":         httpx.MIMEApplicationRSSXML,
	".atom":        httpx.MIMEApplicationAtomXML,
}

// FilesFS serves files from fsys at the specified prefix. dir selects a
// subdirectory within fsys; an empty dir or "." serves the filesystem root.
// Files are served with file-based ETags and range support. Content-Type is
// derived from the file extension, with built-in mappings for common web
// assets and overrides from Config.StaticContentTypes.
//
// The caller owns the filesystem's confinement. fsys may be an embed.FS, a
// testing filesystem, or a disk-backed filesystem. When it is disk-backed, pass
// a confined filesystem such as os.Root.FS(); os.DirFS follows symbolic links
// that resolve outside its root and is not a sandbox. FilesDir opens an os.Root
// on every request and is the safer choice for serving a directory from disk.
//
// Directory listings are disabled unless Config.StaticDirectoryListings is
// enabled. A directory request without an index.html returns the router's
// NotFound handler.
func (r *defaultRouter) FilesFS(prefix string, fsys fs.FS, dir string) {
	sub, err := subFS(fsys, dir)
	if err != nil {
		panic(fmt.Errorf("failed to create sub-filesystem: %w", err))
	}

	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}

	handler := r.newStaticHandler(staticHandlerConfig{
		fsys:          sub,
		stripPrefix:   prefix,
		allowListings: true,
	})

	chain := r.fullChain()
	r.trackRoute(prefix+"{path...}", chain, handler)
	r.match.add("GET "+prefix, prefix+"{path...}")
	r.mux.Handle("GET "+prefix, applyMiddleware(handler, chain))
}

// FilesDir serves files from an on-disk directory at the specified prefix.
// Files are served with file-based ETags and range support.
//
// Directory listings are disabled unless Config.StaticDirectoryListings is
// enabled. A directory request without an index.html returns the router's
// NotFound handler.
//
// The directory is opened with os.Root on every request, so symbolic links
// that resolve outside dir are not followed.
func (r *defaultRouter) FilesDir(prefix, dir string) {
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}

	handler := r.newStaticHandler(staticHandlerConfig{
		rootDir:       dir,
		stripPrefix:   prefix,
		allowListings: true,
	})

	chain := r.fullChain()
	r.trackRoute(prefix+"{path...}", chain, handler)
	r.match.add("GET "+prefix, prefix+"{path...}")
	r.mux.Handle("GET "+prefix, applyMiddleware(handler, chain))
}

// StaticFS serves a single-page application from fsys at the root. dir selects
// a subdirectory within fsys; an empty dir or "." serves the filesystem root.
//
// The caller owns the filesystem's confinement. fsys may be an embed.FS, a
// testing filesystem, or a disk-backed filesystem. When it is disk-backed, pass
// a confined filesystem such as os.Root.FS(); os.DirFS follows symbolic links
// that resolve outside its root and is not a sandbox. StaticDir opens an os.Root
// on every request and is the safer choice for serving a directory from disk.
//
// Existing files are served first, including files under an APIPrefix. For a
// directory, its index.html is served when present. If no file or index
// matches, a path under an APIPrefix returns the NotFound handler, and other
// paths serve index.html when Fallback is true.
//
// Directory listings are never served by StaticFS. Files are served with
// file-based ETags and range support. The Cache-Control header for responses
// served by the static handler can be set with Config.StaticCacheControl, and
// content types can be overridden with Config.StaticContentTypes.
func (r *defaultRouter) StaticFS(fsys fs.FS, dir string, cfg StaticConfig) {
	sub, err := subFS(fsys, dir)
	if err != nil {
		panic(fmt.Errorf("failed to create sub-filesystem: %w", err))
	}

	handler := r.newStaticHandler(staticHandlerConfig{
		fsys:        sub,
		fallback:    cfg.Fallback,
		apiPrefixes: slices.Clone(cfg.APIPrefixes),
	})

	r.checkAndMarkRoot("StaticFS()", handler)

	chain := r.fullChain()
	r.trackRoute("/{path...}", chain, handler)
	r.match.add("GET /{$}", "/")
	r.mux.Handle("GET /{$}", applyMiddleware(handler, chain))
	r.match.add("GET /{path...}", "/{path...}")
	r.mux.Handle("GET /{path...}", applyMiddleware(handler, chain))
}

// StaticDir serves a single-page application from an on-disk directory at the
// root. Existing files and directory indexes are served first. If no file or
// index matches, a path under an APIPrefix returns the NotFound handler, and
// other paths serve index.html when Fallback is true.
//
// Directory listings are never served by StaticDir. Files are served with
// file-based ETags and range support. The directory is opened with os.Root on
// every request, so symbolic links that resolve outside dir are not followed.
func (r *defaultRouter) StaticDir(dir string, cfg StaticConfig) {
	handler := r.newStaticHandler(staticHandlerConfig{
		rootDir:     dir,
		fallback:    cfg.Fallback,
		apiPrefixes: slices.Clone(cfg.APIPrefixes),
	})

	r.checkAndMarkRoot("StaticDir()", handler)

	chain := r.fullChain()
	r.trackRoute("/{path...}", chain, handler)
	r.match.add("GET /{$}", "/")
	r.mux.Handle("GET /{$}", applyMiddleware(handler, chain))
	r.match.add("GET /{path...}", "/{path...}")
	r.mux.Handle("GET /{path...}", applyMiddleware(handler, chain))
}

// subFS returns fsys itself for the root, or a subdirectory of it.
func subFS(fsys fs.FS, dir string) (fs.FS, error) {
	if dir == "" || dir == "." {
		return fsys, nil
	}
	return fs.Sub(fsys, dir)
}

// staticHandlerConfig configures a staticHandler.
type staticHandlerConfig struct {
	fsys          fs.FS
	rootDir       string
	stripPrefix   string
	fallback      bool
	apiPrefixes   []string
	allowListings bool
	assets        *Assets
}

// staticCacheMode selects the Cache-Control policy for a served file.
type staticCacheMode int

const (
	// staticCacheConfig defers to Config.StaticCacheControl.
	staticCacheConfig staticCacheMode = iota
	// staticCacheImmutable marks a validated fingerprinted asset URL.
	staticCacheImmutable
	// staticCacheRevalidate marks a logical asset URL that must revalidate.
	staticCacheRevalidate
)

// staticHandler serves static files with file-based ETags, range support,
// index resolution, and optional SPA fallback. It opens each served file once.
type staticHandler struct {
	fsys          fs.FS
	rootDir       string
	openRoot      bool
	stripPrefix   string
	fallback      bool
	apiPrefixes   []string
	allowListings bool
	assets        *Assets

	cacheControl func(string, bool) string
	contentTypes map[string]string
	notFound     func(http.ResponseWriter, *http.Request)
	etags        *staticETagCache
}

func (r *defaultRouter) newStaticHandler(cfg staticHandlerConfig) *staticHandler {
	return &staticHandler{
		fsys:          cfg.fsys,
		rootDir:       cfg.rootDir,
		openRoot:      cfg.rootDir != "" || cfg.fsys == nil,
		stripPrefix:   cfg.stripPrefix,
		fallback:      cfg.fallback,
		apiPrefixes:   cfg.apiPrefixes,
		allowListings: cfg.allowListings && r.staticDirectoryListings(),
		assets:        cfg.assets,
		cacheControl:  r.staticCacheControl(),
		contentTypes:  r.staticContentTypes(),
		notFound:      r.serveNotFound,
		etags:         newStaticETagCache(),
	}
}

// defaultCacheMode returns the Cache-Control policy for files served without a
// fingerprinted name. Handlers registered with AssetsFS always revalidate their
// logical paths; every other static handler defers to Config.StaticCacheControl.
func (h *staticHandler) defaultCacheMode() staticCacheMode {
	if h.assets != nil {
		return staticCacheRevalidate
	}
	return staticCacheConfig
}

// staticCacheControl snapshots the router's cache policy at registration time,
// so requests do not copy the whole Config.
func (r *defaultRouter) staticCacheControl() func(string, bool) string {
	return r.config.get().StaticCacheControl
}

// staticContentTypes snapshots the router's content-type overrides at
// registration time and layers them over the built-in web-asset mappings.
// Configured keys are applied in sorted order so keys that differ only by case
// resolve deterministically; the lexicographically last key wins.
func (r *defaultRouter) staticContentTypes() map[string]string {
	configured := r.config.get().StaticContentTypes
	types := make(map[string]string, len(defaultStaticContentTypes)+len(configured))
	maps.Copy(types, defaultStaticContentTypes)
	for _, ext := range slices.Sorted(maps.Keys(configured)) {
		types[strings.ToLower(ext)] = configured[ext]
	}
	return types
}

// staticDirectoryListings snapshots the router's directory listing policy.
func (r *defaultRouter) staticDirectoryListings() bool {
	return r.config.get().StaticDirectoryListings
}

func (h *staticHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	fsys := h.fsys
	if h.openRoot {
		root, err := os.OpenRoot(h.rootDir)
		if err != nil {
			h.serveRootError(w, r, err)
			return
		}
		defer func() { _ = root.Close() }()
		fsys = root.FS()
	}
	h.serveFS(w, r, fsys)
}

// requestPath returns the path relative to the served prefix, always starting
// with "/". The request itself is not modified, so NotFound sees the public path.
func (h *staticHandler) requestPath(r *http.Request) string {
	p := r.URL.Path
	if h.stripPrefix != "" {
		p = strings.TrimPrefix(p, h.stripPrefix)
	}
	return rootedPath(p)
}

// rootedPath returns p as a same-host absolute path. Leading slashes and
// backslashes are collapsed because browsers read "//host" and "/\\host" as an
// absolute URL on another origin.
func rootedPath(p string) string {
	return "/" + strings.TrimLeft(p, "/\\")
}

func (h *staticHandler) serveFS(w http.ResponseWriter, r *http.Request, fsys fs.FS) {
	requestPath := h.requestPath(r)
	name := staticName(requestPath)

	// A fingerprinted request name maps back to its logical file. The logical
	// name is what gets opened, hashed for the ETag, and typed; the immutable
	// cache policy follows the validated manifest entry. A stale fingerprint
	// name is rejected outright, even when a file with that name exists.
	serveName := name
	cacheMode := h.defaultCacheMode()
	fingerprinted := false
	switch state, logical := h.assets.resolve(name); state {
	case assetFingerprinted:
		serveName = logical
		cacheMode = staticCacheImmutable
		fingerprinted = true
	case assetStale:
		h.notFound(w, r)
		return
	}

	file, err := fsys.Open(serveName)
	if err != nil {
		h.serveOpenError(w, r, fsys, err)
		return
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}

	if info.IsDir() {
		_ = file.Close()
		if fingerprinted {
			h.notFound(w, r)
			return
		}
		h.serveDir(w, r, fsys, serveName)
		return
	}
	if fingerprinted && !info.Mode().IsRegular() {
		_ = file.Close()
		h.notFound(w, r)
		return
	}

	if isIndexHTMLPath(name) {
		_ = file.Close()
		if strings.HasSuffix(r.URL.Path, "/") {
			// "./" against a slash-terminated path resolves back to the same
			// URL, so redirect to the index file's directory explicitly.
			target := strings.TrimSuffix(rootedPath(r.URL.Path), "/")
			target = strings.TrimSuffix(target, "/index.html") + "/"
			staticRedirect(w, r, target)
			return
		}
		staticRedirect(w, r, "./")
		return
	}

	defer func() { _ = file.Close() }()
	h.serveFile(w, r, serveName, info, file, false, cacheMode)
}

// serveDir serves a directory request: redirect missing trailing slashes,
// prefer the directory's index.html, and otherwise apply listings or fallback.
func (h *staticHandler) serveDir(w http.ResponseWriter, r *http.Request, fsys fs.FS, name string) {
	if !strings.HasSuffix(r.URL.Path, "/") {
		staticRedirect(w, r, rootedPath(r.URL.Path)+"/")
		return
	}

	indexName := "index.html"
	if name != "." {
		indexName = path.Join(name, "index.html")
	}

	indexFile, err := fsys.Open(indexName)
	if err != nil {
		if !isStaticMissingError(err) {
			h.serveOpenError(w, r, fsys, err)
			return
		}
		h.serveNoIndex(w, r, fsys)
		return
	}

	indexInfo, err := indexFile.Stat()
	if err != nil {
		_ = indexFile.Close()
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	if indexInfo.IsDir() {
		_ = indexFile.Close()
		h.serveNoIndex(w, r, fsys)
		return
	}

	defer func() { _ = indexFile.Close() }()
	h.serveFile(w, r, indexName, indexInfo, indexFile, false, h.defaultCacheMode())
}

// serveNoIndex handles a directory without an index.html.
func (h *staticHandler) serveNoIndex(w http.ResponseWriter, r *http.Request, fsys fs.FS) {
	if h.allowListings {
		h.serveListing(w, r, fsys)
		return
	}
	if h.fallback && !h.hasAPIPrefix(h.requestPath(r)) {
		h.serveFallback(w, r, fsys)
		return
	}
	h.notFound(w, r)
}

// serveListing delegates directory listing rendering to http.FileServer.
// Listings are opt-in and are available to FilesFS, FilesDir, and AssetsFS.
func (h *staticHandler) serveListing(w http.ResponseWriter, r *http.Request, fsys fs.FS) {
	req := *r
	urlCopy := *r.URL
	urlCopy.Path = h.requestPath(r)
	urlCopy.RawPath = ""
	req.URL = &urlCopy
	if h.assets != nil {
		w.Header().Set(httpx.HeaderCacheControl, assetRevalidateCacheControl)
	}
	http.FileServer(http.FS(fsys)).ServeHTTP(w, &req)
}

// serveFallback serves index.html for a client-side route.
func (h *staticHandler) serveFallback(w http.ResponseWriter, r *http.Request, fsys fs.FS) {
	file, err := fsys.Open("index.html")
	if err != nil {
		if isStaticMissingError(err) {
			h.notFound(w, r)
		} else if errors.Is(err, fs.ErrPermission) {
			http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		} else {
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		}
		return
	}
	info, err := file.Stat()
	if err != nil || info.IsDir() {
		_ = file.Close()
		h.notFound(w, r)
		return
	}
	defer func() { _ = file.Close() }()
	h.serveFile(w, r, "index.html", info, file, true, h.defaultCacheMode())
}

// serveOpenError handles an error opening a path within a working filesystem.
// Missing paths and symlink escapes follow the fallback or NotFound rules;
// permission errors are forbidden and unexpected errors are internal errors.
func (h *staticHandler) serveOpenError(w http.ResponseWriter, r *http.Request, fsys fs.FS, err error) {
	switch {
	case isStaticMissingError(err):
		if h.fallback && !h.hasAPIPrefix(h.requestPath(r)) {
			h.serveFallback(w, r, fsys)
			return
		}
		h.notFound(w, r)
	case errors.Is(err, fs.ErrPermission):
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
	default:
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
	}
}

// serveRootError handles a failure to open the on-disk root. There is no
// filesystem to fall back to, so all missing roots use the NotFound handler.
func (h *staticHandler) serveRootError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case isStaticMissingError(err):
		h.notFound(w, r)
	case errors.Is(err, fs.ErrPermission):
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
	default:
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
	}
}

// serveFile sets ETag, Cache-Control, and any configured Content-Type, then
// lets ServeContent handle ranges, conditional requests, HEAD, content type,
// and size.
func (h *staticHandler) serveFile(w http.ResponseWriter, r *http.Request, name string, info fs.FileInfo, file fs.File, fallback bool, cacheMode staticCacheMode) {
	content, err := staticContent(file)
	if err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}

	// A fingerprinted URL is immutable only while the live content still
	// matches the manifest. A file changed after NewAssets is not served under
	// its old hash.
	if cacheMode == staticCacheImmutable && h.assets != nil {
		valid, err := h.assets.verify(name, content)
		if err != nil {
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		if !valid {
			h.notFound(w, r)
			return
		}
	}

	if err := h.setStaticContentType(w, name, content); err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}

	switch cacheMode {
	case staticCacheImmutable:
		w.Header().Set(httpx.HeaderCacheControl, assetImmutableCacheControl)
	case staticCacheRevalidate:
		w.Header().Set(httpx.HeaderCacheControl, assetRevalidateCacheControl)
	default:
		setStaticCacheControl(w, h.cacheControl, name, fallback)
	}

	ownerState, etagOwned := mwutil.ETagOwnerFromContext(r.Context())
	owner := mwutil.ETagOwnerConfig{}
	if etagOwned {
		owner = ownerState.ETagOwnerConfig
	}
	rangeRequest := r.Header.Get(httpx.HeaderRange) != ""
	revalidation := mwutil.IsCacheRevalidation(r.Context())
	compressionActive := mwutil.CompressionActive(r.Context())
	compressionInfo, hasCompressionInfo := mwutil.CompressionInfoFromContext(r.Context())
	fileTag := ""
	if !etagOwned || !owner.Precomputed {
		fileTag = h.etags.get(info, content)
	}

	// The ETag middleware owns validation for buffered responses. Static
	// serving still supplies the identity file validator and falls back to
	// ServeContent when the middleware cannot produce a validator (empty,
	// oversized, skipped, or non-cacheable responses). Range requests and
	// precomputed validators stay with ServeContent.
	setStaticETag := !etagOwned
	evaluateConditionals := !etagOwned || owner.Precomputed || rangeRequest || revalidation
	if etagOwned && !owner.Precomputed {
		if rangeRequest {
			setStaticETag = true
		} else if staticETagFallback(owner, info, w.Header().Get(httpx.HeaderContentType), w.Header().Get(httpx.HeaderCacheControl)) {
			setStaticETag = true
			evaluateConditionals = true
		}
	}
	if setStaticETag && fileTag != "" {
		fileTag = staticValidatorTag(fileTag, owner, rangeRequest, compressionActive, compressionInfo, hasCompressionInfo, w.Header())
		w.Header().Set(httpx.HeaderETag, fileTag)
	}

	if etagOwned && !owner.Precomputed && !setStaticETag && fileTag != "" {
		// The ETag middleware uses this identity validator for uncompressed
		// responses and derives a weak coding-specific validator for encoded ones.
		ownerState.SetStaticValidator(fileTag)
		if revalidation {
			// Let ServeContent answer the cache's conditional request.
			w.Header().Set(httpx.HeaderETag, staticValidatorTag(fileTag, owner, false, compressionActive, compressionInfo, hasCompressionInfo, w.Header()))
		}
	}

	serveReq := r
	if !evaluateConditionals && hasConditionalHeaders(r.Header) {
		// Let the ETag middleware evaluate conditionals against the final
		// representation instead of ServeContent answering them against the
		// file's identity metadata.
		serveReq = r.Clone(r.Context())
		serveReq.Header.Del(httpx.HeaderIfNoneMatch)
		serveReq.Header.Del(httpx.HeaderIfModifiedSince)
		serveReq.Header.Del(httpx.HeaderIfMatch)
		serveReq.Header.Del(httpx.HeaderIfUnmodifiedSince)
	} else if evaluateConditionals {
		serveReq = sanitizeDateConditionals(r)
	}

	restorer := &staticHeaderRestorer{
		ResponseWriter:    w,
		cacheControl:      w.Header().Get(httpx.HeaderCacheControl),
		etag:              w.Header().Get(httpx.HeaderETag),
		contentType:       w.Header().Get(httpx.HeaderContentType),
		compressionActive: mwutil.CompressionActive(r.Context()),
	}
	http.ServeContent(restorer, serveReq, name, info.ModTime(), content)
}

// staticETagFallback reports whether the ETag middleware cannot generate a
// validator for this static response and ServeContent must own validation.
func staticETagFallback(owner mwutil.ETagOwnerConfig, info fs.FileInfo, contentType, cacheControl string) bool {
	if info.Size() == 0 {
		return true
	}
	if owner.MaxBufferSize > 0 && info.Size() > owner.MaxBufferSize {
		return true
	}
	if _, skip := owner.SkipStatusCodes[http.StatusOK]; skip {
		return true
	}
	if contentType != "" {
		if idx := strings.Index(contentType, ";"); idx != -1 {
			contentType = strings.TrimSpace(contentType[:idx])
		}
		if _, skip := owner.SkipContentTypes[contentType]; skip {
			return true
		}
	}
	return strings.Contains(cacheControl, httpx.CacheControlNoStore)
}

func staticValidatorTag(tag string, owner mwutil.ETagOwnerConfig, rangeRequest, compressionActive bool, info mwutil.CompressionInfo, hasInfo bool, h http.Header) string {
	if rangeRequest {
		return applyWeakStaticETag(tag, owner.Weak)
	}
	if compressionActive {
		if hasInfo && info.Encoding != "" && info.CanEncode != nil && info.CanEncode(h) {
			algorithm := owner.Algorithm
			if algorithm == "" {
				algorithm = "fnv"
			}
			return mwutil.StaticCodingETag(tag, info.Encoding, algorithm)
		}
		return applyWeakStaticETag(tag, true)
	}
	return applyWeakStaticETag(tag, owner.Weak)
}

func applyWeakStaticETag(tag string, weak bool) string {
	if weak && !strings.HasPrefix(tag, "W/") {
		return "W/" + tag
	}
	return tag
}

func hasConditionalHeaders(h http.Header) bool {
	return h.Get(httpx.HeaderIfNoneMatch) != "" ||
		h.Get(httpx.HeaderIfModifiedSince) != "" ||
		h.Get(httpx.HeaderIfMatch) != "" ||
		h.Get(httpx.HeaderIfUnmodifiedSince) != ""
}

// sanitizeDateConditionals removes malformed or repeated date conditionals so
// http.ServeContent does not evaluate only the first field line.
func sanitizeDateConditionals(r *http.Request) *http.Request {
	invalid := func(name string) bool {
		values := r.Header.Values(name)
		if len(values) == 0 {
			return false
		}
		if len(values) != 1 {
			return true
		}
		return strings.TrimSpace(values[0]) != "" && conditional.DateValue(values) == ""
	}
	modified := invalid(httpx.HeaderIfModifiedSince) || invalid(httpx.HeaderIfUnmodifiedSince)
	if !modified {
		return r
	}
	clone := r.Clone(r.Context())
	for _, name := range []string{httpx.HeaderIfModifiedSince, httpx.HeaderIfUnmodifiedSince} {
		if invalid(name) {
			clone.Header.Del(name)
		}
	}
	return clone
}

// setStaticContentType sets Content-Type before ServeContent evaluates
// conditionals so compression middleware can classify 304 and error responses
// as well as 200 responses.
func (h *staticHandler) setStaticContentType(w http.ResponseWriter, name string, content io.ReadSeeker) error {
	ext := strings.ToLower(path.Ext(name))
	if contentType := h.contentTypes[ext]; contentType != "" {
		w.Header().Set(httpx.HeaderContentType, contentType)
		return nil
	}
	if _, haveType := w.Header()[httpx.HeaderContentType]; haveType {
		return nil
	}
	if contentType := mime.TypeByExtension(ext); contentType != "" {
		w.Header().Set(httpx.HeaderContentType, contentType)
		return nil
	}

	if _, err := content.Seek(0, io.SeekStart); err != nil {
		return err
	}
	var buf [512]byte
	n, readErr := io.ReadFull(content, buf[:])
	if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		return readErr
	}
	if _, err := content.Seek(0, io.SeekStart); err != nil {
		return err
	}
	w.Header().Set(httpx.HeaderContentType, http.DetectContentType(buf[:n]))
	return nil
}

// staticHeaderRestorer restores headers that http.ServeContent clears before
// writing a 304 Not Modified or 416 Range Not Satisfiable response. Restoring
// Content-Type on 304 when compression is active lets it classify the response
// and add Vary before removing the header again.
type staticHeaderRestorer struct {
	http.ResponseWriter
	cacheControl      string
	etag              string
	contentType       string
	compressionActive bool
	wroteHeader       bool
}

func (w *staticHeaderRestorer) WriteHeader(code int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	switch code {
	case http.StatusRequestedRangeNotSatisfiable:
		if w.cacheControl != "" {
			w.ResponseWriter.Header().Set(httpx.HeaderCacheControl, w.cacheControl)
		}
		if w.etag != "" {
			w.ResponseWriter.Header().Set(httpx.HeaderETag, w.etag)
		}
	case http.StatusNotModified:
		if w.compressionActive && w.contentType != "" {
			w.ResponseWriter.Header().Set(httpx.HeaderContentType, w.contentType)
		}
	case http.StatusPreconditionFailed:
		// ServeContent writes a bodyless 412. Removing Content-Type keeps
		// compression from treating it as a compressible representation.
		w.ResponseWriter.Header().Del(httpx.HeaderContentType)
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *staticHeaderRestorer) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(p)
}

// ReadFrom forwards to the underlying writer's ReadFrom when available so
// ServeContent keeps zero-copy file serving optimizations.
func (w *staticHeaderRestorer) ReadFrom(r io.Reader) (int64, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	if rf, ok := w.ResponseWriter.(io.ReaderFrom); ok {
		return rf.ReadFrom(r)
	}
	return io.Copy(struct{ io.Writer }{w}, r)
}

// staticContent returns the file as an io.ReadSeeker. Files that cannot seek
// are read into memory so ServeContent can still handle conditional and range
// requests.
func staticContent(file fs.File) (io.ReadSeeker, error) {
	if rs, ok := file.(io.ReadSeeker); ok {
		return rs, nil
	}
	data, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}
	return bytes.NewReader(data), nil
}

// staticName converts a request path to a clean name within the filesystem.
// path.Clean removes traversal segments; there is no need to reject ".."
// substrings in legitimate file names.
func staticName(requestPath string) string {
	name := strings.TrimPrefix(path.Clean("/"+requestPath), "/")
	if name == "" {
		return "."
	}
	return name
}

// hasAPIPrefix reports whether the request path is under a configured prefix.
func (h *staticHandler) hasAPIPrefix(requestPath string) bool {
	clean := path.Clean("/" + requestPath)
	for _, prefix := range h.apiPrefixes {
		if hasPathPrefix(clean, prefix) {
			return true
		}
	}
	return false
}

// staticRedirect redirects to location, preserving the query string.
func staticRedirect(w http.ResponseWriter, r *http.Request, location string) {
	// Only same-host absolute paths are redirected. Browsers read a location
	// beginning with "//" or "/\\" as an absolute URL on another origin. The
	// explicit "./" index redirect is the one safe relative target.
	if location != "./" {
		if len(location) <= 1 || location[0] != '/' || location[1] == '/' || location[1] == '\\' {
			location = "/"
		} else {
			// Callers build paths from decoded URL paths, so re-escape reserved
			// characters before placing the path in the Location header.
			location = (&url.URL{Path: location}).EscapedPath()
		}
	}
	if r.URL.RawQuery != "" {
		location += "?" + r.URL.RawQuery
	}
	//nolint:gosec // location passed the same-host path check above
	http.Redirect(w, r, location, http.StatusMovedPermanently)
}

// isStaticMissingError reports whether err means the path is absent or escapes
// the served root. Escapes are treated like missing paths so the SPA fallback
// can take over without exposing the target.
func isStaticMissingError(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || isRootEscapeError(err)
}

// isRootEscapeError reports whether err is the os.Root error returned when a
// path or symlink resolves outside the root. os.Root does not export the
// error value, so match its documented message.
func isRootEscapeError(err error) bool {
	return err != nil && strings.Contains(err.Error(), "path escapes from parent")
}

// isIndexHTMLPath reports whether name points directly at an index.html file.
// http.FileServer redirects those requests to "./" instead of serving the file,
// so cache metadata must not be attached to the redirect.
func isIndexHTMLPath(name string) bool {
	return name == "index.html" || strings.HasSuffix(name, "/index.html")
}

// staticETagCache derives ETags for static files. Files with a modification
// time use it plus size; files with a zero modification time, such as embed.FS
// entries, derive the ETag from their content on every request because a zero
// modtime cannot signal a same-size content change.
type staticETagCache struct{}

func newStaticETagCache() *staticETagCache {
	return &staticETagCache{}
}

// get returns the ETag for a file. content must be positioned at the start and
// is left at the start after hashing.
func (c *staticETagCache) get(info fs.FileInfo, content io.ReadSeeker) string {
	if modTime := info.ModTime(); !modTime.IsZero() {
		// Nanoseconds keep a same-size rewrite within one second from keeping
		// the previous ETag.
		return etag.GenerateFromFile(modTime.UnixNano(), info.Size(), false)
	}

	if _, err := content.Seek(0, io.SeekStart); err != nil {
		return ""
	}
	h := fnv.New64a()
	if _, err := io.Copy(h, content); err != nil {
		return ""
	}
	if _, err := content.Seek(0, io.SeekStart); err != nil {
		return ""
	}

	return `"` + strconv.FormatUint(h.Sum64(), 16) + `"`
}

// setStaticCacheControl applies the configured Cache-Control value before the
// file is served. ServeContent may still answer with 304 Not Modified or 416
// Range Not Satisfiable, so the value is not limited to 200 OK responses.
func setStaticCacheControl(w http.ResponseWriter, cacheControl func(string, bool) string, name string, fallback bool) {
	if cacheControl == nil {
		return
	}
	if value := cacheControl(name, fallback); value != "" {
		w.Header().Set(httpx.HeaderCacheControl, value)
	}
}

// hasPathPrefix reports whether p is prefix itself or is under prefix,
// treating prefix as a path segment rather than a raw string prefix. A
// trailing slash on prefix is ignored, so "/api/" matches "/api" and
// "/api/notes" but not "/apix".
func hasPathPrefix(p, prefix string) bool {
	if prefix == "" {
		return false
	}
	if prefix == "/" {
		return true
	}
	prefix = strings.TrimSuffix(prefix, "/")
	return p == prefix || strings.HasPrefix(p, prefix+"/")
}
