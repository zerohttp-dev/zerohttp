package main

import (
	"context"
	"io"
	"log"
	"net/http"

	"github.com/klauspost/compress/zstd"
	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/middleware/compress"

	"go.zerohttp.dev/zerohttp/v2"
)

// ZstdEncoder implements compress.Encoder.
type ZstdEncoder struct{}

func (e ZstdEncoder) Encode(w io.Writer, level int) io.Writer {
	// Zstd levels are 1 (fastest) through 22 (best).
	if level < 1 || level > 22 {
		return nil
	}
	encoder, err := zstd.NewWriter(w, zstd.WithEncoderLevel(zstd.EncoderLevelFromZstd(level)))
	if err != nil {
		return nil
	}
	return encoder
}

func (e ZstdEncoder) Encoding() string {
	return httpx.ContentEncodingZstd
}

// ZstdProvider implements compress.Provider.
type ZstdProvider struct{}

func (p ZstdProvider) GetEncoder(encoding string) compress.Encoder {
	if encoding == httpx.ContentEncodingZstd {
		return ZstdEncoder{}
	}
	return nil
}

func main() {
	log.Fatal(newApp().Start(context.Background()))
}

func newApp() *zerohttp.Server {
	app := zerohttp.New()

	app.Use(compress.New(compress.Config{
		Level:      6,
		Algorithms: []compress.Algorithm{"zstd", compress.Gzip, compress.Deflate},
		Providers:  []compress.Provider{ZstdProvider{}},
	}))

	app.GET("/", zerohttp.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMETextHTML)
		_, err := w.Write([]byte(`<!DOCTYPE html>
<html>
<head><title>Zstd Compression Demo</title></head>
<body>
<h1>Hello, Zstd Compressed World!</h1>
<p>Zstd provides excellent compression ratios with very fast decompression.</p>
</body>
</html>`))
		return err
	}))

	return app
}
