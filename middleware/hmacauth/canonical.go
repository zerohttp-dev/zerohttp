package hmacauth

import (
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
)

// canonicalHeader is one signed header in canonical form. Every value of a
// repeated header is kept in order so a proxy cannot add, remove, or reorder
// values without invalidating the signature.
type canonicalHeader struct {
	name   string
	values []string
}

// credentialString binds the access key ID and credential timestamp into the
// canonical request. Both values come from the Authorization header or the
// presigned URL credential, so changing either invalidates the signature.
func credentialString(accessKeyID string, timestamp time.Time) string {
	return accessKeyID + "/" + timestamp.Format(time.RFC3339)
}

// canonicalHeaders resolves the values for the signed header names. For
// presigned URLs, the credential timestamp replaces the timestamp header,
// because the timestamp is carried in the URL credential rather than a header.
// Header values are used exactly as the request carries them: repeated values
// are kept in order and whitespace is not trimmed, so any byte a proxy or
// client changes changes the canonical request.
func canonicalHeaders(r *http.Request, headerNames []string, timestampHeader string, credentialTimestamp time.Time) []canonicalHeader {
	headers := make([]canonicalHeader, 0, len(headerNames))
	timestampHeader = strings.ToLower(strings.TrimSpace(timestampHeader))

	for _, raw := range headerNames {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" {
			continue
		}

		var values []string
		switch {
		case name == "host":
			if r.Host != "" {
				values = []string{r.Host}
			}
		case !credentialTimestamp.IsZero() && name == timestampHeader:
			values = []string{credentialTimestamp.Format(time.RFC3339)}
		default:
			values = r.Header.Values(name)
		}

		if len(values) == 0 {
			// An absent header contributes no line. A header present with an
			// empty value contributes an empty line, so absence and an empty
			// value stay distinguishable.
			continue
		}

		headers = append(headers, canonicalHeader{
			name:   name,
			values: values,
		})
	}

	return headers
}

// appendVersionSelectorHeaders adds the request headers that the versioning
// middleware uses to negotiate an API version. They are covered even when the
// signer did not list them in SignedHeaders, because a proxy that adds,
// removes, or rewrites the selector would otherwise switch the negotiated
// version without invalidating the signature. Accept is always covered because
// media type negotiation can also select a version.
func appendVersionSelectorHeaders(headers []canonicalHeader, r *http.Request, versionHeader string) []canonicalHeader {
	seen := make(map[string]struct{}, len(headers))
	for _, header := range headers {
		seen[header.name] = struct{}{}
	}

	add := func(name string) {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" {
			return
		}
		if _, ok := seen[name]; ok {
			return
		}
		values := r.Header.Values(name)
		if len(values) == 0 {
			return
		}
		seen[name] = struct{}{}
		headers = append(headers, canonicalHeader{name: name, values: values})
	}

	add(versionHeader)
	add("accept")
	return headers
}

// buildCanonicalRequest builds the canonical request shared by the signer and
// the verifier. The first line binds the authentication mode, so a signature
// created for a presigned URL cannot be replayed as header authentication
// after the URL expires. The escaped path is written as-is, so an encoded
// slash keeps a distinct signature from the decoded path. The credential line
// binds the access key ID and timestamp, and every value of every signed header
// is included by name and value in request order.
func buildCanonicalRequest(r *http.Request, query url.Values, credential string, headers []canonicalHeader, bodyHash string, presigned bool) string {
	queryString := buildCanonicalQueryString(query)
	path := mwutil.EscapedPath(r)

	var b strings.Builder
	b.Grow(len(r.Method) + len(path) + len(queryString) + len(credential) + len(bodyHash) + 16)

	if presigned {
		b.WriteString("PRESIGNED")
	} else {
		b.WriteString("HEADER")
	}
	b.WriteByte('\n')
	b.WriteString(strings.ToUpper(r.Method))
	b.WriteByte('\n')
	b.WriteString(path)
	b.WriteByte('\n')
	b.WriteString(queryString)
	b.WriteByte('\n')
	b.WriteString(credential)
	b.WriteByte('\n')

	for _, header := range headers {
		for _, value := range header.values {
			b.WriteString(header.name)
			b.WriteByte(':')
			b.WriteString(value)
			b.WriteByte('\n')
		}
	}

	b.WriteByte('\n')
	b.WriteString(bodyHash)

	return b.String()
}

// buildCanonicalQueryString builds the canonical query string (sorted by key).
func buildCanonicalQueryString(values url.Values) string {
	if len(values) == 0 {
		return ""
	}

	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var parts []string
	for _, k := range keys {
		vals := values[k]
		sort.Strings(vals)
		for _, v := range vals {
			parts = append(parts, url.QueryEscape(k)+"="+url.QueryEscape(v))
		}
	}

	return strings.Join(parts, "&")
}

// validateRequiredHeaders verifies that every required header is present and
// covered by the signed-header list. For presigned URLs, the timestamp header
// is satisfied by the credential timestamp, which is bound by the canonical
// credential line.
func validateRequiredHeaders(
	r *http.Request,
	requiredHeaders []string,
	signedHeaders []string,
	timestampHeader string,
	presigned bool,
) *AuthError {
	signed := make(map[string]bool, len(signedHeaders))
	for _, header := range signedHeaders {
		signed[strings.ToLower(strings.TrimSpace(header))] = true
	}

	timestampHeader = strings.ToLower(strings.TrimSpace(timestampHeader))
	for _, raw := range requiredHeaders {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" {
			continue
		}

		if name == "host" {
			if r.Host == "" {
				return requiredHeaderError(name, "missing")
			}
			if !signed[name] {
				return requiredHeaderError(name, "not signed")
			}
			continue
		}

		if presigned && name == timestampHeader {
			// The credential timestamp is bound by the canonical credential line.
			continue
		}

		if r.Header.Values(name) == nil {
			return requiredHeaderError(name, "missing")
		}
		if !signed[name] {
			return requiredHeaderError(name, "not signed")
		}
	}

	return nil
}

func requiredHeaderError(name, reason string) *AuthError {
	return &AuthError{
		Type:   errMissingHeader.Type,
		Title:  errMissingHeader.Title,
		Status: errMissingHeader.Status,
		Detail: "Required header " + reason + ": " + name,
	}
}

// validateOptionalHeaders verifies that configured optional headers are covered
// by the signature when the request includes them. A header that is absent does
// not need to be signed, which lets clients omit optional headers they do not
// send.
func validateOptionalHeaders(r *http.Request, optionalHeaders, signedHeaders []string) *AuthError {
	if len(optionalHeaders) == 0 {
		return nil
	}

	signed := make(map[string]bool, len(signedHeaders))
	for _, header := range signedHeaders {
		signed[strings.ToLower(strings.TrimSpace(header))] = true
	}

	for _, name := range optionalHeaders {
		present := r.Header.Values(name) != nil
		if name == "host" {
			present = r.Host != ""
		}
		if present && !signed[name] {
			return &AuthError{
				Type:   errUnsignedHeader.Type,
				Title:  errUnsignedHeader.Title,
				Status: errUnsignedHeader.Status,
				Detail: "Header present but not signed: " + name,
			}
		}
	}

	return nil
}
