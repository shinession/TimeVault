// Package ssoclient asks the company's single sign-on service for the result of a sign-in, with the key of TimeVault there
// (TIMEVAULT_SSO_KEY). The service gives a result out once and its log names TimeVault as the caller; without a key the
// result is read from Redis instead (internal/redisuser).
package ssoclient

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"timevault/internal/auth"
)

// keyText is what a key looks like: printable ASCII without spaces, so that it fits a header.
var keyText = regexp.MustCompile(`^[!-~]{16,200}$`)

// tokenText is the shape of a login token the sign-on service accepts.
var tokenText = regexp.MustCompile(`^[a-z0-9]{16,40}$`)

const (
	maxAnswer = 64 << 10     // bytes of an answer
	maxText   = 254          // runes of a text in a result
	maxUnix   = 253402300799 // the last second of the year 9999
)

// ValidKey reports whether a text can be a key of the sign-on service.
func ValidKey(key string) bool { return keyText.MatchString(key) }

// Client reads sign-on results from the sign-on service (its route /sso/api/result, version 0.1.3 or later).
type Client struct {
	url string
	key string
	hc  *http.Client
}

// New returns a client for the sign-on service at host (scheme://host[:port], as config.Config.SSOHost holds it).
func New(host, key string, timeout time.Duration) (*Client, error) {
	if host == "" {
		return nil, errors.New("ssoclient: the address of the sign-on service is empty")
	}
	if !ValidKey(key) {
		return nil, errors.New("ssoclient: the key of the sign-on service is empty or has characters that no key has")
	}
	// A redirect is not followed: the key is for the sign-on service only.
	stay := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{url: strings.TrimRight(host, "/") + "/sso/api/result", key: key, hc: &http.Client{Timeout: timeout, CheckRedirect: stay}}, nil
}

// SSOResult asks for the result of a login token. The answers are those of auth.SSODirectory: auth.ErrSSOPending while there
// is nothing, auth.ErrInvalidCredentials for an answer that is not a result, and auth.ErrUnavailable when the service cannot
// be asked, which includes a key that it does not know. A result is gone at the service once it was read.
func (c *Client) SSOResult(ctx context.Context, token string) (auth.SSOResult, error) {
	if !tokenText.MatchString(token) {
		return auth.SSOResult{}, auth.ErrSSOPending
	}
	body, err := json.Marshal(map[string]string{"token": token})
	if err != nil {
		return auth.SSOResult{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return auth.SSOResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.key)
	resp, err := c.hc.Do(req)
	if err != nil {
		return auth.SSOResult{}, fmt.Errorf("%w: the sign-on service cannot be reached: %v", auth.ErrUnavailable, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err != nil {
		return auth.SSOResult{}, fmt.Errorf("%w: the answer of the sign-on service cannot be read: %v", auth.ErrUnavailable, err)
	}
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return auth.SSOResult{}, fmt.Errorf("%w: the sign-on service does not know the key of TimeVault (TIMEVAULT_SSO_KEY)", auth.ErrUnavailable)
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		return auth.SSOResult{}, fmt.Errorf("%w: the sign-on service gives out no results (it needs version 0.1.3 or later), status %d", auth.ErrUnavailable, resp.StatusCode)
	default:
		return auth.SSOResult{}, fmt.Errorf("%w: the sign-on service answered status %d", auth.ErrUnavailable, resp.StatusCode)
	}
	if len(raw) > maxAnswer {
		return auth.SSOResult{}, fmt.Errorf("%w: the answer of the sign-on service is too large", auth.ErrInvalidCredentials)
	}
	return parse(raw)
}

// parse reads a result. A known field of the wrong type makes the whole result unreadable.
func parse(raw []byte) (auth.SSOResult, error) {
	var in struct {
		Status      *string  `json:"status"`
		ECode       *string  `json:"ee_code"`
		WindowsUser *string  `json:"windows_user"`
		IP          *string  `json:"ip"`
		TS          *float64 `json:"ts"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return auth.SSOResult{}, fmt.Errorf("%w: the answer of the sign-on service is not a result: %v", auth.ErrInvalidCredentials, err)
	}
	var res auth.SSOResult
	for _, f := range []struct {
		name string
		from *string
		to   *string
	}{{"status", in.Status, &res.Status}, {"ee_code", in.ECode, &res.ECode}, {"windows_user", in.WindowsUser, &res.WindowsUser}, {"ip", in.IP, &res.IP}} {
		if f.from == nil {
			continue
		}
		if !plain(*f.from) {
			return auth.SSOResult{}, fmt.Errorf("%w: %s of the sign-on result is not a plain text", auth.ErrInvalidCredentials, f.name)
		}
		*f.to = strings.TrimSpace(*f.from)
	}
	if res.Status == "" {
		return auth.SSOResult{}, fmt.Errorf("%w: the sign-on result has no status", auth.ErrInvalidCredentials)
	}
	if res.Status == "pending" {
		return auth.SSOResult{}, auth.ErrSSOPending
	}
	if in.TS != nil {
		if *in.TS < 0 || *in.TS > maxUnix {
			return auth.SSOResult{}, fmt.Errorf("%w: ts of the sign-on result is not a time", auth.ErrInvalidCredentials)
		}
		whole, frac := math.Modf(*in.TS)
		res.At = time.Unix(int64(whole), int64(frac*1e9)).UTC()
	}
	return res, nil
}

// plain reports whether a text is short, valid UTF-8 and free of control characters.
func plain(s string) bool {
	return len(s) <= 4*maxText && utf8.ValidString(s) && utf8.RuneCountInString(s) <= maxText && strings.IndexFunc(s, unicode.IsControl) < 0
}

// Check asks for the result of a token that nobody has: the service answers "pending" when it runs, knows the key and
// reaches its Redis. Nothing is read or written there.
func (c *Client) Check(ctx context.Context) error {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return err
	}
	_, err := c.SSOResult(ctx, hex.EncodeToString(b[:]))
	switch {
	case errors.Is(err, auth.ErrSSOPending):
		return nil
	case err == nil:
		return errors.New("the sign-on service has a result for a token that was never given out")
	}
	return err
}
