package mail

import (
	"strings"
	"testing"
)

func TestEveryLanguageHasEveryEmail(t *testing.T) {
	for language := range texts {
		for _, kind := range []Kind{PasswordReset, EmailChanged, DataExported} {
			subject, body := compose(kind, "some player", "https://example.org/link", language)
			if subject == "" || strings.Contains(body, "%!") {
				t.Errorf("%s in %s is broken: %q, %q", kind.name, language, subject, body)
			}
			languages := 1
			if language != english {
				languages = 2
			}
			if got := strings.Count(body, "some player"); got != languages {
				t.Errorf("%s in %s names the player %d times, want %d", kind.name, language, got, languages)
			}
			if got := strings.Count(body, "https://example.org/link"); got != languages {
				t.Errorf("%s in %s has the link %d times, want %d", kind.name, language, got, languages)
			}
		}
	}
}

func TestUnknownLanguageIsEnglish(t *testing.T) {
	_, want := compose(PasswordReset, "a", "b", english)
	if _, got := compose(PasswordReset, "a", "b", "xx"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
