package v1

import (
	"testing"

	"github.com/osuAkatsuki/akatsuki-api/common"
	"github.com/valyala/fasthttp"
)

func TestScorePinHandlersRejectNonNumericID(t *testing.T) {
	for _, handler := range []struct {
		name string
		fn   func(common.MethodData) common.CodeMessager
	}{
		{"pin", ScoresPinAddPOST},
		{"unpin", ScoresPinDelPOST},
	} {
		t.Run(handler.name, func(t *testing.T) {
			ctx := &fasthttp.RequestCtx{}
			ctx.Request.SetBodyString(`{"id":"not-a-number","rx":0}`)
			md := common.MethodData{
				Ctx:  ctx,
				User: common.Token{UserID: 1},
			}

			var got common.CodeMessager
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("handler panicked: %v", r)
					}
				}()
				got = handler.fn(md)
			}()

			if got.GetCode() != 400 {
				t.Fatalf("code = %d, want 400", got.GetCode())
			}
		})
	}
}
