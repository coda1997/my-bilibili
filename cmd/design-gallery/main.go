// Command design-gallery opens an offline component window, independent of the client.
package main

import (
	"github.com/egoist/mygo"
	gui "github.com/egoist/mygo/ui"
	"log"
	"my-bilibili/internal/desktop/design/gallery"
)

func main() {
	mygo.App.WhenReady(func() {
		window := mygo.NewWindow(mygo.WindowOptions{Title: "My Bilibili · 组件预览", Width: 960, Height: 720, MinWidth: 620, MinHeight: 480, Content: gui.View(gallery.Render)})
		window.OnClosed(func() { mygo.App.Quit() })
		window.Show()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
