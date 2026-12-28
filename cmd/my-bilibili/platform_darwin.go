package main

import (
	"math"
	"sync"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"my-bilibili/internal/playback"
)

// AXShowBordersEnabled arrived in macOS 26.1. Resolve it once, keeping
// the system framework loaded for the lifetime of the function pointer.
var loadShowBorders = sync.OnceValue(func() func() bool {
	unavailable := func() bool { return false }
	handle, err := purego.Dlopen("/System/Library/Frameworks/Accessibility.framework/Accessibility", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err != nil {
		return unavailable
	}
	symbol, err := purego.Dlsym(handle, "AXShowBordersEnabled")
	if err != nil {
		_ = purego.Dlclose(handle)
		return unavailable
	}
	var read func() bool
	purego.RegisterFunc(&read, symbol)
	return read
})

func showBorders() bool { return loadShowBorders()() }

func doubleClickInterval() (time.Duration, error) {
	seconds := objc.Send[float64](objc.ID(objc.GetClass("NSEvent")), objc.RegisterName("doubleClickInterval"))
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds <= 0 || seconds > 5 {
		return 0, playback.Media
	}
	return time.Duration(seconds * float64(time.Second)), nil
}

// NSColor.controlAccentColor resolves to blue even when the user has chosen
// multicolor. In that case each app supplies its own accent.
func useBrandAccent() bool {
	defaults := objc.Send[objc.ID](objc.ID(objc.GetClass("NSUserDefaults")), objc.RegisterName("standardUserDefaults"))
	key := objc.Send[objc.ID](objc.ID(objc.GetClass("NSString")), objc.RegisterName("stringWithUTF8String:"), "AppleAccentColor")
	return objc.Send[objc.ID](defaults, objc.RegisterName("objectForKey:"), key) == 0
}
