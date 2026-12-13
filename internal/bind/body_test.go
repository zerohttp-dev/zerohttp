package bind

import (
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestRequestBodyLen(t *testing.T) {
	body := NewRequestBody(strings.NewReader("abcdef"), 6)
	zhtest.AssertFalse(t, body.UnknownLength())
	zhtest.AssertEqual(t, 6, body.Len())

	buf := make([]byte, 2)
	_, err := body.Read(buf)
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, 4, body.Len())

	_, err = body.Read(buf)
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, 2, body.Len())
}

func TestRequestBodyUnknownLength(t *testing.T) {
	body := NewRequestBody(strings.NewReader("abcdef"), -1)
	zhtest.AssertTrue(t, body.UnknownLength())
	zhtest.AssertEqual(t, -1, body.Len())

	buf := make([]byte, 3)
	n, err := body.Read(buf)
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, 3, n)
	zhtest.AssertEqual(t, -1, body.Len())
}
