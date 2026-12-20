// Package passwords checks and stores passwords. The game sends them as MD5, so that is what bcrypt gets.
package passwords

import (
	"crypto/md5"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

const minLength = 8

// MD5 returns the hash that game clients send.
func MD5(password string) string {
	return fmt.Sprintf("%x", md5.Sum([]byte(password)))
}

func Hash(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(MD5(password)), bcrypt.DefaultCost)
	return string(hash), err
}

// OfNobody is the hash of a password that nobody knows.
const OfNobody = "$2a$10$w26RK2Y5JB4.DATHo8SW/uolFQy.9KWvvg9tVB9WmGBYgpPxyySRC"

func Matches(hash string, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(MD5(password))) == nil
}

// NeedsRehash is true for passwords from when their hashes were cheaper to guess.
func NeedsRehash(hash string) bool {
	cost, err := bcrypt.Cost([]byte(hash))
	return err == nil && cost < bcrypt.DefaultCost
}

// Problem says why nobody should use this password. It's empty if there is no reason.
type Problem string

const (
	TooShort  Problem = "password_too_short"
	TooCommon Problem = "password_too_common"
)

func Check(password string) Problem {
	if len(password) < minLength {
		return TooShort
	}
	for _, common := range mostCommon {
		if common == password {
			return TooCommon
		}
	}
	return ""
}
