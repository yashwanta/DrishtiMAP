package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"drishtimap/fleet"
)

// Several plants. A plant is a name and one workspace folder; everything that belongs to the plant
// lies in that folder (site.json with its AMR Health server, the robots, maps, candidates,
// recordings and cases), so nothing of one plant can end up in another. Selecting a plant selects
// its folder. The list is part of this user's settings; a sign-in for a plant's server stays where
// it was, encrypted for this Windows user and filed under the server's address.

// Plant is one entry of the plant list.
type Plant struct {
	ID        string `json:"id"`
	Name      string `json:"name"`               // as the user calls it; the server's own name for the plant is in site.json
	Workspace string `json:"workspace"`          // the plant's folder
	AutoName  bool   `json:"autoName,omitempty"` // named after its folder: takes the server's plant name when it joins a site
	Todo      int    `json:"todo"`               // open points at the last full check
	Checked   string `json:"checked,omitempty"`  // when that check was; "" = never
}

// PlantStatus is what a plant's AMR Health server answered last.
type PlantStatus struct {
	State string `json:"state"` // ok, down, none (not joined to a site), checking, "" (not asked yet)
	Text  string `json:"text"`
	At    string `json:"at,omitempty"`
}

// PlantView is a plant as the window shows it.
type PlantView struct {
	Plant
	Server    string      `json:"server"`    // address of its AMR Health server
	SitePlant string      `json:"sitePlant"` // the plant's name on that server
	Active    bool        `json:"active"`
	Status    PlantStatus `json:"status"`
}

// how long a server gets to say who it is before it counts as not reachable
var (
	plantCheckWait = 5 * time.Second // the status of every plant in the list
	siteAnswerWait = 8 * time.Second // the full check of the selected plant
)

// plantsRoot is where the folders of added plants are made.
var plantsRoot = func() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Documents", "DRISHTI Map", "plants"), nil
}

var errOnce = errors.New("this run was started with a one-off workspace (--workspace): the plant list cannot be changed in it")

func samePath(x, y string) bool {
	return strings.EqualFold(filepath.Clean(x), filepath.Clean(y))
}

func newPlantID() string {
	b := make([]byte, 4)
	rand.Read(b)
	return "p" + hex.EncodeToString(b)
}

// ensurePlantLocked puts a workspace folder on the plant list when it is not there yet. This is
// also how a settings file from before the plant list is taken over: its one workspace becomes the
// first plant, named after the site it is joined to. No file is moved or changed.
func (a *App) ensurePlantLocked(dir string) {
	for _, p := range a.Cfg.Plants {
		if samePath(p.Workspace, dir) {
			return
		}
	}
	p := Plant{ID: newPlantID(), Workspace: dir, Name: strings.TrimSpace(readSite(dir).Plant)}
	if p.Name == "" {
		p.AutoName = true
		p.Name = filepath.Base(dir)
		if strings.EqualFold(p.Name, "workspace") || strings.EqualFold(p.Name, "DRISHTI Map") {
			p.Name = "New plant"
		}
	}
	a.Cfg.Plants = append(a.Cfg.Plants, p)
}

func (a *App) activePlantLocked() *Plant {
	if savedWS != "" {
		return nil
	}
	for i := range a.Cfg.Plants {
		if samePath(a.Cfg.Plants[i].Workspace, a.Cfg.Workspace) {
			return &a.Cfg.Plants[i]
		}
	}
	return nil
}

// plantList is the list the window works with. In a one-off run it is that one workspace only.
func (a *App) plantList() (ps []Plant, active string, once bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if savedWS != "" {
		name := strings.TrimSpace(readSite(a.Cfg.Workspace).Plant)
		if name == "" {
			name = "This workspace"
		}
		return []Plant{{ID: "once", Name: name, Workspace: a.Cfg.Workspace}}, "once", true
	}
	ps = append(ps, a.Cfg.Plants...)
	if p := a.activePlantLocked(); p != nil {
		active = p.ID
	}
	return ps, active, false
}

// Plants lists the plants with what is known about each. once is true in a one-off run.
func (a *App) Plants() (out []PlantView, once bool) {
	ps, active, once := a.plantList()
	a.mu.Lock()
	st := map[string]PlantStatus{}
	for k, v := range a.pstat {
		st[k] = v
	}
	a.mu.Unlock()
	for _, p := range ps {
		s := readSite(p.Workspace)
		v := PlantView{Plant: p, Server: s.HealthURL, SitePlant: s.Plant, Active: p.ID == active, Status: st[p.ID]}
		if s.HealthURL == "" {
			v.Status = PlantStatus{State: "none", Text: "not joined to a site yet"}
		}
		out = append(out, v)
	}
	return out, once
}

func (a *App) setPlantStatus(id string, s PlantStatus) {
	a.mu.Lock()
	if a.pstat == nil {
		a.pstat = map[string]PlantStatus{}
	}
	a.pstat[id] = s
	a.mu.Unlock()
}

// noAnswerText says in plain words that a server did not answer in time.
func noAnswerText(err error, wait time.Duration) string {
	if errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "deadline exceeded") || strings.Contains(err.Error(), "Client.Timeout") {
		return fmt.Sprintf("the AMR Health server did not answer within %d seconds.", int(wait.Seconds()))
	}
	return err.Error()
}

// CheckPlants asks every plant's AMR Health server who it is, all at the same time and each with
// its own short wait, so a server that is not reachable holds up nothing but its own mark. It
// returns at once; Plants shows "checking" until an answer or the end of the wait. Read-only.
func (a *App) CheckPlants() {
	ps, _, _ := a.plantList()
	for _, p := range ps {
		s := readSite(p.Workspace)
		if s.HealthURL == "" {
			continue
		}
		a.mu.Lock()
		busy := a.pstat[p.ID].State == "checking"
		a.mu.Unlock()
		if busy {
			continue
		}
		a.setPlantStatus(p.ID, PlantStatus{State: "checking", Text: "asking " + s.HealthURL})
		go func(id string, s Site) {
			ctx, cancel := context.WithTimeout(context.Background(), plantCheckWait)
			defer cancel()
			info, err := fleet.Health{URL: s.HealthURL, Plant: s.Plant, Insecure: s.HealthInsecure}.Info(ctx)
			now := time.Now().Format(time.RFC3339)
			if err != nil {
				a.setPlantStatus(id, PlantStatus{State: "down", Text: noAnswerText(err, plantCheckWait) + " Is this PC on that plant's network (VPN)?", At: now})
				return
			}
			a.setPlantStatus(id, PlantStatus{State: "ok", Text: fmt.Sprintf("connected: %s, AMR Health %s", info.Plant, info.Version), At: now})
		}(p.ID, s)
	}
}

// notePlantCheck keeps the outcome of the selected plant's full check for the plant list.
func (a *App) notePlantCheck(joined bool, rows []CheckRow) {
	if !joined {
		return
	}
	todo, st := 0, PlantStatus{State: "ok", At: time.Now().Format(time.RFC3339)}
	for _, r := range rows {
		if !r.OK {
			todo++
		}
		if r.Item == "AMR Health server" {
			st.Text = r.Text
			if !r.OK {
				st.State = "down"
			}
		}
	}
	a.mu.Lock()
	id := "once"
	p := a.activePlantLocked()
	if p != nil {
		id = p.ID
		p.Todo, p.Checked = todo, st.At
	}
	if a.pstat == nil {
		a.pstat = map[string]PlantStatus{}
	}
	a.pstat[id] = st
	a.mu.Unlock()
	if p != nil {
		a.saveCfg()
	}
}

// plantJoined gives a plant that was named after its folder the name its server reports.
func (a *App) plantJoined(sitePlant string) {
	sitePlant = strings.TrimSpace(sitePlant)
	a.mu.Lock()
	p := a.activePlantLocked()
	change := p != nil && p.AutoName && sitePlant != ""
	if change {
		p.Name, p.AutoName = sitePlant, false
	}
	a.mu.Unlock()
	if change {
		a.saveCfg()
	}
}

// quiesce makes sure nothing is still writing into the selected plant's folder before another
// plant is selected. A site check that is under way is stopped; anything else must end first.
func (a *App) quiesce() error {
	editMu.Lock()
	editing := editSess != nil
	editMu.Unlock()
	if editing {
		return fmt.Errorf("a map is being edited. Save or cancel the edit first")
	}
	running := func(done chan struct{}) bool {
		select {
		case <-done:
			return false
		default:
			return true
		}
	}
	a.mu.Lock()
	rec, arms := a.rec, a.arms
	var stop, wait []*Job
	var heavy string
	for _, j := range a.jobs {
		if j.State != "running" {
			continue
		}
		switch t := toolByName[j.Tool]; {
		case j.Tool == "site_setup":
			stop = append(stop, j)
		case t != nil && t.Heavy:
			heavy = j.Tool
		default:
			wait = append(wait, j)
		}
	}
	a.mu.Unlock()
	if heavy != "" {
		return fmt.Errorf("%s is still running. Wait for it, or stop it first", strings.ReplaceAll(heavy, "_", " "))
	}
	if rec != nil && running(rec.done) {
		return fmt.Errorf("a recording is running (%s on %s). Stop it first", rec.name, rec.robot)
	}
	if arms != nil && running(arms.done) {
		return fmt.Errorf("robots are being watched for a box. Stop watching first")
	}
	for _, j := range stop {
		j.cancel()
	}
	limit := time.After(5 * time.Second)
	for _, j := range append(stop, wait...) {
		select {
		case <-j.done:
		case <-limit:
			return fmt.Errorf("%s is still running. Try again in a moment", strings.ReplaceAll(j.Tool, "_", " "))
		}
	}
	return nil
}

// SelectPlant makes another plant the one in use. Its saved settings are used as they are; no
// server is asked anything.
func (a *App) SelectPlant(id string) error {
	ps, active, once := a.plantList()
	if once {
		return errOnce
	}
	for _, p := range ps {
		if p.ID != id {
			continue
		}
		if id == active {
			return nil
		}
		if st, err := os.Stat(p.Workspace); err != nil || !st.IsDir() {
			return fmt.Errorf("the folder of %s is not there: %s", p.Name, p.Workspace)
		}
		if err := a.quiesce(); err != nil {
			return err
		}
		return a.setWorkspace(p.Workspace, false)
	}
	return fmt.Errorf("no such plant")
}

// UseFolder points the program at a workspace folder the user chose: the plant that has this
// folder is selected, and a folder that is new to the list becomes a plant of its own.
func (a *App) UseFolder(dir string) error {
	if !samePath(dir, a.Cfg.Workspace) {
		if err := a.quiesce(); err != nil {
			return err
		}
	}
	return a.setWorkspace(dir, false)
}

var plantFolderBad = regexp.MustCompile(`[^A-Za-z0-9 ._()+-]+`)

// newPlantDir makes a new, empty folder for a plant. A folder that is already there is never reused.
func newPlantDir(name string) (string, error) {
	root, err := plantsRoot()
	if err != nil {
		return "", err
	}
	base := strings.Trim(plantFolderBad.ReplaceAllString(name, " "), " .")
	if base == "" {
		base = "plant"
	}
	if len(base) > 60 {
		base = strings.TrimSpace(base[:60])
	}
	if err := os.MkdirAll(root, 0755); err != nil {
		return "", err
	}
	for i := 1; i < 200; i++ {
		dir := filepath.Join(root, base)
		if i > 1 {
			dir = filepath.Join(root, fmt.Sprintf("%s %d", base, i))
		}
		if err := os.Mkdir(dir, 0755); err == nil {
			return dir, nil
		} else if !os.IsExist(err) {
			return "", err
		}
	}
	return "", fmt.Errorf("no free folder name for %q in %s", name, root)
}

// AddPlant adds a plant from its AMR Health server's address or a site file, and selects it. The
// server is asked who it is before anything is saved. A server that is on the list already is
// just selected. added says whether a new plant was made.
//
// here = true is "Join a site" on the selected plant: the server is given to THIS plant, which must
// not have one yet. Its folder with its maps, cases and recordings stays as it is.
func (a *App) AddPlant(ctx context.Context, text string, here bool) (info fleet.Info, added bool, err error) {
	if _, _, once := a.plantList(); once {
		return info, false, errOnce
	}
	if here && a.Site().HealthURL != "" {
		return info, false, fmt.Errorf("this plant has its AMR Health server already. To work on another plant, press Add plant")
	}
	f, info, err := probeSite(ctx, text)
	if err != nil {
		return info, false, err
	}
	a.addProviders(f.Providers)
	ps, active, _ := a.plantList()
	for _, p := range ps {
		if strings.EqualFold(strings.TrimRight(readSite(p.Workspace).HealthURL, "/"), f.HealthURL) {
			if here {
				return info, false, fmt.Errorf("that server is the one of the plant %q already. Select that plant, or give this plant's own server", p.Name)
			}
			return info, false, a.SelectPlant(p.ID)
		}
	}
	// "Join a site" on the selected plant; or Add plant while the selected plant is still empty and
	// belongs to no site (the first start): the server becomes this plant's
	if cur := a.Site(); active != "" && cur.HealthURL == "" && (here || (len(a.listMaps("maps")) == 0 && len(a.listMaps("candidates")) == 0 && len(a.listDrives()) == 0 && len(a.Cases()) == 0)) {
		cur.HealthURL, cur.HealthInsecure, cur.Plant = f.HealthURL, f.HealthInsecure, info.Plant
		if f.FleetSSH != "" && cur.FleetSSH == "" {
			cur.FleetSSH = f.FleetSSH
		}
		if err := a.SaveSite(cur); err != nil {
			return info, false, err
		}
		a.plantJoined(info.Plant)
		return info, true, nil
	}
	if err := a.quiesce(); err != nil {
		return info, false, err
	}
	name := strings.TrimSpace(info.Plant)
	if name == "" {
		name = "Plant"
	}
	dir, err := newPlantDir(name)
	if err != nil {
		return info, false, err
	}
	if err := writeSite(dir, Site{HealthURL: f.HealthURL, HealthInsecure: f.HealthInsecure, Plant: info.Plant, FleetSSH: f.FleetSSH}); err != nil {
		os.Remove(dir)
		return info, false, err
	}
	a.mu.Lock()
	a.Cfg.Plants = append(a.Cfg.Plants, Plant{ID: newPlantID(), Name: name, Workspace: dir})
	a.mu.Unlock()
	return info, true, a.setWorkspace(dir, false)
}

// RenamePlant changes what the user calls a plant. The server's own name for it is not touched.
func (a *App) RenamePlant(id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 60 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return fmt.Errorf("give the plant a name of 1 to 60 characters")
	}
	if _, _, once := a.plantList(); once {
		return errOnce
	}
	a.mu.Lock()
	found := false
	for i := range a.Cfg.Plants {
		if a.Cfg.Plants[i].ID == id {
			a.Cfg.Plants[i].Name, a.Cfg.Plants[i].AutoName, found = name, false, true
		}
	}
	a.mu.Unlock()
	if !found {
		return fmt.Errorf("no such plant")
	}
	return a.saveCfg()
}

// RemovePlant takes a plant off the list. Its folder with the maps, cases and recordings is NOT
// deleted; the folder's path is returned so the user can be told where it is. forget also removes
// the stored sign-in for its server, unless another plant uses the same server.
func (a *App) RemovePlant(id string, forget bool) (folder string, err error) {
	ps, active, once := a.plantList()
	if once {
		return "", errOnce
	}
	var gone *Plant
	var next string
	for i := range ps {
		if ps[i].ID == id {
			gone = &ps[i]
		} else if next == "" {
			next = ps[i].ID
		}
	}
	if gone == nil {
		return "", fmt.Errorf("no such plant")
	}
	if next == "" {
		return "", fmt.Errorf("this is the only plant. Add another one before removing it")
	}
	if id == active {
		if err := a.SelectPlant(next); err != nil {
			return "", err
		}
	}
	server := readSite(gone.Workspace).HealthURL
	a.mu.Lock()
	keep := a.Cfg.Plants[:0:0]
	shared := false
	for _, p := range a.Cfg.Plants {
		if p.ID == id {
			continue
		}
		keep = append(keep, p)
		if server != "" && readSite(p.Workspace).HealthURL == server {
			shared = true
		}
	}
	a.Cfg.Plants = keep
	delete(a.pstat, id)
	if forget && server != "" && !shared {
		delete(a.Cfg.HealthLogins, server)
		delete(a.hOpen, server)
		if a.hTokURL == server {
			a.hTok = ""
		}
	}
	a.mu.Unlock()
	return gone.Workspace, a.saveCfg()
}
