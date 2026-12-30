package app

import (
	"image/color"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestToastKindsMapToThemeColors(t *testing.T) {
	for _, tc := range []struct {
		kind   toastKind
		typ    string
		icon   *ui.SVG
		accent s.Color
	}{
		{kind: toastKindInfo, typ: "", icon: iconInfo, accent: brand},
		{kind: toastKindSuccess, typ: "success", icon: iconCheck, accent: s.Palette.Success},
		{kind: toastKindWarning, typ: "warning", icon: iconAlert, accent: s.Palette.Warning},
		{kind: toastKindError, typ: "error", icon: iconAlert, accent: s.Palette.Danger},
	} {
		if got := tc.kind.mygoType(); got != tc.typ {
			t.Errorf("toast kind %v type = %q, want %q", tc.kind, got, tc.typ)
		}
		icon, accent := toastKindLook(tc.kind)
		if icon != tc.icon || accent != tc.accent {
			t.Errorf("toast kind %v look = %v/%v, want %v/%v", tc.kind, icon, accent, tc.icon, tc.accent)
		}
		if got := toastKindOf(ui.Toast{Type: tc.typ}); got != tc.kind {
			t.Errorf("toast type %q = kind %v, want %v", tc.typ, got, tc.kind)
		}
	}
}

func TestThemedToastFollowsLightAndDarkTheme(t *testing.T) {
	var c *ui.Context
	tt := ui.NewTesterWith(func() {
		c = ui.Current()
		toastViewport()
		ui.Button("Show toast").OnClick(func() {
			appToast(c, toastKindError, "保存失败")
		})
	}, 400, 300, ui.TesterOptions{Dark: false})
	if err := tt.Click("Show toast"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	info, ok := tt.AccessByRole(ui.RoleStatus, "保存失败")
	if !ok {
		t.Fatalf("themed toast is not exposed as a status: %v", tt.AccessAll())
	}
	if info.Bounds.Y <= 200 || info.Bounds.Y+info.Bounds.H > 300 {
		t.Errorf("toast bounds = %+v, want it near the bottom of the window", info.Bounds)
	}
	sample := func() color.RGBA {
		t.Helper()
		x := int(info.Bounds.X + info.Bounds.W - 5)
		y := int(info.Bounds.Y + info.Bounds.H/2)
		return tt.Image().RGBAAt(x, y)
	}
	assertSurface := func(name string) {
		t.Helper()
		want := c.Theme().Resolve(s.Palette.Surface)
		got := sample()
		if got.R != want.R || got.G != want.G || got.B != want.B {
			t.Errorf("%s toast background = %v, want surface %v", name, got, want)
		}
	}
	assertSurface("light")

	tt.SetDark(true)
	tt.Frame()
	assertSurface("dark")
	if !tt.HasText("保存失败") {
		t.Errorf("toast disappeared after changing the theme: %v", tt.Texts())
	}
}

func TestThemedToastActionClosesAndRuns(t *testing.T) {
	var c *ui.Context
	ran := 0
	tt := ui.NewTester(func() {
		c = ui.Current()
		toastViewport()
		ui.Button("Delete").OnClick(func() {
			c.AddToast(ui.Toast{Title: "已删除", Action: "撤销", OnAction: func() { ran++ }})
		})
	}, 400, 300)
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("撤销") {
		t.Fatalf("toast action missing: %v", tt.Texts())
	}
	if err := tt.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ran != 1 {
		t.Errorf("toast action ran %d times, want once", ran)
	}
	if tt.HasText("已删除") {
		t.Error("the toast stayed after its action")
	}
}
