// Package hmacauth provides HMAC request signing authentication.
//
// HMAC authentication verifies request integrity using a shared secret
// and a signature generated from the request content (similar to AWS Signature v4).
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/hmacauth"
//
//	secrets := map[string]string{"key-id-1": "secret-for-key-1"}
//	app.Use(hmacauth.New(hmacauth.Config{
//	    CredentialStore: func(accessKeyID string) []string {
//	        if secret, ok := secrets[accessKeyID]; ok {
//	            return []string{secret}
//	        }
//	        return nil
//	    },
//	}))
//
// # Signing Requests
//
// Clients sign requests with a [Signer]:
//
//	signer := hmacauth.NewSigner("key-id-1", "secret-for-key-1")
//	err := signer.SignRequest(req)
//
// # Canonical request
//
// Every value of a repeated signed header is included in the order the request
// carries it. Leading and trailing optional whitespace is trimmed before it is
// hashed, because the HTTP transport removes it from received header values; a
// proxy still cannot add, remove, reorder, or rewrite a signed value without
// invalidating the signature.
//
// The Signer includes the request header that selects an API version
// (Config.VersionHeader, "API-Version" by default) and the Accept header in
// SignedHeaders when they are present, so header and media type version
// negotiation are bound to the signature. A request that carries the version
// selector must list it in SignedHeaders; the verifier rejects a header-mode
// request that selects a version without signing it. Verification covers
// exactly the headers named in SignedHeaders.
//
// A presigned URL does not bind the API-Version or Accept values of the
// request that minted it, because the consumer chooses those headers and does
// not know the minting request. Presigned consumers select the version through
// the signed query parameters instead.
//
// Signatures use canonical padded base64. Alternate encodings of the same
// bytes, such as embedded line breaks or non-zero trailing bits, are rejected.
//
// # Replay protection
//
// Requests are accepted inside the configured timestamp window. There is no
// server-side nonce cache; applications that must reject replays add a shared
// store at the application layer.
package hmacauth
