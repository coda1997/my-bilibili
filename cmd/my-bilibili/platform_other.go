//go:build !darwin

package main

import (
	"time"

	"my-bilibili/internal/playback"
)

func doubleClickInterval() (time.Duration, error) { return 0, playback.Unsupported }

func useBrandAccent() bool { return false }
