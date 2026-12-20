package common

import (
	"strings"
	"unicode"
)

// SafeUsername returns a name the way users.username_safe has it: lowercase, and with underscores instead of spaces.
// Names only have ASCII letters, and MySQL fails when the column can't hold what it's compared to. So other letters
// become question marks, which no name has either.
func SafeUsername(s string) string {
	return strings.Map(func(letter rune) rune {
		switch {
		case letter == ' ':
			return '_'
		case letter > unicode.MaxASCII:
			return '?'
		}
		return letter
	}, strings.ToLower(s))
}
