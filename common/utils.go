package common

import (
	"regexp"
	"strings"
)

// SafeUsername makes a string lowercase and replaces all spaces with
// underscores.
func SafeUsername(s string) string {
	return strings.Replace(strings.ToLower(s), " ", "_", -1)
}

// akatsuki.pw belongs to somebody else since March 2026. relax.akatsuki.gg doesn't exist, so its profiles are /rx/u/.
var oldDomain = []struct {
	pattern     *regexp.Regexp
	replacement string
}{
	{regexp.MustCompile(`(?i)a\.relax\.akatsuki\.pw\b`), "a.akatsuki.gg"},
	{regexp.MustCompile(`(?i)relax\.akatsuki\.pw/u/`), "akatsuki.gg/rx/u/"},
	{regexp.MustCompile(`(?i)relax\.akatsuki\.pw\b`), "akatsuki.gg"},
	{regexp.MustCompile(`(?i)akatsuki\.pw\b`), "akatsuki.gg"},
}

// WithoutOldDomain makes links to akatsuki.pw, in what a player wrote, lead to akatsuki.gg. Migration 0043 of
// mysql-database did the same to what was saved before.
func WithoutOldDomain(text string) string {
	for _, rule := range oldDomain {
		text = rule.pattern.ReplaceAllString(text, rule.replacement)
	}
	return text
}

var atOldDomain = regexp.MustCompile(`(?i)[@.]akatsuki\.pw$`)

// IsAtOldDomain is true for email addresses at akatsuki.pw, or one of its subdomains. It isn't ours anymore, so whatever
// is sent there doesn't reach the player.
func IsAtOldDomain(address string) bool {
	return atOldDomain.MatchString(strings.TrimSpace(address))
}
