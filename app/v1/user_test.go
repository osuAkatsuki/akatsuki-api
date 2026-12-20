package v1

import (
	"testing"

	"github.com/osuAkatsuki/akatsuki-api/common"
	"github.com/valyala/fasthttp"
)

// Without a database, these only pass if it isn't asked.
func TestNobodyHasANameWithOtherLetters(t *testing.T) {
	for _, test := range []struct {
		endpoint string
		handler  func(common.MethodData) common.CodeMessager
		code     int
	}{
		{"users", UsersGET, 404},
		{"users/full", UserFullGET, 404},
		{"users/userpage", UserUserpageGET, 404},
		{"users/scores/best", UserScoresBestGET, 404},
		{"users/lookup", UserLookupGET, 200},
	} {
		for _, name := range []string{"日本", "сmyui", "é"} {
			ctx := &fasthttp.RequestCtx{}
			ctx.Request.SetRequestURI("/")
			ctx.QueryArgs().Set("name", name)
			if code := test.handler(common.MethodData{Ctx: ctx}).GetCode(); code != test.code {
				t.Errorf("%s answered %q with %d, want %d", test.endpoint, name, code, test.code)
			}
		}
	}
}
