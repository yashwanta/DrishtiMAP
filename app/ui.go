package app

import (
	"encoding/json"
	"fmt"
	"os"
)

// PanelUI is where a floating panel sits in the window, in screen points.
type PanelUI struct {
	X   int  `json:"x"`
	Y   int  `json:"y"`
	W   int  `json:"w"`
	H   int  `json:"h"`
	Min bool `json:"min"` // shrunk to a tab
}

// UI is the window layout kept in the workspace (ui.json), so it is the same at the next start.
type UI struct {
	Lists *PanelUI `json:"lists,omitempty"` // the panel with cases, maps, candidates, recordings and robots
}

func (p *PanelUI) check() error {
	if p.X < 0 || p.Y < 0 || p.X > 20000 || p.Y > 20000 {
		return fmt.Errorf("panel position %d,%d is not valid", p.X, p.Y)
	}
	if p.W < 100 || p.H < 60 || p.W > 10000 || p.H > 10000 {
		return fmt.Errorf("panel size %d x %d is not valid", p.W, p.H)
	}
	return nil
}

// UI reads the saved window layout. A missing or damaged file gives the default layout.
func (a *App) UI() UI {
	var u UI
	if b, err := os.ReadFile(a.ws("ui.json")); err == nil {
		if json.Unmarshal(b, &u) != nil || (u.Lists != nil && u.Lists.check() != nil) {
			return UI{}
		}
	}
	return u
}

// SaveUI stores the window layout in the workspace.
func (a *App) SaveUI(u UI) error {
	if u.Lists != nil {
		if err := u.Lists.check(); err != nil {
			return err
		}
	}
	b, _ := json.MarshalIndent(u, "", "  ")
	return os.WriteFile(a.ws("ui.json"), b, 0644)
}
