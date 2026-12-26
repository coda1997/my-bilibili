package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Curated contracts need a small, fixed set of synthetic values so the
// production decoders can follow cursors, select streams and prepare requests.
func TestCuratedContractsContainOnlySyntheticValues(t *testing.T) {
	const dir = "../../internal/adapters/bilibili/fakebili/testdata/contracts"
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) == 0 {
		t.Fatalf("read contract fixtures: %v", err)
	}
	for _, entry := range entries {
		body, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.UseNumber()
		var value any
		if decoder.Decode(&value) != nil || !syntheticContract(value) {
			t.Errorf("unapproved contract content in %s", entry.Name())
			continue
		}
		// Also reject duplicate keys or data after the envelope.
		canonical, err := json.MarshalIndent(value, "", "  ")
		if err != nil || !bytes.Equal(bytes.TrimSpace(body), canonical) {
			t.Errorf("noncanonical contract in %s", entry.Name())
		}
	}
}

func syntheticContract(value any) bool {
	switch v := value.(type) {
	case map[string]any:
		for key, child := range v {
			switch key {
			case "b_3", "b_4", "b_nut", "v_voucher":
				return false
			}
			if !contractField(key) || !syntheticContract(child) {
				return false
			}
		}
	case []any:
		if len(v) > 3 {
			return false
		}
		for _, child := range v {
			if !syntheticContract(child) {
				return false
			}
		}
	case json.Number:
		switch v {
		case "0", "1", "2", "7", "11", "60", "64", "101", "201", "720", "1280",
			"10001", "30280", "1700000000", "9000000000000100":
			return true
		}
		return false
	case string:
		switch v {
		case "REDACTED", "0", "1", "01:00", "202", "1700000000", "BV0000000001", "BV0000000002",
			"DYNAMIC_TYPE_AV", "av", "archive", "video", "video/mp4", "audio/mp4", "avc1.64001f", "mp4a.40.2",
			sanitizedURL, "https://example.invalid/video", "https://example.invalid/audio",
			"https://example.invalid/0123456789abcdef0123456789abcdef.png",
			"https://example.invalid/fedcba9876543210fedcba9876543210.png":
			return true
		}
		return false
	case nil, bool:
	default:
		return false
	}
	return true
}
