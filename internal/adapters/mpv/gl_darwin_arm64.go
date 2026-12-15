package mpv

import (
	"image"
	"runtime"
	"unsafe"

	"github.com/egoist/mygo/native"
)

const (
	glTextureRectangle = 0x84f5
	glFramebuffer      = 0x8d40
	glColorAttachment0 = 0x8ce0
	glFramebufferOK    = 0x8cd5
	glRGBA8            = 0x8058
	glBGRA             = 0x80e1
	glUint8888Rev      = 0x8367
)

type glTarget struct {
	size         image.Point
	surface      uintptr
	texture, fbo uint32
}

type glRenderer struct {
	glAPI
	context uintptr
	// MyGo can hold a pending surface, a displayed one and three previous
	// ones for Metal frames in flight. Allocate the spare only on demand.
	pool [6]glTarget
}

func (a *nativeAPI) openGL(core uintptr) *renderContext {
	g := &glRenderer{}
	if !g.load() || !g.makeCurrent() || !g.allocate(&g.pool[0], image.Pt(width, height)) {
		g.close()
		return nil
	}
	// dlsym has the ABI of mpv_opengl_init_params.get_proc_address. The
	// framework handle remains valid until after mpv_render_context_free.
	api := append([]byte("opengl"), 0)
	init := [2]uintptr{g.dlsym, g.gl}
	params := []renderParam{
		{Kind: 1, Data: unsafe.Pointer(&api[0])},
		{Kind: 2, Data: unsafe.Pointer(&init)}, {},
	}
	var handle uintptr
	result := a.renderCreate(&handle, core, unsafe.Pointer(&params[0]))
	runtime.KeepAlive(params)
	if result < 0 || handle == 0 {
		g.close()
		return nil
	}
	texture := native.NewTexture()
	return &renderContext{
		handle:  handle,
		texture: texture,
		draw: func(size image.Point) frameResult {
			return g.draw(a, handle, texture, size)
		},
		free: func() {
			a.renderFree(handle)
			g.close()
		},
	}
}

func (g *glRenderer) makeCurrent() bool {
	// kCGLPFAOpenGLProfile, GL4 core, accelerated, no software recovery.
	attributes := [...]uint32{99, 0x4100, 73, 72, 0}
	var format uintptr
	var count int32
	if g.chooseFormat(&attributes[0], &format, &count) != 0 || format == 0 {
		return false
	}
	defer g.releaseFormat(format)
	return g.createContext(format, 0, &g.context) == 0 && g.context != 0 && g.setCurrent(g.context) == 0
}

func (g *glRenderer) draw(a *nativeAPI, handle uintptr, texture *native.Texture, size image.Point) frameResult {
	for i := range g.pool {
		target := &g.pool[i]
		if target.surface != 0 && g.inUse(target.surface) != 0 {
			continue
		}
		if target.size != size {
			g.releaseTarget(target)
			if !g.allocate(target, size) {
				return frameFailed
			}
		}
		// mpv_opengl_fbo and MPV_RENDER_PARAM_BLOCK_FOR_TARGET_TIME.
		fbo := [4]int32{int32(target.fbo), int32(size.X), int32(size.Y), glRGBA8}
		block := int32(0)
		params := []renderParam{
			{Kind: 3, Data: unsafe.Pointer(&fbo)},
			{Kind: 12, Data: unsafe.Pointer(&block)}, {},
		}
		result := a.render(handle, unsafe.Pointer(&params[0]))
		runtime.KeepAlive(params)
		if result < 0 {
			return frameFailed
		}
		// OpenGL and Metal have independent command queues. Finish writing
		// on this worker before giving MyGo its own retained reference.
		g.finish()
		if g.getError() != 0 {
			return frameFailed
		}
		texture.Present(g.retain(target.surface))
		return frameReady
	}
	return frameBusy
}

func (g *glRenderer) allocate(target *glTarget, size image.Point) bool {
	w, h := int32(size.X), int32(size.Y)
	target.surface = g.newSurface(w, h)
	if target.surface == 0 {
		return false
	}
	g.genTextures(1, &target.texture)
	g.bindTexture(glTextureRectangle, target.texture)
	defer g.bindTexture(glTextureRectangle, 0)
	// Set linear minification and magnification on the single-level texture.
	g.texParameter(glTextureRectangle, 0x2801, 0x2601)
	g.texParameter(glTextureRectangle, 0x2800, 0x2601)
	if g.bindSurface(g.context, glTextureRectangle, glRGBA8, w, h, glBGRA, glUint8888Rev, target.surface, 0) != 0 {
		return false
	}
	g.genFramebuffers(1, &target.fbo)
	g.bindFramebuffer(glFramebuffer, target.fbo)
	defer g.bindFramebuffer(glFramebuffer, 0)
	g.attach(glFramebuffer, glColorAttachment0, glTextureRectangle, target.texture, 0)
	if g.status(glFramebuffer) != glFramebufferOK || g.getError() != 0 {
		return false
	}
	target.size = size
	return true
}

func (g *glRenderer) releaseTarget(target *glTarget) {
	if target.fbo != 0 {
		g.deleteFramebuffers(1, &target.fbo)
	}
	if target.texture != 0 {
		g.deleteTextures(1, &target.texture)
	}
	if target.surface != 0 {
		g.release(target.surface)
	}
	*target = glTarget{}
}

func (g *glRenderer) close() {
	for i := range g.pool {
		g.releaseTarget(&g.pool[i])
	}
	if g.context != 0 {
		g.setCurrent(0)
		g.releaseContext(g.context)
	}
	g.unload()
}
