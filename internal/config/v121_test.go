package config

import (
	"fmt"
	"strings"
	"testing"
)

func TestTheKeyOfTheSignOnServiceIsASecretOfTheEnvironment(t *testing.T) {
	const key = "sso_the-key-of-timevault"
	c, err := Load(lookupFrom(map[string]string{"TIMEVAULT_SSO_KEY": " " + key + " "}))
	if err != nil || c.SSOKey != key {
		t.Fatalf("%q, %v", c.SSOKey, err)
	}
	if shown := fmt.Sprint(c.LogAttrs()...) + fmt.Sprintf("%+v", c.Describe()); strings.Contains(shown, "the-key-of") {
		t.Errorf("the key is shown: %s", shown)
	}
	if c, err := Load(lookupFrom(nil)); err != nil || c.SSOKey != "" {
		t.Errorf("without the setting: %q, %v", c.SSOKey, err)
	}
	for _, bad := range []string{"short", "sso_hunter2 with spaces", "sso_hunter2-schl\u00fcssel"} {
		_, err := Load(lookupFrom(map[string]string{"TIMEVAULT_SSO_KEY": bad}))
		if err == nil || !strings.Contains(err.Error(), "TIMEVAULT_SSO_KEY") || strings.Contains(err.Error(), bad) {
			t.Errorf("%q: %v, want a refusal that names the setting and not the value", bad, err)
		}
	}
	if _, ok := SiteSettingByKey("sso_key"); ok {
		t.Error("a secret is no Site setting: those are in the database and on a page")
	}
}
