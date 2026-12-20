package mpv

import "my-bilibili/internal/playback"

// Retirements is owned by one client on its UI thread. Only the native
// control worker waits for render shutdown and destroys the native core.
type Retirements struct {
	native  chan struct{}
	pending []*engine
}

func (r *Retirements) Retire(plain playback.Engine) {
	e, ok := plain.(*engine)
	if !ok {
		_ = plain.Close()
		return
	}
	e.requestStop()
	r.pending = append(r.pending, e)
}

func (r *Retirements) Busy() bool { return len(r.pending) != 0 }

func (r *Retirements) Owners() []<-chan struct{} {
	owners := make([]<-chan struct{}, 0, len(r.pending))
	for _, e := range r.pending {
		owners = append(owners, e.done)
	}
	return owners
}

func (r *Retirements) Tick() {
	remaining := r.pending[:0]
	for _, e := range r.pending {
		select {
		case <-e.done:
			_ = e.Close() // Release UI buffers only after all producers have left.
		default:
			remaining = append(remaining, e)
		}
	}
	clear(r.pending[len(remaining):])
	r.pending = remaining
}
