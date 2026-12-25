package client

import (
	"errors"
	"strings"
)

// DefaultAPIVersionHeader is the header used by zerohttp versioning.
const DefaultAPIVersionHeader = "API-Version"

// WithAPIVersion sends version in the API-Version request header.
func WithAPIVersion(version string) Option {
	return WithAPIVersionHeader(DefaultAPIVersionHeader, version)
}

// WithAPIVersionHeader sends version in a custom request header. It is useful
// when the server's versioning middleware uses Config.Header.
func WithAPIVersionHeader(header, version string) Option {
	header = strings.TrimSpace(header)
	version = strings.TrimSpace(version)
	return func(cfg *config) error {
		if header == "" {
			return errors.New("client: API version header cannot be empty")
		}
		if version == "" {
			return errors.New("client: API version cannot be empty")
		}
		cfg.apiVersionHeader = header
		cfg.apiVersion = version

		return nil
	}
}

// WithAccept sets the default Accept header for operations that do not select
// their own representation. Generated methods that request text or streaming
// responses override it. Use it for vendor media type version negotiation.
func WithAccept(mediaType string) Option {
	mediaType = strings.TrimSpace(mediaType)
	return func(cfg *config) error {
		if mediaType == "" {
			return errors.New("client: default Accept cannot be empty")
		}
		cfg.defaultAccept = mediaType

		return nil
	}
}
