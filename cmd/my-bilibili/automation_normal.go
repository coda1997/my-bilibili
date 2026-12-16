//go:build !e2e

package main

import "my-bilibili/internal/app"

const automationBuild = false

func automationSource(source app.Source) (app.Source, func(), error) { return source, func() {}, nil }
func (*application) automationRender()                               {}
func (*application) automationSetup()                                {}
func (*application) automationClosed()                               {}

// Normal builds retain neither fullscreen diagnostic events nor an e2e node.
type fullscreenTelemetry struct{}

func (*application) recordFullscreen(string, *bool) {}
