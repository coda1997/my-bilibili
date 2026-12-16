package danmakuview

import (
	"slices"
	"time"

	gui "github.com/egoist/mygo/ui"
	"my-bilibili/internal/playback"
)

// One presentation clock for all scrolling comments. A sample is an upper
// bound, including when the stream stalls. Only the UI frame loop advances it.
type danmakuClock struct {
	position time.Duration
	last     time.Time
	interval time.Duration
	rate     float64
	deadline time.Time
}

func (c *danmakuClock) sync(sample playback.Snapshot) {
	// A 24 fps video may advance by one or three frames between polls.
	// Absorb that variation over a second, keeping 100–150 ms of travel
	// when possible so an irregular poll doesn't cause a stop or a sprint.
	const shortest = 2 * playback.PollInterval
	const longest = 3 * playback.PollInterval
	const target = (shortest + longest) / 2
	gap := sample.Position - c.position
	travel := time.Duration(float64(gap) / sample.Rate)
	correction := 1 + (travel - target).Seconds()
	duration := min(longest, max(shortest, time.Duration(float64(travel)/correction)))
	c.rate = float64(gap) / float64(duration)
	c.deadline = c.last.Add(longest)
}

func (c *danmakuClock) advance(now time.Time, limit time.Duration) time.Duration {
	elapsed := now.Sub(c.last)
	if !now.Before(c.deadline) {
		c.position = limit
	} else if elapsed > 0 {
		// Smooth small callback jitter without assuming a display refresh rate.
		if c.interval == 0 {
			c.interval = elapsed
		} else if elapsed > 2*c.interval {
			c.interval = 0
		} else {
			c.interval += (elapsed - c.interval) / 5
			elapsed = c.interval
		}
		c.position += min(limit-c.position, time.Duration(float64(elapsed)*c.rate))
	}
	c.last = now
	return c.position
}

func (m *overlayMount) update(sample playback.Snapshot, next preparedFrame, before, after State) {
	old, outgoing := m.sample, m.frame
	m.sample, m.frame = sample, next
	step := sample.Position - old.Position
	// Occluded windows can receive samples without any display frames.
	// Bound total lag as well as individual seeks, so only one outgoing
	// generation of layouts can survive a handoff.
	maxLag := time.Duration(float64(4*playback.PollInterval) * max(1, sample.Rate))
	if !next.scrolling && !outgoing.scrolling ||
		old.State != playback.Playing || sample.State != playback.Playing ||
		old.Rate != sample.Rate || sample.Rate <= 0 || old.Generation != sample.Generation ||
		before.Revision != after.Revision || before.Settings != after.Settings ||
		before.Width != after.Width || before.Height != after.Height || step < 0 ||
		step > maxLag || m.motion.Running() && sample.Position-m.clock.position > maxLag {
		m.stopMotion()
		return
	}
	if !m.motion.Running() {
		if step == 0 {
			return
		}
		m.clock = danmakuClock{position: old.Position, last: m.window.Now()}
	}
	if step > 0 {
		m.clock.sync(sample)
		m.motion.Start()
	}
	// The sample can straddle a lane handoff. Keep just the outgoing tail
	// until the shared clock crosses its end, including on repeated samples.
	for _, item := range outgoing.items {
		end := item.at + item.life
		if m.clock.position < end && end <= sample.Position {
			m.frame.items = append(m.frame.items, item)
			m.frame.scrolling = m.frame.scrolling || item.distance != 0
		}
	}
	if len(m.frame.items) == 0 {
		m.stopMotion()
		return
	}
	m.frame.place(m.clock.position)
}

func (m *overlayMount) stopMotion() {
	if m.motion != nil {
		m.motion.Stop()
	}
	m.clock = danmakuClock{}
}

func (m *overlayMount) advance(frame gui.Frame) bool {
	position := m.clock.advance(frame.Now, m.sample.Position)
	m.frame.place(position)
	m.surface.Repaint()
	return position < m.sample.Position
}

func (f *preparedFrame) place(position time.Duration) {
	f.position = position
	f.items = slices.DeleteFunc(f.items, func(item paintItem) bool { return position >= item.at+item.life })
	for i := range f.items {
		item := &f.items[i]
		if item.distance != 0 {
			progress := float64(max(0, position-item.at)) / float64(item.life)
			item.x = float32(item.origin + progress*item.distance)
		}
	}
}
