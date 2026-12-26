package main

import (
	"bytes"
	"testing"
)

func TestSanitizeJSONRedactsCredentialsIdentityURLsAndIPs(t *testing.T) {
	raw := []byte(`{
		"SESSDATA":"PRIVATE_SESSION_VALUE",
		"bili_jct":"PRIVATE_CSRF_VALUE",
		"buvid3":"PRIVATE_BUVID_VALUE",
		"data":{
			"mid":1234567890123,
			"owner_mid":1234567890123,
			"uname":"PRIVATE_NICKNAME_VALUE",
			"face":"https://avatar.example.test/user.png?token=private",
			"bvid":"BV1real000001",
			"cid":987654321,
			"play_url":"https://media.example.test/v.m4s?sign=PRIVATE_SIGN&auth_key=PRIVATE_AUTH&os=private&deadline=999",
			"message":"peer 192.0.2.44 ::1",
			"note":"SESSDATA=PRIVATE_SESSION_VALUE bili_jct=PRIVATE_CSRF_VALUE"
		}
	}`)
	sanitized, banned, err := sanitizeJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifySanitized(sanitized, banned); err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{
		"PRIVATE_SESSION_VALUE", "PRIVATE_CSRF_VALUE", "PRIVATE_BUVID_VALUE",
		"1234567890123", "PRIVATE_NICKNAME_VALUE", "avatar.example.test",
		"BV1real000001", "987654321", "PRIVATE_SIGN", "PRIVATE_AUTH",
		"192.0.2.44", "::1",
	} {
		if bytes.Contains(sanitized, []byte(secret)) {
			t.Errorf("sanitized payload retains %q: %s", secret, sanitized)
		}
	}
	for _, safe := range []string{`"mid":0`, `"bvid":"BV0000000001"`, `"cid":1`, "https://example.invalid/redacted"} {
		if !bytes.Contains(sanitized, []byte(safe)) {
			t.Errorf("sanitized contract lost safe replacement %q: %s", safe, sanitized)
		}
	}
}

func TestSanitizerRejectsTrailingJSONAndSafetyScannerCatchesLeak(t *testing.T) {
	if _, _, err := sanitizeJSON([]byte(`{} {}`)); err == nil {
		t.Fatal("trailing JSON accepted")
	}
	if err := verifySanitized([]byte(`{"message":"PRIVATE_VALUE"}`), []string{"PRIVATE_VALUE"}); err == nil {
		t.Fatal("safety scanner accepted an observed secret")
	}
}

func TestPersonalLibraryFixtureScrubsHistoryAndFolderIdentifiers(t *testing.T) {
	raw := []byte(`{"data":{"list":[{"id":918273645,"bvid":"BV1personal001","title":"PRIVATE_FOLDER_TITLE","author_name":"PRIVATE_AUTHOR","view_at":1770000000,"progress":12345}],"cursor":{"max":918273645,"view_at":1770000000}}}`)
	clean, banned, err := sanitizeJSONForResponse(raw, "/x/web-interface/history/cursor", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifySanitizedForResponse(clean, banned, "/x/web-interface/history/cursor"); err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"918273645", "BV1personal001", "PRIVATE_FOLDER_TITLE", "PRIVATE_AUTHOR", "1770000000", "12345"} {
		if bytes.Contains(clean, []byte(secret)) {
			t.Errorf("personal fixture retained %q: %s", secret, clean)
		}
	}
}
