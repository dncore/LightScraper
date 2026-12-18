package redact

import (
	"errors"
	"strings"
	"testing"
)

func TestURLRedactsCredentialsAndUserInfo(t *testing.T) {
	raw := "https://user:supersecret@api.example.invalid/api2/jeuInfos.php?devid=dev123&devpassword=devsecret&ssid=user&sspassword=userpass&softname=LightScraper&output=json"
	got := URL(raw)
	for _, secret := range []string{"supersecret", "dev123", "devsecret", "userpass", "user:"} {
		if strings.Contains(got, secret) {
			t.Fatalf("redacted URL still contains %q: %s", secret, got)
		}
	}
	if !strings.Contains(got, "softname=LightScraper") || !strings.Contains(got, "output=json") {
		t.Fatalf("non-sensitive query parameters were lost: %s", got)
	}
	if strings.Count(got, "REDACTED") < 5 {
		t.Fatalf("expected redaction markers: %s", got)
	}
}

func TestURLHandlesInvalidInput(t *testing.T) {
	got := URL("http://[::1%zz?devpassword=secret")
	if strings.Contains(got, "secret") {
		t.Fatalf("invalid URL leaked content: %s", got)
	}
}

func TestTextReplacesAllSecretsLongestFirst(t *testing.T) {
	text := "auth failed for devpassword=abcdef with abc and abcdef"
	got := Text(text, "abc", "abcdef", "")
	if strings.Contains(got, "abcdef") || strings.Contains(got, "abc") {
		t.Fatalf("secret leaked: %s", got)
	}
	if !strings.Contains(got, replacement) {
		t.Fatalf("missing marker: %s", got)
	}
	cleaned := Text("abc", "abc", "abcdef")
	if cleaned != replacement {
		t.Fatalf("longest-first replacement failed: %q", cleaned)
	}
}

func TestErrorRedactsUnderlyingText(t *testing.T) {
	if Error(nil) != "" {
		t.Fatal("nil error should produce empty string")
	}
	err := errors.New("request https://host/x?devpassword=verysecret failed")
	if got := Error(err, "verysecret"); strings.Contains(got, "verysecret") {
		t.Fatalf("secret leaked: %s", got)
	}
}
