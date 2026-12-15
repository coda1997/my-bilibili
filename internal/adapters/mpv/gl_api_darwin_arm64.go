package mpv

import (
	"unsafe"

	"github.com/ebitengine/purego"
)

// The render worker owns each framework handle. Missing framework or symbol
// support leaves the existing mpv software renderer available.
type glAPI struct {
	gl, cf, io, dlsym uintptr
	chooseFormat      func(*uint32, *uintptr, *int32) int32
	createContext     func(uintptr, uintptr, *uintptr) int32
	releaseFormat     func(uintptr)
	setCurrent        func(uintptr) int32
	releaseContext    func(uintptr)
	bindSurface       func(uintptr, uint32, uint32, int32, int32, uint32, uint32, uintptr, uint32) int32

	genTextures, deleteTextures         func(int32, *uint32)
	genFramebuffers, deleteFramebuffers func(int32, *uint32)
	bindTexture, bindFramebuffer        func(uint32, uint32)
	texParameter                        func(uint32, uint32, int32)
	attach                              func(uint32, uint32, uint32, uint32, int32)
	status                              func(uint32) uint32
	finish                              func()
	getError                            func() uint32

	keys                         [4]uintptr
	keyCallbacks, valueCallbacks uintptr
	number                       func(uintptr, int64, *int32) uintptr
	dictionary                   func(uintptr, *uintptr, *uintptr, int64, uintptr, uintptr) uintptr
	retain                       func(uintptr) uintptr
	release                      func(uintptr)
	createSurface                func(uintptr) uintptr
	inUse                        func(uintptr) uint8
}

func (g *glAPI) load() bool {
	for _, framework := range []struct {
		name   string
		handle *uintptr
	}{{"OpenGL", &g.gl}, {"CoreFoundation", &g.cf}, {"IOSurface", &g.io}} {
		path := "/System/Library/Frameworks/" + framework.name + ".framework/" + framework.name
		handle, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			return false
		}
		*framework.handle = handle
	}
	for _, binding := range []struct {
		library uintptr
		name    string
		fn      any
	}{
		{g.gl, "CGLChoosePixelFormat", &g.chooseFormat}, {g.gl, "CGLReleasePixelFormat", &g.releaseFormat},
		{g.gl, "CGLCreateContext", &g.createContext}, {g.gl, "CGLReleaseContext", &g.releaseContext},
		{g.gl, "CGLSetCurrentContext", &g.setCurrent}, {g.gl, "CGLTexImageIOSurface2D", &g.bindSurface},
		{g.gl, "glGenTextures", &g.genTextures}, {g.gl, "glDeleteTextures", &g.deleteTextures},
		{g.gl, "glBindTexture", &g.bindTexture}, {g.gl, "glTexParameteri", &g.texParameter},
		{g.gl, "glGenFramebuffers", &g.genFramebuffers}, {g.gl, "glDeleteFramebuffers", &g.deleteFramebuffers},
		{g.gl, "glBindFramebuffer", &g.bindFramebuffer}, {g.gl, "glFramebufferTexture2D", &g.attach},
		{g.gl, "glCheckFramebufferStatus", &g.status}, {g.gl, "glFinish", &g.finish}, {g.gl, "glGetError", &g.getError},
		{g.cf, "CFNumberCreate", &g.number}, {g.cf, "CFDictionaryCreate", &g.dictionary},
		{g.cf, "CFRetain", &g.retain}, {g.cf, "CFRelease", &g.release},
		{g.io, "IOSurfaceCreate", &g.createSurface}, {g.io, "IOSurfaceIsInUse", &g.inUse},
	} {
		symbol, err := purego.Dlsym(binding.library, binding.name)
		if err != nil {
			return false
		}
		purego.RegisterFunc(binding.fn, symbol)
	}
	for i, key := range [...]string{"kIOSurfaceWidth", "kIOSurfaceHeight", "kIOSurfaceBytesPerElement", "kIOSurfacePixelFormat"} {
		address, err := purego.Dlsym(g.io, key)
		if err != nil {
			return false
		}
		// Each symbol is the address of a CFStringRef constant.
		g.keys[i] = **(**uintptr)(unsafe.Pointer(&address))
	}
	g.keyCallbacks, _ = purego.Dlsym(g.cf, "kCFTypeDictionaryKeyCallBacks")
	g.valueCallbacks, _ = purego.Dlsym(g.cf, "kCFTypeDictionaryValueCallBacks")
	g.dlsym, _ = purego.Dlsym(purego.RTLD_DEFAULT, "dlsym")
	return g.keyCallbacks != 0 && g.valueCallbacks != 0 && g.dlsym != 0
}

func (g *glAPI) newSurface(width, height int32) uintptr {
	// A single plane of 32-bit BGRA, shared by CGL and MyGo's Metal renderer.
	data := [...]int32{width, height, 4, 0x42475241}
	var values [4]uintptr
	for i := range data {
		values[i] = g.number(0, 3, &data[i]) // kCFNumberSInt32Type
		if values[i] == 0 {
			return 0
		}
		defer g.release(values[i])
	}
	properties := g.dictionary(0, &g.keys[0], &values[0], 4, g.keyCallbacks, g.valueCallbacks)
	if properties == 0 {
		return 0
	}
	defer g.release(properties)
	return g.createSurface(properties)
}

func (g *glAPI) unload() {
	for _, handle := range []uintptr{g.io, g.cf, g.gl} {
		if handle != 0 {
			_ = purego.Dlclose(handle)
		}
	}
}
