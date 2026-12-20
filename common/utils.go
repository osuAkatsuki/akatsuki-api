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

// akatsuki.pw belongs to somebody else since March 2026. Profiles of relax are /u/<id or name>?rx=1 on akatsuki.gg, also
// those that were /rx/u/ or on relax.akatsuki.pw, which doesn't exist as relax.akatsuki.gg.
var oldDomain = []struct {
	pattern     *regexp.Regexp
	replacement string
}{
	{regexp.MustCompile(`(?i)a\.relax\.akatsuki\.pw\b`), "a.akatsuki.gg"},
	{regexp.MustCompile(`(?i)(?:relax\.|www\.)?akatsuki\.pw/rx/u/([A-Za-z0-9_%-]+)\?`), "akatsuki.gg/u/${1}?rx=1&"},
	{regexp.MustCompile(`(?i)(?:relax\.|www\.)?akatsuki\.pw/rx/u/([A-Za-z0-9_%-]+)`), "akatsuki.gg/u/${1}?rx=1"},
	{regexp.MustCompile(`(?i)relax\.akatsuki\.pw/u/([A-Za-z0-9_%-]+)\?`), "akatsuki.gg/u/${1}?rx=1&"},
	{regexp.MustCompile(`(?i)relax\.akatsuki\.pw/u/([A-Za-z0-9_%-]+)`), "akatsuki.gg/u/${1}?rx=1"},
	{regexp.MustCompile(`(?i)relax\.akatsuki\.pw\b`), "akatsuki.gg"},
	{regexp.MustCompile(`(?i)akatsuki\.pw\b`), "akatsuki.gg"},
}

// WithoutOldDomain makes links to akatsuki.pw, in what a player wrote, lead to akatsuki.gg. Migration 0043 of
// mysql-database did the same to what was saved before.
func WithoutOldDomain(text string) string {
	// Almost no text has it, and this is much faster than the patterns.
	if !strings.Contains(strings.ToLower(text), "akatsuki.pw") {
		return text
	}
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
