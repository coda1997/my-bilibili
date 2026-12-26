package main

import (
	"context"
	"errors"
	"time"

	"my-bilibili/internal/playback"
)

func validClientScenario(scene string) bool {
	switch scene {
	case "browse", "search", "playback", "segments", "account-expiry", "account-signout", "close-held":
		return true
	}
	return isRecommendationScene(scene)
}

func clientReady(o clientObserved) bool {
	s := o.Playback
	return (s.State == playback.Ready || s.State == playback.Paused) && s.Duration > 0 && s.Error == playback.NoError &&
		s.Generation > 0 && o.PlaybackPart > 0 && o.PlaybackQuality > 0 &&
		o.VideoTrack && o.AudioTrack && o.PicturePresented &&
		o.Resources.Cores > 0 && o.Resources.Renderers > 0 && o.Resources.Workers > 0 &&
		!o.Minimized && !o.Closed && !o.Closing && !o.Resuming
}

func (c *client) clientText(ctx context.Context, key, value string) error {
	if key != "client-search-text" {
		return errors.New("unknown client text input")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := c.clientControl(ctx, key); err != nil {
		return err
	}
	if err := c.call(ctx, "act", map[string]any{"window": c.window, "key": key, "action": "setValue", "text": value}, nil); err != nil {
		return err
	}
	for {
		nodes, err := c.tree(ctx)
		if err != nil {
			return err
		}
		n, err := uniqueNode(nodes, key)
		if err != nil {
			return err
		}
		if n.Value == value {
			return nil
		}
		if err := wait(ctx, 25*time.Millisecond); err != nil {
			return err
		}
	}
}

// Visible-window automation trees can still describe the previous frame. Reuse
// the strict rendered-node availability parser before a newly mounted control.
func (c *client) clientControl(ctx context.Context, key string) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	for {
		ready, err := c.popupItemReady(ctx, key)
		if err != nil {
			return err
		}
		if ready {
			return nil
		}
		if err := wait(ctx, 25*time.Millisecond); err != nil {
			return err
		}
	}
}

func (c *client) clientAction(ctx context.Context, key string) error {
	switch key {
	case "client-catalog", "client-history", "client-account", "client-recommendations":
		return c.clientTab(ctx, key)
	}
	if err := c.clientControl(ctx, key); err != nil {
		return err
	}
	return c.act(ctx, key)
}

// A tab action retires the player's mounted control identities. Observe the
// selected tab in a rendered frame before using those newly mounted controls.
func (c *client) clientTab(ctx context.Context, key string) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := c.clientControl(ctx, key); err != nil {
		return err
	}
	if err := c.act(ctx, key); err != nil {
		return err
	}
	for {
		nodes, err := c.tree(ctx)
		if err != nil {
			return err
		}
		n, err := uniqueNode(nodes, key)
		if err != nil {
			return err
		}
		// These four navigation controls are native buttons. Their rendered
		// automation nodes use checked to identify the active page.
		for _, state := range n.States {
			if state == "checked" || state == "selected" {
				return nil
			}
		}
		if err := wait(ctx, 25*time.Millisecond); err != nil {
			return err
		}
	}
}

func (c *client) clientPopup(ctx context.Context, menu, item string) error {
	if err := c.clientControl(ctx, menu); err != nil {
		return err
	}
	return c.selectPopup(ctx, menu, item)
}
