package mwutil

import (
	"context"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestETagOwnerState(t *testing.T) {
	var nilOwner *ETagOwner
	nilOwner.SetStaticValidator(`"x"`)
	zhtest.AssertEqual(t, "", nilOwner.StaticValidator())
	zhtest.AssertEqual(t, "", nilOwner.TakeStaticValidator())

	owner := NewETagOwner(ETagOwnerConfig{
		MaxBufferSize:    1024,
		SkipStatusCodes:  map[int]struct{}{418: {}},
		SkipContentTypes: map[string]struct{}{"text/plain": {}},
		Algorithm:        "md5",
		Weak:             true,
		ForcedWeak:       true,
		Precomputed:      true,
	})
	owner.SetStaticValidator("")
	zhtest.AssertEqual(t, "", owner.StaticValidator())

	owner.SetStaticValidator(`"tag"`)
	zhtest.AssertEqual(t, `"tag"`, owner.StaticValidator())
	zhtest.AssertEqual(t, `"tag"`, owner.TakeStaticValidator())
	zhtest.AssertEqual(t, "", owner.TakeStaticValidator())
}

func TestETagOwnerContext(t *testing.T) {
	ctx := context.Background()
	_, ok := ETagOwnerFromContext(ctx)
	zhtest.AssertFalse(t, ok)
	_, ok = ETagOwnerConfigFromContext(ctx)
	zhtest.AssertFalse(t, ok)

	owner := NewETagOwner(ETagOwnerConfig{
		MaxBufferSize: 512,
		Algorithm:     "fnv",
		Weak:          true,
		Precomputed:   true,
	})
	ctx = WithETagOwner(ctx, owner)
	got, ok := ETagOwnerFromContext(ctx)
	zhtest.AssertTrue(t, ok)
	zhtest.AssertTrue(t, got == owner)
	cfg, ok := ETagOwnerConfigFromContext(ctx)
	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, int64(512), cfg.MaxBufferSize)
	zhtest.AssertEqual(t, "fnv", cfg.Algorithm)
	zhtest.AssertTrue(t, cfg.Weak)
	zhtest.AssertTrue(t, cfg.Precomputed)

	_, ok = ETagOwnerFromContext(WithETagOwner(ctx, nil))
	zhtest.AssertFalse(t, ok)
}

func TestStaticCodingETag(t *testing.T) {
	fnv := StaticCodingETag(`"identity"`, "gzip", "fnv")
	md5Tag := StaticCodingETag(`"identity"`, "gzip", "md5")
	zhtest.AssertEqual(t, fnv, StaticCodingETag(`"identity"`, "gzip", "fnv"))
	zhtest.AssertEqual(t, md5Tag, StaticCodingETag(`"identity"`, "gzip", "md5"))
	zhtest.AssertTrue(t, fnv != md5Tag)
	zhtest.AssertTrue(t, fnv != StaticCodingETag(`"identity"`, "deflate", "fnv"))
	zhtest.AssertEqual(t, fnv, StaticCodingETag(`"identity"`, "gzip", ""))
	zhtest.AssertEqual(t, len(`W/"0123456789abcdef"`), len(fnv))
	zhtest.AssertEqual(t, len(`W/"0123456789abcdef0123456789abcdef"`), len(md5Tag))
}
