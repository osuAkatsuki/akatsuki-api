package app

import (
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/valyala/fasthttp"
)

func serve(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := NewServer(func(c *fasthttp.RequestCtx) { c.SetStatusCode(fasthttp.StatusNoContent) })
	go server.Serve(listener)
	t.Cleanup(func() { listener.Close() })
	return "http://" + listener.Addr().String()
}

func TestServerReadsLongURLsAndCookies(t *testing.T) {
	url := serve(t) + "/api/v1/osu/callback?code=" + strings.Repeat("a", 7<<10)
	request, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		request.Header.Add("Cookie", "padding="+strings.Repeat("a", 7<<10))
	}

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Errorf("got status %d, want %d", response.StatusCode, http.StatusNoContent)
	}
}
