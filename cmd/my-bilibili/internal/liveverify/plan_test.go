package liveverify

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"my-bilibili/internal/catalog"
)

const verifyTestVideo = "BV0000000001"
const verifyTestPrivate = "PRIVATE_SYNTHETIC_VERIFICATION"

func verifyTestPlan(launch int) map[string]any {
	return map[string]any{"version": 1, "run_id": strings.Repeat("a", 32), "query": "synthetic query", "video_id": verifyTestVideo, "selected_result": 0, "part_page": 0, "quality_index": 0, "launch": launch}
}
func verifyTestJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal("synthetic encoding failed")
	}
	return data
}
func verifyTestSafe(t *testing.T, err error) {
	t.Helper()
	if err == nil || strings.Contains(err.Error(), verifyTestPrivate) {
		t.Fatal("expected safe failure missing or private text exposed")
	}
}

type verifyTestFiles struct{ directory, planPath, executable string }

func verifyTestPaths(t *testing.T) verifyTestFiles {
	t.Helper()
	root := t.TempDir()
	if os.Chmod(root, 0700) != nil {
		t.Fatal("private test root failed")
	}
	f := verifyTestFiles{directory: filepath.Join(root, "application"), planPath: filepath.Join(root, "plan.json"), executable: filepath.Join(root, "normal-app")}
	if os.Mkdir(f.directory, 0700) != nil || os.WriteFile(f.executable, []byte("original synthetic executable"), 0700) != nil {
		t.Fatal("synthetic paths failed")
	}
	f.writePlan(t, verifyTestPlan(1))
	return f
}
func (f verifyTestFiles) writePlan(t *testing.T, p map[string]any) {
	t.Helper()
	if os.WriteFile(f.planPath, verifyTestJSON(t, p), 0600) != nil {
		t.Fatal("synthetic plan write failed")
	}
}
func (f verifyTestFiles) prepare(t *testing.T) *Run {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("successful on-disk verification requires POSIX private file modes")
	}
	r, err := prepareVerification(f.planPath, f.directory, f.executable)
	if err != nil {
		t.Fatal("synthetic verification preparation failed")
	}
	t.Cleanup(r.Stop)
	return r
}
func verifyTestRun(t *testing.T) (*Run, verifyTestFiles) {
	t.Helper()
	f := verifyTestPaths(t)
	return f.prepare(t), f
}
func TestVerificationPlanExactFieldsSelectorsAndBounds(t *testing.T) {
	p := verifyTestPlan(1)
	data := verifyTestJSON(t, p)
	got, err := parseVerificationPlan(data)
	if err != nil || got.VideoID != verifyTestVideo || got.Launch != 1 {
		t.Fatal("valid explicit plan rejected")
	}
	selected := verifyTestPlan(1)
	selected["video_id"], selected["selected_result"] = "", 1
	if _, err := parseVerificationPlan(verifyTestJSON(t, selected)); err != nil {
		t.Fatal("valid returned-result plan rejected")
	}
	for name := range p {
		for _, kind := range []string{"missing", "null", "case", "type", "duplicate"} {
			bad := verifyTestPlan(1)
			switch kind {
			case "missing":
				delete(bad, name)
			case "null":
				bad[name] = nil
			case "case":
				bad[strings.ToUpper(name)] = bad[name]
				delete(bad, name)
			case "type":
				bad[name] = map[string]any{"data": verifyTestPrivate}
			}
			raw := verifyTestJSON(t, bad)
			if kind == "duplicate" {
				raw = append(append([]byte(nil), raw[:len(raw)-1]...), []byte(",\""+name+"\":"+string(verifyTestJSON(t, bad[name]))+"}")...)
			}
			if value, err := parseVerificationPlan(raw); err == nil || value != (verificationPlan{}) {
				t.Fatal("inexact plan schema accepted")
			} else {
				verifyTestSafe(t, err)
			}
		}
	}
	for _, change := range []struct {
		name  string
		value any
	}{
		{"version", 0}, {"version", 1.5}, {"launch", 0}, {"launch", 3}, {"run_id", strings.Repeat("a", 31)}, {"run_id", strings.Repeat("A", 32)}, {"run_id", strings.Repeat("/", 32)},
		{"query", ""}, {"query", " padded "}, {"query", "bad\nquery"}, {"query", strings.Repeat("a", 129)},
		{"video_id", "av1"}, {"video_id", "https://www.bilibili.com/video/" + verifyTestVideo}, {"video_id", ""}, {"selected_result", 1}, {"selected_result", -1}, {"selected_result", 1001}, {"part_page", -1}, {"part_page", 1001}, {"quality_index", -1}, {"quality_index", 17}, {"endpoint", verifyTestPrivate}, {"cookie", verifyTestPrivate},
	} {
		bad := verifyTestPlan(1)
		bad[change.name] = change.value
		if _, err := parseVerificationPlan(verifyTestJSON(t, bad)); err == nil {
			t.Fatal("invalid plan selector/bound accepted")
		}
	}
	oversized := append(append([]byte(nil), data...), bytes.Repeat([]byte{' '}, 4097-len(data))...)
	for _, raw := range [][]byte{append([]byte{0xff}, data...), append(append([]byte(nil), data...), data...), bytes.Repeat([]byte{' '}, 4097), oversized} {
		if _, err := parseVerificationPlan(raw); err == nil {
			t.Fatal("raw plan bound/structure bypass")
		}
	}
	maximum := append(append([]byte(nil), data...), bytes.Repeat([]byte{' '}, 4096-len(data))...)
	if _, err := parseVerificationPlan(maximum); err != nil {
		t.Fatal("exact raw plan bound rejected")
	}
}

func TestVerificationOptionIsExplicitAbsoluteAndBuildIsolated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plan.json")
	if ValidateOption("", true, true) != nil || ValidateOption(path, false, false) != nil {
		t.Fatal("normal optional flag validation failed")
	}
	for _, value := range []struct {
		path         string
		fixture, e2e bool
	}{{path, true, false}, {path, false, true}, {"relative.json", false, false}, {path + "\n", false, false}, {"/tmp/../plan", false, false}, {"/" + strings.Repeat("a", 4096), false, false}} {
		if ValidateOption(value.path, value.fixture, value.e2e) != catalog.Invalid {
			t.Fatal("verification escaped explicit build/path boundary")
		}
	}
}

func TestVerificationSetupRefusesNonPrivateDirectoryBeforeAdmission(t *testing.T) {
	f := verifyTestPaths(t)
	if err := os.Chmod(f.directory, 0755); err != nil {
		t.Fatal(err)
	}
	if run, err := prepareVerification(f.planPath, f.directory, f.executable); run != nil || err != catalog.Unavailable {
		t.Fatalf("unprotected directory: run admitted=%v, error=%v", run != nil, err)
	}
	if _, err := os.Lstat(filepath.Join(f.directory, "verification")); !os.IsNotExist(err) {
		t.Fatal("unprotected directory received verification state")
	}
}

func TestVerificationSetupOwnsFreshRunWithoutReadingHistory(t *testing.T) {
	r, f := verifyTestRun(t)
	canonical, err := filepath.EvalSymlinks(f.directory)
	if err != nil || r.plan.Launch != 1 || r.directory != canonical || !verificationDirectory(r.runDirectory) || r.budget.snapshot().verificationCounts != (verificationCounts{}) {
		t.Fatal("fresh plan setup lost identity or budgets")
	}
	if _, err := os.Stat(filepath.Join(f.directory, "history.json")); !os.IsNotExist(err) {
		t.Fatal("setup created local history")
	}
	if duplicate, err := prepareVerification(f.planPath, f.directory, f.executable); err == nil || duplicate != nil {
		t.Fatal("run ID reused after first admission")
	}
	if !strings.Contains(fmt.Sprintf("%+v", r), "private verification run") || strings.Contains(fmt.Sprintf("%#v", r.plan), "synthetic query") {
		t.Fatal("private setup fields formatted")
	}
	encoded, _ := json.Marshal(r)
	if string(encoded) != "null" {
		t.Fatal("private run serialized")
	}
}

func TestVerificationSetupRejectsUnownedChangedAndOversizedFiles(t *testing.T) {
	for _, kind := range []string{"plan-symlink", "plan-large", "executable-symlink", "second-launch"} {
		t.Run(kind, func(t *testing.T) {
			f := verifyTestPaths(t)
			switch kind {
			case "second-launch":
				f.writePlan(t, verifyTestPlan(2))
			case "plan-symlink":
				target := f.planPath + "-target"
				if os.Rename(f.planPath, target) != nil || os.Symlink(target, f.planPath) != nil {
					t.Fatal("test symlink failed")
				}
			case "plan-large":
				if os.WriteFile(f.planPath, bytes.Repeat([]byte{' '}, 4097), 0600) != nil {
					t.Fatal("test bound file failed")
				}
			case "executable-symlink":
				target := f.executable + "-target"
				if os.Rename(f.executable, target) != nil || os.Symlink(target, f.executable) != nil {
					t.Fatal("test executable alias failed")
				}
			}
			if run, err := prepareVerification(f.planPath, f.directory, f.executable); err != catalog.Invalid || run != nil {
				t.Fatalf("unowned/changed/oversized setup: run admitted=%v, error=%v", run != nil, err)
			} else {
				verifyTestSafe(t, err)
			}
		})
	}
}
