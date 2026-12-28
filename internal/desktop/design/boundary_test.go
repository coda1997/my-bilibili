package design_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	uiPkg      = "github.com/egoist/mygo/ui"
	stylePkg   = "github.com/egoist/mygo/style"
	glassPkg   = "github.com/egoist/mygo/plugins/glass"
	desktopPkg = "my-bilibili/internal/desktop"
	designPkg  = desktopPkg + "/design/"
)

func layerViolation(name, path string) bool {
	if strings.HasPrefix(name, "format/") {
		return strings.HasPrefix(path, "my-bilibili/") || strings.HasPrefix(path, "github.com/egoist/mygo/")
	}
	if path == desktopPkg+"/controls" || strings.HasPrefix(path, desktopPkg+"/controls/") {
		return true
	}
	page := strings.HasPrefix(name, "pages/")
	if !page && !strings.HasPrefix(name, "components/") {
		return false
	}
	if path == desktopPkg || strings.HasPrefix(path, "my-bilibili/cmd/") || strings.HasPrefix(path, "my-bilibili/internal/adapters/") {
		return true
	}
	if target, ok := strings.CutPrefix(path, desktopPkg+"/pages/"); ok {
		owner, _, _ := strings.Cut(strings.TrimPrefix(name, "pages/"), "/")
		destination, _, _ := strings.Cut(target, "/")
		return !page || owner != destination
	}
	return false
}

// Signals, layout constraints, virtual lists, lifecycle and presentation buffers
// belong to the host. Controls and visual attributes belong to the design kit.
func checkSource(name string, src []byte) ([]string, error) {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, name, src, 0)
	if err != nil {
		return nil, err
	}
	var issues []string
	report := func(at token.Pos, message string) {
		issues = append(issues, fmt.Sprintf("%s: %s", files.Position(at), message))
	}
	foundation := strings.HasPrefix(name, "design/internal/foundation/")
	basic := strings.HasPrefix(name, "design/basic/")
	// The background test driver uses offscreen buttons and one JSON label.
	automation := name == "../../cmd/my-bilibili/automation_e2e.go"
	clientAutomation := name == "../../cmd/my-bilibili/client_e2e.go"
	imports := map[string]string{}
	packages := map[string]bool{}
	for _, imp := range file.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			return nil, err
		}
		alias := filepath.Base(path)
		if imp.Name != nil {
			alias = imp.Name.Name
		}
		packages[alias] = true
		if layerViolation(name, path) {
			report(imp.Pos(), "unexpected layer dependency on "+path)
		} else if (basic || foundation) && strings.HasPrefix(path, "my-bilibili/") && !(basic && path == designPkg+"internal/foundation") {
			report(imp.Pos(), "design cannot import "+path)
		}
		if !foundation && path == glassPkg {
			report(imp.Pos(), "use basic.Surface instead of glass")
		}
		if basic || foundation {
			continue
		}
		if strings.HasPrefix(path, designPkg) && path != designPkg+"basic" && !(name == "../../cmd/design-gallery/main.go" && path == designPkg+"gallery") {
			report(imp.Pos(), "use design/basic instead of "+path)
		}
		if path == uiPkg || path == stylePkg {
			if alias == "." {
				report(imp.Pos(), "use named imports for "+path)
			}
			imports[alias] = path
		}
	}
	if basic || foundation {
		return issues, nil
	}
	ast.Inspect(file, func(node ast.Node) bool {
		selector, ok := node.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		member := selector.Sel.Name
		id, ok := selector.X.(*ast.Ident)
		// A receiver can come from basic without a local import of MyGo. Exclude
		// qualified package names such as account.Material, a domain type.
		if !ok || id.Obj != nil || !packages[id.Name] {
			switch member {
			case "Material", "MaterialFunc", "NativeGlass", "PopoverMenuButton", "PopoverMenu", "ContextMenu":
				report(selector.Sel.Pos(), member+" belongs in basic.Surface or basic.Menu")
			}
			return true
		}
		switch imports[id.Name] {
		case uiPkg:
			if (automation || clientAutomation) && member == "Button" || automation && member == "Text" {
				return true
			}
			if !hostAPI(name, member) {
				report(selector.Pos(), member+" belongs in design/basic")
			}
		case stylePkg:
			// Timed comments take their color, size and weight from each rendered item.
			if name == "danmaku/view.go" && slices.Contains([]string{"Color", "RGBA", "FontSize", "FontWeight", "LineHeight"}, member) {
				return true
			}
			switch member {
			case "Absolute", "Align", "Attr", "Bottom", "Center", "Clip", "Direction", "Dynamic", "End", "Fill", "Gap", "Grow", "Height", "Horizontal", "Justify", "Left", "MaxLines", "MaxWidth", "MaxHeight", "MinHeight", "MinWidth", "Of", "Opacity", "Overflow", "Padding", "PaddingLeft", "PaddingRight", "PaddingTop", "PaddingBottom", "PaddingX", "PaddingY", "Position", "Right", "Scroll", "Shrink", "SingleLine", "Size", "SpaceBetween", "Start", "Top", "Vertical", "Width", "Wrap":
				// Layout, clipping and visibility are controlled by the containing page.
			default:
				report(selector.Pos(), member+" overrides appearance, use a basic.Text, basic.Action or basic.Surface role")
			}
		}
		return true
	})
	return issues, nil
}

// Allow host primitives explicitly so a new widget cannot bypass Basic merely
// because its constructor is absent from a list of known controls.
func hostAPI(name, member string) bool {
	switch member {
	case "Box", "Column", "Row", "ScrollView", "ScrollState", "NewScrollState", "List", "ListElement", "ListRow",
		"Size", "Rect", "Placement", "SideTop", "Context", "Current", "Element", "View":
		return true
	case "Dynamic", "DynamicOn", "Effect", "For", "Frame", "FrameLoop", "Memo", "NewMemo", "NewMemoFunc",
		"NewSignal", "NewSignalFunc", "OnCleanup", "OnFrame", "Show", "Signal", "StringValue", "Watch":
		return true
	case "KeyBack", "KeyD", "KeyDown", "KeyEscape", "KeyF", "KeyLeft", "KeyM", "KeyP", "KeyRight", "KeySpace", "KeyT", "KeyUp":
		return true
	case "FocusOptions", "InputEvent", "InputPointerDown", "Key", "KeyEvent", "PointerEvent", "PointerCancel", "PointerPress",
		"PointerRelease", "Shortcut", "Super", "PopupMenu", "RoleButton", "RoleGroup", "RoleImage", "RoleTab":
		return true
	case "Bitmap", "NewBitmap", "DecodeBitmap", "Contain", "Cover", "SVG", "Menu", "Toast", "ToastParts", "TextInputElement":
		return true
	case "Font", "Painter", "ShapeText", "TextLayout":
		return name == "danmaku/view.go"
	}
	return false
}

func TestDesignBoundary(t *testing.T) {
	for _, root := range []string{"..", "../../../cmd/my-bilibili", "../../../cmd/design-gallery"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			name, err := filepath.Rel("..", path)
			if err != nil {
				return err
			}
			name = filepath.ToSlash(name)
			if strings.HasPrefix(name, "controls/") {
				t.Errorf("%s: add shared controls under design/basic or components", name)
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			issues, err := checkSource(name, src)
			if err != nil {
				return err
			}
			for _, message := range issues {
				t.Error(message)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestDesignBoundaryExamples(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		count      int
	}{
		{"pages/a.go", `import "my-bilibili/internal/desktop/design/basic"; func f(){ basic.Button("x",basic.Primary).PopoverMenuButton(build) }`, 1},
		{"pages/a.go", `import g "github.com/egoist/mygo/ui"; func f(){ g.SearchField(query); g.Link("x"); g.RangeSlider(r); g.Breadcrumbs(items) }`, 4},
		{"pages/a.go", `import ui "github.com/egoist/mygo/ui"; func f(){ ui.SwitchBase(on); ui.CheckboxBase(on); ui.Dialog(open,fn); ui.Select(selected,items); ui.TextArea(text) }`, 5},
		{"pages/a.go", `import s "github.com/egoist/mygo/style"; func f(){basic.Text("x").Style(s.Font("other")).MaterialFunc(fn)}`, 2},
		{"pages/a.go", `import toolkit "github.com/egoist/mygo/ui"; var newButton = toolkit.ButtonBase`, 1},
		{"pages/a.go", `import . "github.com/egoist/mygo/ui"; func f(){ PrimaryButton("x") }`, 1},
		{"pages/a.go", `import s "github.com/egoist/mygo/style"; func f(){ basic.Text("x").Style(s.Background(s.Hex("#ddd"))) }`, 2},
		{"pages/a.go", `import s "github.com/egoist/mygo/style"; func f(){ basic.Text("x").Style(s.Width(180)) }`, 0},
		{"design/basic/a.go", `import "my-bilibili/internal/catalog"`, 1},
		{"design/internal/foundation/a.go", `import "my-bilibili/internal/desktop/design/basic"`, 1},
		{"design/basic/a.go", `import "my-bilibili/internal/desktop/design/internal/foundation"`, 0},
		{"pages/player/a.go", `import c "my-bilibili/internal/desktop/pages/catalog"`, 1},
		{"pages/browse/a.go", `import "my-bilibili/internal/desktop"`, 1},
		{"pages/account/a.go", `import "my-bilibili/internal/adapters/bilibili/catalog"`, 1},
		{"pages/player/a.go", `import "my-bilibili/internal/desktop/components/video"`, 0},
		{"components/video/a.go", `import "my-bilibili/internal/desktop/pages/player"`, 1},
		{"components/video/a.go", `import "my-bilibili/internal/desktop"`, 1},
		{"components/video/a.go", `import "my-bilibili/internal/desktop/controls"`, 1},
		{"format/a.go", `import "github.com/egoist/mygo/ui"`, 1},
		{"format/a.go", `import "time"`, 0},
		{"../../cmd/my-bilibili/client_e2e.go", `import g "github.com/egoist/mygo/ui"; func f(){ g.Button("driver"); g.Switch(on) }`, 1},
		{"pages/a.go", `import g "github.com/egoist/mygo/ui"; func f(){g.NewSignal(false); g.Row()}`, 0},
		{"pages/a.go", `import g "github.com/egoist/mygo/ui"; func f(){g.PrimaryButton("x")}`, 1},
	} {
		for _, padding := range []string{"", "\n\n"} {
			got, err := checkSource(tc.name, []byte("package sample\n"+padding+tc.code))
			if err != nil || len(got) != tc.count {
				t.Errorf("%s: %v %v", tc.code, got, err)
			}
		}
	}
}
