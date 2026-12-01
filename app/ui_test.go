package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUISaveLoad(t *testing.T) {
	a := &App{Cfg: Config{Workspace: t.TempDir()}}
	if u := a.UI(); u.Lists != nil {
		t.Fatalf("a new workspace must give the default layout, got %+v", u.Lists)
	}
	want := PanelUI{X: 300, Y: 140, W: 320, H: 480, Min: true}
	if err := a.SaveUI(UI{Lists: &want}); err != nil {
		t.Fatal(err)
	}
	got := a.UI().Lists
	if got == nil || *got != want {
		t.Fatalf("read back %+v, want %+v", got, want)
	}
	for _, bad := range []PanelUI{
		{X: -1, Y: 0, W: 270, H: 400},
		{X: 0, Y: 30000, W: 270, H: 400},
		{X: 0, Y: 0, W: 5, H: 400},
		{X: 0, Y: 0, W: 270, H: 99999},
	} {
		bad := bad
		if err := a.SaveUI(UI{Lists: &bad}); err == nil {
			t.Errorf("%+v was accepted", bad)
		}
	}
	if got := a.UI().Lists; got == nil || *got != want {
		t.Fatalf("a refused layout changed the saved one: %+v", got)
	}
	// a damaged or out-of-range file must not break the window: default layout
	for _, text := range []string{"not json", `{"lists":{"x":0,"y":0,"w":1,"h":1}}`} {
		if err := os.WriteFile(filepath.Join(a.Cfg.Workspace, "ui.json"), []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
		if u := a.UI(); u.Lists != nil {
			t.Errorf("file %q gave %+v, want the default layout", text, u.Lists)
		}
	}
}
