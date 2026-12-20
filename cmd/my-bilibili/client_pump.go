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
	idle       bool // UI thread only
	once       sync.Once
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
			ack := make(chan bool, 1)
			dispatch(func() {
				select {
				case <-p.stop:
					return
				default:
					p.idle = false
					tick()
					ack <- p.idle
				}
			})
			select {
			case <-p.stop:
				return
			case idle := <-ack:
				if idle {
					timer.Reset(500 * time.Millisecond)
				} else {
					timer.Reset(every - time.Since(started))
				}
			}
		}
	}()
	return p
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
