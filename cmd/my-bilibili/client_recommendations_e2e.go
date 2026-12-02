//go:build e2e

package main

import (
	"context"
	"slices"
	"sync"

	"my-bilibili/internal/catalog"
)

const recommendationBatchCards = 12

// Records source admissions, not clicks. Each scope still owns its own feed.
type recordingRecommendations struct {
	mu      sync.Mutex
	indices []uint64
}

func (r *recordingRecommendations) snapshot() []uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.indices)
}

type recordedRecommendationSource struct {
	recording *recordingRecommendations
	source    catalog.RecommendationSource
}

func (s recordedRecommendationSource) Recommendations(ctx context.Context, index uint64) ([]catalog.Summary, error) {
	s.recording.mu.Lock()
	s.recording.indices = append(s.recording.indices, index)
	s.recording.mu.Unlock()
	return s.source.Recommendations(ctx, index)
}
