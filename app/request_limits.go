package app

import (
	"bytes"

	"github.com/valyala/fasthttp"

	v1 "github.com/osuAkatsuki/akatsuki-api/app/v1"
	"github.com/osuAkatsuki/akatsuki-api/common"
)

// maxBodyBytes is for everything but images. The biggest are userpages, which have up to 64 kB of text.
const maxBodyBytes = 1 << 20

// RequestLimits says how big a request may be. It's asked before the body is read into memory.
func RequestLimits(header *fasthttp.RequestHeader) fasthttp.RequestConfig {
	if bytes.HasPrefix(header.ContentType(), []byte("image/")) {
		return fasthttp.RequestConfig{MaxRequestBodySize: v1.MaxImageBytes}
	}
	return fasthttp.RequestConfig{MaxRequestBodySize: maxBodyBytes}
}

// HandleBadRequest answers requests that couldn't be read.
func HandleBadRequest(c *fasthttp.RequestCtx, err error) {
	refusal := common.Refuse(fasthttp.StatusBadRequest, "bad_request", "The request couldn't be read.")
	if err == fasthttp.ErrBodyTooLarge {
		refusal = common.Refuse(fasthttp.StatusRequestEntityTooLarge, "too_big", "The request is too big.")
	}
	c.SetStatusCode(refusal.GetCode())
	mkjson(c, refusal)
}
