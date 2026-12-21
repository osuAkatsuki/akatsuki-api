package limits

import (
	"crypto/md5"
	"encoding/hex"
	"errors"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"gopkg.in/redis.v5"
)

// The game server, the score server and the admin panel use the same counts, so that
// nobody can go on guessing in another place. The keys, the fingerprints and the
// limits have to match theirs.
const (
	wrongPasswordsPerAddress        = 20
	wrongPasswordsPerAccount        = 10
	wrongPasswordsPerTrustedAddress = 100
	wrongPasswordWindow             = time.Hour
)

var (
	// ErrCaptchaNeeded means that a login is only possible with a solved captcha, or
	// from an address that the account was used from before.
	ErrCaptchaNeeded         = errors.New("a captcha is needed after too many wrong passwords")
	ErrTooManyWrongPasswords = errors.New("too many wrong passwords")
)

// LoginAttempt counts as a wrong password until Succeeded is called. Counting only
// after checking the password would let many guesses through at the same moment.
type LoginAttempt struct {
	redis       *redis.Client
	counted     []countedKey
	fingerprint string
}

type countedKey struct {
	key string
	// isNew is false if the same password was counted before
	isNew bool
}

// BeginLogin has to be called before checking a password. It counts the password once
// for the address and once for the account, however often it's tried: after a password
// change, a running game goes on sending the old one. userID is 0 if there is no account
// for the username or email address that was entered.
func BeginLogin(r *redis.Client, db *sqlx.DB, address string, userID int, entered string, passwordMD5 string, captchaSolved bool) (LoginAttempt, error) {
	account := accountName(userID, entered)
	attempt := LoginAttempt{redis: r, fingerprint: fingerprint(account, passwordMD5)}
	mayGoOn := func() (bool, error) {
		if captchaSolved {
			return true, nil
		}
		return isKnownAddress(db, userID, address)
	}

	// The account comes second, so that a refused address never touches its count.
	for _, limited := range []struct {
		key   string
		limit int64
	}{
		{"akatsuki:wrong_passwords:address:" + Network(address), wrongPasswordsPerAddress},
		{"akatsuki:wrong_passwords:account:" + account, wrongPasswordsPerAccount},
	} {
		count, isNew, err := attempt.count(limited.key)
		if err != nil {
			return attempt, err
		}
		if len(attempt.counted) == 1 && count > wrongPasswordsPerTrustedAddress {
			return attempt, firstError(attempt.Succeeded(), ErrTooManyWrongPasswords)
		}
		if !isFull(count, limited.limit, isNew) {
			continue
		}
		if allowed, err := mayGoOn(); err != nil {
			return attempt, err
		} else if !allowed {
			return attempt, firstError(attempt.Succeeded(), ErrCaptchaNeeded)
		}
	}
	return attempt, nil
}

// isFull says whether an attempt goes over a limit. Once the limit is reached, every password that isn't counted yet
// goes over it, and so does every one that is: otherwise the answer would tell which passwords somebody tried.
func isFull(count int64, limit int64, isNew bool) bool {
	return count > limit || (count == limit && !isNew)
}

// count adds the password to a key, and returns how many there are and whether it wasn't there yet.
func (a *LoginAttempt) count(key string) (int64, bool, error) {
	var added, count *redis.IntCmd
	_, err := a.redis.TxPipelined(func(pipe *redis.Pipeline) error {
		added = pipe.SAdd(key, a.fingerprint)
		pipe.Process(redis.NewIntCmd("expire", key, int(wrongPasswordWindow.Seconds()), "nx"))
		count = pipe.SCard(key)
		return nil
	})
	if err != nil {
		return 0, false, err
	}
	isNew := added.Val() == 1
	a.counted = append(a.counted, countedKey{key, isNew})
	return count.Val(), isNew, nil
}

// Succeeded takes the attempt back, because its password wasn't wrong.
func (a LoginAttempt) Succeeded() error {
	for _, counted := range a.counted {
		if !counted.isNew {
			continue
		}
		if err := a.redis.SRem(counted.key, a.fingerprint).Err(); err != nil {
			return err
		}
	}
	return nil
}

func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func isKnownAddress(db *sqlx.DB, userID int, address string) (bool, error) {
	var known []string
	err := db.Select(&known, "SELECT ip FROM ip_user WHERE userid = ?", userID)
	for _, k := range known {
		if Network(k) == Network(address) {
			return true, nil
		}
	}
	return false, err
}

// accountName tells apart how an account was found, because a captcha must not reveal
// which username an email address belongs to. Names without an account are counted too,
// so that it doesn't reveal which ones exist either.
func accountName(userID int, entered string) string {
	if userID == 0 {
		sum := md5.Sum([]byte(entered))
		return "unknown:" + hex.EncodeToString(sum[:8])
	}
	if strings.Contains(entered, "@") {
		return "email:" + strconv.Itoa(userID)
	}
	return strconv.Itoa(userID)
}

// fingerprint is long enough that nobody can choose guesses that count as one.
func fingerprint(account string, passwordMD5 string) string {
	sum := md5.Sum([]byte(account + ":" + passwordMD5))
	return hex.EncodeToString(sum[:8])
}

// network counts an IPv6 network as one address, because one customer gets all of it.
// Network is what counts as one address: an IPv6 network as a whole, because one customer gets all of it.
func Network(address string) string {
	ip, err := netip.ParseAddr(address)
	if err != nil {
		return address
	}
	ip = ip.Unmap().WithZone("")
	if ip.Is6() {
		return netip.PrefixFrom(ip, 64).Masked().String()
	}
	return ip.String()
}
