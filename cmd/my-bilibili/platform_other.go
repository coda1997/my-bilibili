//go:build !darwin

package main

import (
	"time"

	"my-bilibili/internal/playback"
)

func doubleClickInterval() (time.Duration, error) { return 0, playback.Unsupported }

func showBorders() bool { return false }

func useBrandAccent() bool { return false }
