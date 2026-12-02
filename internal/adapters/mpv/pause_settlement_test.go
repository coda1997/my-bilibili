package mpv

import (
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"my-bilibili/internal/playback"
)

func TestPauseSettlementRequiresLatestSuccessfulNativeReply(t *testing.T) {
	var nativePause, reads atomic.Int32
	nativePause.Store(1)
	controller, engine, native, sent := seekControllerWithNative(t, func(native *fakeNative) {
		getProperty := native.a.getProperty
		native.a.getProperty = func(core uintptr, name string, format int32, data unsafe.Pointer) int32 {
			if name != "pause" {
				return getProperty(core, name, format, data)
			}
			*(*int32)(data) = nativePause.Load()
			reads.Add(1)
			return 0
		}
	})
	await(t, func() bool { return PauseSettled(engine) })
	if PauseSettled(nil) {
		t.Fatal("unknown engine confirmed pause")
	}
	if err := controller.Command(playback.Command{Kind: playback.Play}); err != nil {
		t.Fatal(err)
	}
	if err := controller.Command(playback.Command{Kind: playback.Pause}); err != nil {
		t.Fatal(err)
	}
	play := receiveQueuedCommand(t, sent, []string{"set", "pause", "no"})
	if PauseSettled(engine) || engine.Snapshot().State != playback.Ready {
		t.Fatal("pre-command snapshot incorrectly settled the queue")
	}
	native.events <- &event{ID: 5, Reply: play.id}
	pause := receiveQueuedCommand(t, sent, []string{"set", "pause", "yes"})
	if PauseSettled(engine) {
		t.Fatal("Play acknowledgment settled an unacknowledged Pause")
	}
	nativePause.Store(0)
	before := reads.Load()
	native.events <- &event{ID: 5, Reply: pause.id}
	await(t, func() bool { return reads.Load() >= before+2 })
	if PauseSettled(engine) {
		t.Fatal("successful reply confirmed pause while native pause was false")
	}
	nativePause.Store(1)
	await(t, func() bool { return PauseSettled(engine) })
	if err := controller.Command(playback.Command{Kind: playback.Pause}); err != nil {
		t.Fatal(err)
	}
	newPause := receiveQueuedCommand(t, sent, []string{"set", "pause", "yes"})
	native.events <- &event{ID: 5, Reply: pause.id}
	duration := float64(610)
	native.events <- &event{}
	native.events <- &event{ID: 22, Reply: 2, Data: unsafe.Pointer(&property{Format: 5, Data: unsafe.Pointer(&duration)})}
	await(t, func() bool { return engine.Snapshot().Duration == 610*time.Second })
	if PauseSettled(engine) {
		t.Fatal("processed stale reply confirmed pause with the current reply held")
	}
	native.events <- &event{ID: 5, Reply: newPause.id, Error: -1}
	await(t, func() bool { return engine.Snapshot().State == playback.Failed })
	if PauseSettled(engine) {
		t.Fatal("failed or stale reply confirmed pause")
	}
}
