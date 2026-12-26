// Package client is the runtime for generated zerohttp clients.
//
// It provides JSON, form, multipart, text, binary, and streaming request
// bodies; JSON, text, and streaming responses; RFC 9457 Problem Details
// errors; bearer, basic, API-key, OAuth2, and cookie authentication; CSRF token
// management; session refresh; request and response editors; and opt-in
// retries. Generated packages embed [Client] and call [Client.Do] or
// [Client.DoStream] for each operation.
//
// # Cookie sessions
//
// Browser-oriented APIs issue HttpOnly cookies and protect mutating requests
// with a CSRF token. Configure both and the runtime adds the token, captures
// rotated tokens from response headers, and refetches it after a CSRF
// rejection:
//
//	c, err := client.New(
//	    client.WithBaseURL("https://api.example.com"),
//	    client.WithCookieAuth(),
//	    client.WithCSRF(client.CSRFConfig{TokenPath: "/api/csrf"}),
//	    client.WithSessionRefresh(client.RefreshConfig{
//	        Path:      "/api/auth/refresh",
//	        AuthPaths: []string{"/api/auth/"},
//	    }),
//	    client.WithUnauthorizedHandler(func() {
//	        // The refresh token was rejected. Clear local session state.
//	    }),
//	)
//
// The CSRF token is fetched lazily before the first unsafe request. A 403
// whose Problem Details mention CSRF triggers a refetch and retry. A 401 on a
// non-auth path triggers one refresh and one retry. Concurrent refreshes are
// serialized, so a burst of 401 responses causes a single refresh request.
// Managed CSRF and refresh apply only to requests on the client origin. A
// same-origin [Request.BaseURL] override is used for the token and refresh
// endpoints; an override on another origin is sent without the CSRF token and
// never triggers a refresh. Clients configured with credentials, a cookie jar,
// CSRF, or refresh refuse redirects to another origin, so a redirect cannot
// forward Authorization, Cookie, or CSRF headers to a different scheme, host,
// or port.
//
// # Bearer tokens
//
// Non-browser clients usually send a bearer token instead:
//
//	c, err := client.New(
//	    client.WithBaseURL("https://api.example.com"),
//	    client.WithBearerTokenSource(tokenSource),
//	)
//
// [TokenSource] is called for every request, so short-lived tokens can be
// refreshed without rebuilding the client.
//
// # Requests
//
// Generated packages construct a [Request] with the operation method, path,
// query, headers, and body, then call [Client.Do]. [Value] renders scalar
// path, query, header, and cookie parameters, and [PathParam] escapes one path
// segment. [FormBody] and [MultipartBody] serialize struct bodies. A
// [Request.BodyReader] streams a request body but cannot be replayed, so it
// disables CSRF retry, session refresh, and retries for that call.
//
// Fields that may be absent, null, or set use [Optional]. Generated models
// omit unset optional fields from JSON and preserve explicit nulls.
//
// # Errors
//
// Non-2xx responses return [*Error], which carries the status, headers, body,
// request, and a decoded [Problem]. Generated clients also implement
// [ErrorDecoder] so documented error bodies become typed errors that wrap
// [*Error]. A malformed successful or documented error response returns
// [*DecodeError]. Use errors.AsType to inspect any of them.
//
// # Pagination
//
// The pagination subpackage parses the response headers written by zerohttp's
// pagination package. Generated clients for paginated operations expose a
// Pagination method and, when the operation takes a page query parameter, a
// Pages iterator. Use pagination.Collect to read every page:
//
//	users, err := pagination.Collect(c.ListUsersPages(ctx, params))
//
// # Builtin contracts
//
// Generated clients can also expose typed Server-Sent Events through the sse
// subpackage, idempotency replay metadata, conditional request results with
// ETag and 304 handling, RFC 7240 preferences through the prefer subpackage,
// and rate limit metadata through the ratelimit subpackage. Use
// [WithAPIVersion] or [WithAPIVersionHeader] for header version negotiation
// and [WithAccept] for vendor media type negotiation.
package client
