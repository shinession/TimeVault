package ssoclient

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"timevault/internal/auth"
)

const (
	testKey   = "sso_the-key-of-timevault"
	testToken = "abcdefghijklmnopqrstuvwx"
)

// service is a sign-on service that gives one answer; calls counts the requests.
func service(t *testing.T, status int, reply string) (*Client, *int) {
	t.Helper()
	calls := new(int)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*calls++
		if r.Method != http.MethodPost || r.URL.Path != "/sso/api/result" || r.Header.Get("Authorization") != "Bearer "+testKey || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("unexpected request %s %s %v", r.Method, r.URL.Path, r.Header)
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body) != 1 || !tokenText.MatchString(body["token"]) {
			t.Errorf("body %v, %v", body, err)
		}
		if status == http.StatusTemporaryRedirect {
			w.Header().Set("Location", "/elsewhere")
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	c, err := New(srv.URL, testKey, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return c, calls
}

func TestTheResultOfASignIn(t *testing.T) {
	c, _ := service(t, 200, `{"status":"ok","windows_user":"CO\\E1001","ee_code":" E1001 ","ip":"10.1.2.3","ts":1763256000.25,"later":[1]}`)
	got, err := c.SSOResult(context.Background(), testToken)
	want := auth.SSOResult{Status: "ok", ECode: "E1001", WindowsUser: `CO\E1001`, IP: "10.1.2.3", At: time.Unix(1763256000, 250_000_000).UTC()}
	if err != nil || got != want {
		t.Fatalf("%+v, %v, want %+v", got, err, want)
	}
	if err := c.Check(context.Background()); err == nil {
		t.Error("a result for the token of a check is not right")
	}

	c, _ = service(t, 200, `{"status":"no_user","ip":"10.1.2.3","ts":1763256000}`)
	if got, err := c.SSOResult(context.Background(), testToken); err != nil || got.Status != "no_user" || got.ECode != "" {
		t.Errorf("no Windows user: %+v, %v", got, err)
	}
}

func TestNoResultYet(t *testing.T) {
	c, calls := service(t, 200, `{"status":"pending"}`)
	if _, err := c.SSOResult(context.Background(), testToken); !errors.Is(err, auth.ErrSSOPending) {
		t.Errorf("%v, want ErrSSOPending", err)
	}
	if err := c.Check(context.Background()); err != nil {
		t.Errorf("check: %v", err)
	}
	if *calls != 2 {
		t.Errorf("%d calls", *calls)
	}
	// a token of another shape is never sent
	for _, token := range []string{"", "short", testToken + "*", strings.ToUpper(testToken)} {
		if _, err := c.SSOResult(context.Background(), token); !errors.Is(err, auth.ErrSSOPending) || *calls != 2 {
			t.Errorf("%q: %v after %d calls", token, err, *calls)
		}
	}
}

func TestWhatIsNotAResult(t *testing.T) {
	for _, tc := range []struct {
		status int
		reply  string
		want   error
		says   string
	}{
		{401, `{"status":"error"}`, auth.ErrUnavailable, "TIMEVAULT_SSO_KEY"},
		{404, `{"detail":"Not Found"}`, auth.ErrUnavailable, "0.1.3"},
		{405, ``, auth.ErrUnavailable, "0.1.3"},
		{307, ``, auth.ErrUnavailable, "307"}, // not followed: the key is for the sign-on service only
		{503, ``, auth.ErrUnavailable, "503"},
		{200, `<html>proxy error</html>`, auth.ErrInvalidCredentials, "not a result"},
		{200, `["ok"]`, auth.ErrInvalidCredentials, "not a result"},
		{200, `{"ee_code":"E1001"}`, auth.ErrInvalidCredentials, "no status"},
		{200, `{"status":"ok","ee_code":7}`, auth.ErrInvalidCredentials, "not a result"},
		{200, `{"status":"ok","ee_code":"E1\n001"}`, auth.ErrInvalidCredentials, "ee_code"},
		{200, `{"status":"ok","windows_user":"` + strings.Repeat("A", 300) + `"}`, auth.ErrInvalidCredentials, "windows_user"},
		{200, `{"status":"ok","ts":-1}`, auth.ErrInvalidCredentials, "ts"},
		{200, `{"status":"ok","ts":1e300}`, auth.ErrInvalidCredentials, "ts"},
		{200, strings.Repeat(" ", maxAnswer+1), auth.ErrInvalidCredentials, "too large"},
	} {
		c, calls := service(t, tc.status, tc.reply)
		got, err := c.SSOResult(context.Background(), testToken)
		if !errors.Is(err, tc.want) || !strings.Contains(err.Error(), tc.says) || got != (auth.SSOResult{}) || *calls != 1 {
			t.Errorf("%d %.40s: %+v, %v after %d calls", tc.status, tc.reply, got, err, *calls)
		}
		if strings.Contains(err.Error(), testKey) {
			t.Errorf("the key must not be in an error: %v", err)
		}
	}
}

func TestAServiceThatIsDownIsUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	c, err := New(srv.URL, testKey, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.SSOResult(context.Background(), testToken); !errors.Is(err, auth.ErrUnavailable) || errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("%v", err)
	}
	if err := c.Check(context.Background()); err == nil {
		t.Error("the check of a service that is down")
	}
}

func TestWhatANewClientNeeds(t *testing.T) {
	for _, key := range []string{"", "short", "sso_with a space in it", "sso_with\r\nHeader: x", "sso_schl\u00fcssel-mit-umlaut"} {
		if _, err := New("http://sso.example.test", key, 0); err == nil || ValidKey(key) {
			t.Errorf("%q must be refused", key)
		}
	}
	if _, err := New("", testKey, 0); err == nil {
		t.Error("an address is needed")
	}
}
