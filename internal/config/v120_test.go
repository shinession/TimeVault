package config

import (
	"encoding/base64"
	"strings"
	"testing"
)

// The key and the address with which a server of a group calls the others and answers them (TimeVault 1.2.0).

func TestClusterKey(t *testing.T) {
	seed := make([]byte, 32)
	for i := range seed {
		seed[i] = byte(i)
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding} {
		c, err := Load(lookupFrom(map[string]string{"TIMEVAULT_CLUSTER_KEY": " " + enc.EncodeToString(seed) + " "}))
		if err != nil || string(c.ClusterKey) != string(seed) {
			t.Errorf("a key in %v -> %d bytes, %v", enc, len(c.ClusterKey), err)
		}
		if !c.Describe().ClusterKey {
			t.Error("Describe does not say that there is a key")
		}
	}
	c, err := Load(lookupFrom(nil))
	if err != nil || c.ClusterKey != nil || c.Describe().ClusterKey {
		t.Fatalf("no key -> %v, %v", c.ClusterKey, err)
	}
	for name, bad := range map[string]string{
		"not base64":    "hunter2 secret!",
		"too short":     base64.StdEncoding.EncodeToString(seed[:31]),
		"too long":      base64.StdEncoding.EncodeToString(append(seed, 1)),
		"a session key": base64.StdEncoding.EncodeToString(append(seed, seed...)),
	} {
		_, err := Load(lookupFrom(map[string]string{"TIMEVAULT_CLUSTER_KEY": bad}))
		if err == nil || !strings.Contains(err.Error(), "TIMEVAULT_CLUSTER_KEY") || !strings.Contains(err.Error(), "cluster keygen") {
			t.Errorf("%s: error = %v, want a refusal that names the setting and how to make a key", name, err)
		} else if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("the error repeats the key: %v", err)
		}
	}
	// The key never reaches the log.
	c, _ = Load(lookupFrom(map[string]string{"TIMEVAULT_CLUSTER_KEY": base64.StdEncoding.EncodeToString(seed)}))
	for i := 0; i+1 < len(c.LogAttrs()); i += 2 {
		if v := c.LogAttrs()[i+1]; strings.Contains(strings.ToLower(toText(v)), strings.ToLower(base64.StdEncoding.EncodeToString(seed)[:10])) {
			t.Errorf("the log shows the key under %v", c.LogAttrs()[i])
		}
	}
}

func toText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func TestClusterURL(t *testing.T) {
	cases := []struct {
		env  map[string]string
		want string
	}{
		{nil, ""},
		{map[string]string{"TIMEVAULT_SERVER_HOST": "fs01.example.test"}, "http://fs01.example.test"},
		{map[string]string{"TIMEVAULT_SERVER_HOST": "fs01", "TIMEVAULT_BASE_PATH": "/tv/"}, "http://fs01/tv"},
		{map[string]string{"TIMEVAULT_SERVER_HOST": "fs01", "TIMEVAULT_CLUSTER_URL": " http://10.0.0.5/tv/ "}, "http://10.0.0.5/tv"},
		{map[string]string{"TIMEVAULT_CLUSTER_URL": "https://fs02.example.test:8443/tv"}, "https://fs02.example.test:8443/tv"},
	}
	for _, c := range cases {
		cfg, err := Load(lookupFrom(c.env))
		if err != nil || cfg.ClusterURL != c.want {
			t.Errorf("%v -> %q, %v; want %q", c.env, cfg.ClusterURL, err, c.want)
		}
		if cfg.Describe().ClusterURL != c.want {
			t.Errorf("%v: Describe says %q", c.env, cfg.Describe().ClusterURL)
		}
	}
	for _, bad := range []string{
		"fs01/tv", "ftp://fs01/tv", "http:///tv", "http://fs01/tv?x=1", "http://fs01/tv#top", "http://user:hunter2@fs01/tv",
		"http://fs01/" + strings.Repeat("x", 260),
	} {
		_, err := Load(lookupFrom(map[string]string{"TIMEVAULT_CLUSTER_URL": bad}))
		if err == nil || !strings.Contains(err.Error(), "TIMEVAULT_CLUSTER_URL") {
			t.Errorf("TIMEVAULT_CLUSTER_URL=%q: error = %v, want a refusal that names the setting", bad, err)
		} else if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("the error repeats a password: %v", err)
		}
	}
	// It is a Site setting, edited on the Site settings page.
	if s, ok := SiteSettingByKey("cluster_url"); !ok || s.Group != GroupAddress || s.Env() != "TIMEVAULT_CLUSTER_URL" {
		t.Errorf("cluster_url as a Site setting = %+v, %v", s, ok)
	}
}
