package liveverify

import (
	"bytes"
	"encoding/json"
	"io"

	"my-bilibili/internal/account"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/playback"
	"my-bilibili/internal/previewbundle"
)

func verificationResultError(code string) error {
	if code == "" {
		return nil
	}
	for _, candidate := range []error{catalog.Code(code), account.Code(code), playback.ErrorCode(code)} {
		if verificationError(candidate) == code {
			return candidate
		}
	}
	return catalog.Unavailable
}

// Finish runs after Report transfers UI ownership and the app joins its workers.
func (r *Run) Finish(report Report, out io.Writer) error {
	if r.finished {
		return catalog.Closed
	}
	r.finished = true
	r.Stop()

	if out == nil || len(report.receipts) == 0 || len(report.receipts) > 16 || report.receipts[len(report.receipts)-1].Event != "closed" {
		return catalog.Invalid
	}
	code := report.failure
	fail := func(next string) {
		if code == "" {
			code = next
		}
	}
	if !report.complete || !report.closed {
		fail(string(catalog.Unavailable))
	}
	if !r.now().Before(r.started.Add(verificationProcessLimit)) {
		fail(string(catalog.Timeout))
	}
	budget := r.budget.snapshot()
	if budget.Error != catalog.None {
		fail(string(budget.Error))
	}
	if budget.APIActive != 0 || budget.CoverActive != 0 {
		fail(string(catalog.Unavailable))
	}
	last := &report.receipts[len(report.receipts)-1]
	last.APIRequests, last.BootstrapRequests, last.CoverRequests, last.MediaOpens = budget.APIRequests, budget.BootstrapRequests, budget.CoverRequests, budget.MediaOpens
	if code != "" {
		last.Result, last.Error = "fail", code
	}
	var stream bytes.Buffer
	encoder := json.NewEncoder(&stream)
	for _, receipt := range report.receipts {
		if encoder.Encode(receipt) != nil {
			return catalog.InvalidResponse
		}
	}
	if _, err := previewbundle.ParseLiveReceipts(stream.Bytes()); err != nil {
		return catalog.InvalidResponse
	}
	n, err := out.Write(stream.Bytes())
	if err != nil || n != stream.Len() {
		return catalog.Unavailable
	}
	return verificationResultError(code)
}
