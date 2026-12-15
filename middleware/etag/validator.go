package etag

import (
	"hash/fnv"
	"io"
	"maps"
	"net/http"
	"strconv"
)

// ByPath returns a Validator that supplies a precomputed tag for requests
// whose URL path exactly matches a key in tags. The map is copied, so later
// changes do not affect the validator. A nil map matches nothing.
func ByPath(tags map[string]string) func(r *http.Request) (tag string, ok bool) {
	snapshot := maps.Clone(tags)
	return func(r *http.Request) (string, bool) {
		tag, ok := snapshot[r.URL.Path]
		return tag, ok
	}
}

// WeakTag formats token as a weak entity-tag. token must be the opaque value
// without quotes or a W/ prefix. Use it for a validator known before the
// handler runs, such as a build version.
func WeakTag(token string) string {
	return `W/"` + token + `"`
}

// WeakETag renders content through render and returns a weak entity-tag for the
// complete output. The tag is known before any request is served, so it can be
// used with Config.Validator to keep responses streamable. Content must be
// stable for the life of the process; request-dependent content must derive its
// validator from the request instead.
func WeakETag(render func(w io.Writer) error) (string, error) {
	h := fnv.New64a()
	if err := render(h); err != nil {
		return "", err
	}
	return WeakTag(strconv.FormatUint(h.Sum64(), 16)), nil
}
