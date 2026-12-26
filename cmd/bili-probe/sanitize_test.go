package main

import (
	"bytes"
	"testing"
)

func TestRecordingKeepsContractShapeNotFreeTextOrDynamicKeys(t *testing.T) {
	raw := []byte(`{"code":0,"data":{"list":[{
		"fid":987654321,"fav_time":1770000000,"add_at":1770000000,
		"dynamic":"PRIVATE_POST","intro":"PRIVATE_INTRO","tag":"PRIVATE_TAG",
		"uri":"bilibili://video/987654321","text":"PRIVATE_LABEL",
		"content":{"message":"PRIVATE_COMMENT","emote":{"PRIVATE_KEY":{"id":987654321}}},
		"author_mid":"987654321","bv_id":"BV1personal0","aid":"987654321",
		"new_field":"PRIVATE_NEW","sid":"short","v_voucher":"secret",
		"replies":null,"has_more":true
	}]}}`)
	clean, err := sanitizeJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifySanitized(clean, nil); err != nil {
		t.Fatal(err)
	}
	for _, unsafe := range []string{"PRIVATE", "987654321", "1770000000", "bilibili:", "BV1personal0", "short", "secret"} {
		if bytes.Contains(clean, []byte(unsafe)) {
			t.Errorf("recording retained %q", unsafe)
		}
	}
	for _, shape := range []string{`"list":[{`, `"content":{"message":"REDACTED"`, `"author_mid":"0"`, `"aid":"1"`, `"replies":null`, `"has_more":false`} {
		if !bytes.Contains(clean, []byte(shape)) {
			t.Errorf("missing shape %s", shape)
		}
	}
}

func TestRecordingBoundsSamplesAndKeepsOnlyEnvelopeStatus(t *testing.T) {
	clean, err := sanitizeJSON([]byte(`{"code":-352,"data":{"items":[{"code":12345},null,2.5,4]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if string(clean) != `{"code":-352,"data":{"items":[{"code":0},null,0.0]}}` {
		t.Fatalf("unexpected contract shape: %s", clean)
	}
	if err := verifySanitized(clean, nil); err != nil {
		t.Fatal(err)
	}
}

func TestRecordingScrubsRelationsAndCommentMetadata(t *testing.T) {
	raw := []byte(`{"data":{"like":true,"favorite":true,"coin":2,
		"page":{"num":12,"size":20,"acount":123,"count":45},
		"replies":[{"rpid":123456789,"root":234567890,"parent":345678901,
			"ctime":1700000000,"rcount":42,"like":22,"action":1,"content":{"message":"PRIVATE"}}]}}`)
	clean, err := sanitizeJSON(raw)
	if err != nil || verifySanitized(clean, nil) != nil {
		t.Fatal("unsafe comment recording")
	}
	const want = `{"data":{"coin":0,"favorite":false,"like":false,"page":{"acount":0,"count":0,"num":0,"size":0},"replies":[{"action":0,"content":{"message":"REDACTED"},"ctime":0,"like":0,"parent":0,"rcount":0,"root":0,"rpid":0}]}}`
	if string(clean) != want {
		t.Fatal("unexpected relation or comment shape")
	}
}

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
	sanitized, err := sanitizeJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifySanitized(sanitized, nil); err != nil {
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
	if _, err := sanitizeJSON([]byte(`{} {}`)); err == nil {
		t.Fatal("trailing JSON accepted")
	}
	if err := verifySanitized([]byte(`{"message":"PRIVATE_VALUE"}`), []string{"PRIVATE_VALUE"}); err == nil {
		t.Fatal("safety scanner accepted an observed secret")
	}
	for _, leak := range []string{
		`{"content":{"PRIVATE_KEY":null}}`, `{"data":{"code":12345}}`,
		`{"data":{"id":123456789}}`, `{"title":"unrecognized"}`, `{"message":"\u0031.2.3.4"}`,
	} {
		if err := verifySanitized([]byte(leak), nil); err == nil {
			t.Error("safety scanner accepted unsanitized output")
		}
	}
}

func TestPersonalLibraryFixtureScrubsHistoryAndFolderIdentifiers(t *testing.T) {
	raw := []byte(`{"data":{"list":[{"id":918273645,"bvid":"BV1personal001","title":"PRIVATE_FOLDER_TITLE","author_name":"PRIVATE_AUTHOR","view_at":1770000000,"progress":12345}],"cursor":{"max":918273645,"view_at":1770000000}}}`)
	clean, err := sanitizeJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifySanitized(clean, nil); err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"918273645", "BV1personal001", "PRIVATE_FOLDER_TITLE", "PRIVATE_AUTHOR", "1770000000", "12345"} {
		if bytes.Contains(clean, []byte(secret)) {
			t.Errorf("personal fixture retained %q: %s", secret, clean)
		}
	}
}

func TestSanitizeProtocolRelativeImageURL(t *testing.T) {
	raw := []byte(`{"pic":"//i0.hdslb.com/bfs/archive/Example_1-A.jpg"}`)
	clean, err := sanitizeJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifySanitized(clean, nil); err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"i0.hdslb.com", "Example_1-A.jpg"} {
		if bytes.Contains(clean, []byte(secret)) {
			t.Fatalf("protocol-relative URL leaked %q: %s", secret, clean)
		}
	}
	if !bytes.Contains(clean, []byte("https://example.invalid/redacted")) {
		t.Fatalf("safe URL placeholder missing: %s", clean)
	}
	if err := verifySanitized([]byte(`{"pic":"//i0.hdslb.com/bfs/archive/leak.jpg"}`), nil); err == nil {
		t.Fatal("safety verifier accepted an unsanitized protocol-relative URL")
	}
}

func TestSanitizeInlineTokenDoesNotRejectItsRedactedOutput(t *testing.T) {
	raw := []byte(`{"note":"token=PRIVATE_INLINE_TOKEN"}`)
	clean, err := sanitizeJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifySanitized(clean, nil); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(clean, []byte("PRIVATE_INLINE_TOKEN")) || bytes.Contains(clean, []byte("token=")) {
		t.Fatalf("inline token was not safely redacted: %s", clean)
	}
}

func TestSanitizeVisitorAndChallengeFields(t *testing.T) {
	raw := []byte(`{"data":{"b_3":"PRIVATE_B3_VALUE","b_4":"PRIVATE_B4_VALUE","b_nut":"PRIVATE_BNUT_VALUE","v_voucher":"PRIVATE_VOUCHER_VALUE"}}`)
	clean, err := sanitizeJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifySanitized(clean, nil); err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"PRIVATE_B3_VALUE", "PRIVATE_B4_VALUE", "PRIVATE_BNUT_VALUE", "PRIVATE_VOUCHER_VALUE"} {
		if bytes.Contains(clean, []byte(secret)) {
			t.Errorf("sanitized payload retains %q: %s", secret, clean)
		}
	}
	for _, field := range []string{`"b_3":"REDACTED"`, `"b_4":"REDACTED"`, `"b_nut":"REDACTED"`, `"v_voucher":"REDACTED"`} {
		if !bytes.Contains(clean, []byte(field)) {
			t.Errorf("sanitized payload lost field %s: %s", field, clean)
		}
	}
}
