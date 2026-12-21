package main

import (
	"sync"
	"time"
)

// One acknowledged dispatch advances domain ownership even without a paint.
// Stop never waits on the UI thread; Done belongs to the final close observer.
type clientPump struct {
	stop, done chan struct{}
	wake       chan struct{}
	once       sync.Once

	// UI thread only.
	idle         bool
	openingTicks int
}

func startClientPump(dispatch func(func()), tick func(), every time.Duration) *clientPump {
	p := &clientPump{stop: make(chan struct{}), done: make(chan struct{}), wake: make(chan struct{}, 1)}
	go func() {
		defer close(p.done)
		timer := time.NewTimer(every)
		defer timer.Stop()
		for {
			select {
			case <-p.stop:
				return
			case <-timer.C:
			case <-p.wake:
			}
			started := time.Now()
			ack := make(chan time.Duration, 1)
			dispatch(func() {
				select {
				case <-p.stop:
					return
				default:
					p.idle = false
					tick()
					ack <- p.nextDelay(started, every)
				}
			})
			select {
			case <-p.stop:
				return
			case delay := <-ack:
				timer.Reset(delay)
			}
		}
	}()
	return p
}

func (p *clientPump) nextDelay(started time.Time, every time.Duration) time.Duration {
	if p.idle {
		p.openingTicks = 0
		return 500 * time.Millisecond
	}
	if p.openingTicks > 0 {
		p.openingTicks--
		every = min(every, time.Second/60)
	}
	return every - time.Since(started)
}

// Wake only interrupts idle waits. Coalesce input while a dispatch is queued.
func (p *clientPump) Wake() {
	if p == nil || !p.idle {
		return
	}
	p.idle = false
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func (p *clientPump) Stop()                 { p.once.Do(func() { close(p.stop) }) }
func (p *clientPump) Done() <-chan struct{} { return p.done }
