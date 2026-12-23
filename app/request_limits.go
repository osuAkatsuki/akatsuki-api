package app

import (
	"bytes"

	"github.com/valyala/fasthttp"

	v1 "github.com/osuAkatsuki/akatsuki-api/app/v1"
	"github.com/osuAkatsuki/akatsuki-api/common"
)

// maxBodyBytes is for everything but images. The biggest are userpages, which have up to 64 kB of text.
const maxBodyBytes = 1 << 20

// maxHeaderBytes is for the URL and all headers together, cookies included. It's above the 32 kB that nginx lets through by
// default, so that nginx's limit is the one that counts.
const maxHeaderBytes = 40 << 10

// NewServer returns a server with the API's limits on requests.
func NewServer(handler fasthttp.RequestHandler) *fasthttp.Server {
	return &fasthttp.Server{
		Handler:        handler,
		HeaderReceived: requestLimits,
		ErrorHandler:   handleBadRequest,
		ReadBufferSize: maxHeaderBytes,
	}
}

// requestLimits says how big a request's body may be. It's asked before the body is read into memory.
func requestLimits(header *fasthttp.RequestHeader) fasthttp.RequestConfig {
	if bytes.HasPrefix(header.ContentType(), []byte("image/")) {
		return fasthttp.RequestConfig{MaxRequestBodySize: v1.MaxImageBytes}
	}
	return fasthttp.RequestConfig{MaxRequestBodySize: maxBodyBytes}
}

// handleBadRequest answers requests that couldn't be read.
func handleBadRequest(c *fasthttp.RequestCtx, err error) {
	refusal := common.Refuse(fasthttp.StatusBadRequest, "bad_request", "The request couldn't be read.")
	if err == fasthttp.ErrBodyTooLarge {
		refusal = common.Refuse(fasthttp.StatusRequestEntityTooLarge, "too_big", "The request is too big.")
	}
	c.SetStatusCode(refusal.GetCode())
	mkjson(c, refusal)
}
