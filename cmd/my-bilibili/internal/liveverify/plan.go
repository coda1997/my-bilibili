package liveverify

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"my-bilibili/internal/catalog"
)

const verificationPlanLimit = 4096
const verificationExecutableLimit = 512 << 20
const verificationProcessLimit = 240 * time.Second

type verificationPlan struct {
	Version        int    `json:"version"`
	RunID          string `json:"run_id"`
	Query          string `json:"query"`
	VideoID        string `json:"video_id"`
	SelectedResult int    `json:"selected_result"`
	PartPage       int    `json:"part_page"`
	QualityIndex   int    `json:"quality_index"`
	Launch         int    `json:"launch"`
}

func (verificationPlan) Format(s fmt.State, _ rune) {
	_, _ = io.WriteString(s, "[private verification plan]")
}

// The private plan is flat and fixed. This decoder rejects missing,
// duplicate, unknown, null and case-aliased fields before typed conversion.
func decodeVerification(data []byte, target any) error {
	if len(data) == 0 || len(data) > verificationPlanLimit || !utf8.Valid(data) {
		return catalog.Invalid
	}
	typ := reflect.TypeOf(target).Elem()
	fields := make(map[string]bool, typ.NumField())
	for i := 0; i < typ.NumField(); i++ {
		fields[typ.Field(i).Tag.Get("json")] = true
	}
	d := json.NewDecoder(bytes.NewReader(data))
	if token, err := d.Token(); err != nil || token != json.Delim('{') {
		return catalog.Invalid
	}
	for d.More() {
		token, err := d.Token()
		key, ok := token.(string)
		if err != nil || !ok || !fields[key] {
			return catalog.Invalid
		}
		delete(fields, key)
		var value json.RawMessage
		if d.Decode(&value) != nil || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return catalog.Invalid
		}
	}
	if token, err := d.Token(); err != nil || token != json.Delim('}') || len(fields) != 0 {
		return catalog.Invalid
	}
	if _, err := d.Token(); err != io.EOF || json.Unmarshal(data, target) != nil {
		return catalog.Invalid
	}
	return nil
}

func verificationHex(value string, length int) bool {
	if len(value) != length {
		return false
	}
	for _, c := range []byte(value) {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func verificationBV(id string) bool {
	entry, err := catalog.ParseEntry(id)
	return err == nil && entry.Kind == catalog.BVEntry && entry.ID == id && entry.Page == 0
}

func verificationRef(ref catalog.PartRef) bool {
	if !verificationBV(string(ref.Video)) || len(ref.Part) == 0 || len(ref.Part) > 19 {
		return false
	}
	n, err := strconv.ParseInt(string(ref.Part), 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == string(ref.Part)
}

func parseVerificationPlan(data []byte) (verificationPlan, error) {
	var p verificationPlan
	if decodeVerification(data, &p) != nil || p.Version != 1 || !verificationHex(p.RunID, 32) || p.Launch != 1 || p.PartPage < 0 || p.PartPage > 1000 || p.QualityIndex < 0 || p.QualityIndex > 16 || p.SelectedResult < 0 || p.SelectedResult > 1000 {
		return verificationPlan{}, catalog.Invalid
	}
	query, err := catalog.ValidateQuery(p.Query)
	if err != nil || query != p.Query || (p.VideoID == "") == (p.SelectedResult == 0) || p.VideoID != "" && !verificationBV(p.VideoID) {
		return verificationPlan{}, catalog.Invalid
	}
	return p, nil
}

func verificationPath(path string) bool {
	return path != "" && len(path) <= 4096 && filepath.IsAbs(path) && filepath.Clean(path) == path && utf8.ValidString(path) && !strings.ContainsFunc(path, unicode.IsControl)
}

func ValidateOption(planPath string, fixture, e2e bool) error {
	if planPath == "" {
		return nil
	}
	if fixture || e2e || !verificationPath(planPath) {
		return catalog.Invalid
	}
	return nil
}

// Setup owns all file access before normal native startup. UI Tick only uses
// the copied plan and memory-only wrappers. Finish receives ownership after
// Report and runs on the composition's final-join worker.
type Run struct {
	plan                    verificationPlan
	directory, runDirectory string
	budget                  *verificationBudget
	coverIDs                []string
	started                 time.Time
	now                     func() time.Time
	finished                bool
}

func (Run) Format(s fmt.State, _ rune) {
	_, _ = io.WriteString(s, "[private verification run]")
}
func (Run) MarshalJSON() ([]byte, error) { return []byte("null"), nil }

func Prepare(planPath string) (*Run, error) {
	return prepareVerification(planPath, "", "")
}

func prepareVerification(planPath, directory, executable string) (*Run, error) {
	started := time.Now()
	if !verificationPath(planPath) {
		return nil, catalog.Invalid
	}
	data, err := verificationRead(planPath, verificationPlanLimit)
	if err != nil {
		return nil, catalog.Invalid
	}
	plan, err := parseVerificationPlan(data)
	if err != nil {
		return nil, err
	}
	if directory == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return nil, catalog.Unavailable
		}
		directory = filepath.Join(base, "my-bilibili")
	}
	if executable == "" {
		executable, err = os.Executable()
		if err != nil {
			return nil, catalog.Invalid
		}
	}
	if !verificationPath(directory) || !verificationPath(executable) {
		return nil, catalog.Invalid
	}
	if err := checkVerificationExecutable(executable); err != nil {
		return nil, catalog.Invalid
	}
	if os.MkdirAll(directory, 0700) != nil {
		return nil, catalog.Unavailable
	}
	directory, err = filepath.EvalSymlinks(directory)
	if err != nil || !verificationDirectory(directory) {
		return nil, catalog.Unavailable
	}
	parent := filepath.Join(directory, "verification")
	if err = os.Mkdir(parent, 0700); err != nil && !os.IsExist(err) || !verificationDirectory(parent) {
		return nil, catalog.Unavailable
	}
	r := &Run{plan: plan, directory: directory, runDirectory: filepath.Join(parent, plan.RunID), started: started, now: time.Now}
	if os.Mkdir(r.runDirectory, 0700) != nil || !verificationDirectory(r.runDirectory) {
		return nil, catalog.Invalid
	}
	r.budget = newVerificationBudget(verificationCounts{}, started.Add(verificationProcessLimit))
	return r, nil
}

func (r *Run) Stop() { r.budget.stop() }
