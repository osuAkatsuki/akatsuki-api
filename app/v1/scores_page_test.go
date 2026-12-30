package v1

import (
	"testing"

	"github.com/osuAkatsuki/akatsuki-api/common"
	"github.com/valyala/fasthttp"
)

var playerScoreLists = map[string]func(common.MethodData) common.CodeMessager{
	"best":   UserScoresBestGET,
	"first":  UserFirstGET,
	"pinned": UserScoresPinnedGET,
	"recent": UserScoresRecentGET,
}

func requestWithQuery(query string) common.MethodData {
	ctx := &fasthttp.RequestCtx{}
	ctx.Request.SetRequestURI("/?" + query)
	return common.MethodData{Ctx: ctx}
}

// Without a database, these only pass if it isn't asked.
func TestPlayerScoresRefusePagesTheyCannotFind(t *testing.T) {
	for list, handler := range playerScoreLists {
		for _, query := range []string{"p=2", "p=1569&l=100", "p=2&after=5", "after=x", "after=-1", "after=0", "after=1.5"} {
			if code := handler(requestWithQuery("id=1000&" + query)).GetCode(); code != 400 {
				t.Errorf("%s answered %q with %d, want 400", list, query, code)
			}
		}
	}
}

func TestTheFirstPageOfScoresNeedsNoCursor(t *testing.T) {
	for _, query := range []string{"", "p=1", "p=0", "after=", "p=1&l=100"} {
		page, refusal := requestedScoresPage(requestWithQuery(query))
		if refusal != nil || page.after != 0 {
			t.Errorf("%q is the page after %d (%v), want the first", query, page.after, refusal)
		}
	}
}

func TestScoresContinueAfterAutopilotIDs(t *testing.T) {
	page, refusal := requestedScoresPage(requestWithQuery("p=1&after=6148914691236517204"))
	if refusal != nil || page.after != 6148914691236517204 {
		t.Errorf("got the page after %d (%v)", page.after, refusal)
	}
}
