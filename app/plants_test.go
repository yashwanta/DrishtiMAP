package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// plantApp is an App with its settings file and its plant folders in throw-away places.
func plantApp(t *testing.T) (*App, string) {
	t.Helper()
	tmp := t.TempDir()
	savedWS = ""
	oldRoot, oldWait := plantsRoot, plantCheckWait
	plantsRoot = func() (string, error) { return filepath.Join(tmp, "plants"), nil }
	t.Cleanup(func() { plantsRoot, plantCheckWait, savedWS = oldRoot, oldWait, "" })
	return &App{cfgPath: filepath.Join(tmp, "config.json"), jobs: map[string]*Job{}, maps: map[string]*mapEntry{}}, tmp
}

// standIn answers "who are you" like an AMR Health server of the given plant.
func standIn(t *testing.T, plant string) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/health" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"version":"0.7.74","site_scope":%q,"service":"amr-health"}`, plant)
	}))
	t.Cleanup(s.Close)
	return s
}

// silent takes connections and never answers: a server that is not reachable.
func silent(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return "http://" + l.Addr().String()
}

func view(t *testing.T, a *App, name string) PlantView {
	t.Helper()
	ps, _ := a.Plants()
	for _, p := range ps {
		if p.Name == name {
			return p
		}
	}
	t.Fatalf("no plant named %q in %+v", name, ps)
	return PlantView{}
}

func savedCfg(t *testing.T, a *App) Config {
	t.Helper()
	var c Config
	b, err := os.ReadFile(a.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

// A settings file from before the plant list: its one workspace becomes the first plant, named
// after its site, and no file in it is touched.
func TestPlantsTakeOverOldSettings(t *testing.T) {
	a, tmp := plantApp(t)
	ws := filepath.Join(tmp, "workspace")
	os.MkdirAll(filepath.Join(ws, "maps"), 0755)
	site := `{"fleetSSH":"reader@fleet","logDir":"","healthURL":"https://health.alpha","plant":"Alpha","healthInsecure":true}`
	os.WriteFile(filepath.Join(ws, "site.json"), []byte(site), 0600)
	os.WriteFile(filepath.Join(ws, "maps", "ALPHA_v1.smap"), []byte("x"), 0644)
	os.WriteFile(a.cfgPath, []byte(`{"workspace":`+string(mustJSON(ws))+`,"providers":[{"id":"claude","name":"Claude","kind":"anthropic","baseUrl":"https://api.anthropic.com","model":"m","keyEnc":"SECRET","hasKey":true}],"activeProvider":"claude","healthLogins":{"https://health.alpha":{"user":"u","passEnc":"ENC"}}}`), 0600)
	b, _ := os.ReadFile(a.cfgPath)
	json.Unmarshal(b, &a.Cfg)
	for i := 0; i < 2; i++ { // twice: a second start must not add it again
		if err := a.SetWorkspace(a.Cfg.Workspace); err != nil {
			t.Fatal(err)
		}
	}
	ps, once := a.Plants()
	if once || len(ps) != 1 || ps[0].Name != "Alpha" || !ps[0].Active || ps[0].Server != "https://health.alpha" || !samePath(ps[0].Workspace, ws) {
		t.Fatalf("plants after take-over: %+v", ps)
	}
	c := savedCfg(t, a)
	if len(c.Plants) != 1 || !samePath(c.Workspace, ws) || c.Providers[0].KeyEnc != "SECRET" || c.HealthLogins["https://health.alpha"].PassEnc != "ENC" {
		t.Fatalf("saved settings lost something: %+v", c)
	}
	if got, _ := os.ReadFile(filepath.Join(ws, "site.json")); string(got) != site {
		t.Fatalf("site.json was changed: %s", got)
	}
	if strings.Contains(string(mustRead(t, a.cfgPath)), "ENC\"") == false {
		t.Fatal("the stored sign-in must stay encrypted in the settings as it was")
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }
func mustRead(t *testing.T, p string) []byte {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPlantsAddSelectRenameRemove(t *testing.T) {
	a, tmp := plantApp(t)
	alpha, beta := standIn(t, "Alpha"), standIn(t, "Beta")
	ws := filepath.Join(tmp, "workspace")
	if err := a.SetWorkspace(ws); err != nil {
		t.Fatal(err)
	}
	if p := view(t, a, "New plant"); !p.Active || p.Status.State != "none" {
		t.Fatalf("first start: %+v", p)
	}
	// the first plant: the empty workspace joins it, no new folder
	info, added, err := a.AddPlant(context.Background(), alpha.URL, false)
	if err != nil || !added || info.Plant != "Alpha" {
		t.Fatalf("add Alpha: %v %v %+v", err, added, info)
	}
	if p := view(t, a, "Alpha"); !samePath(p.Workspace, ws) || p.Server != alpha.URL || !p.Active {
		t.Fatalf("Alpha: %+v", p)
	}
	os.WriteFile(filepath.Join(ws, "maps", "ALPHA_v1.smap"), []byte("x"), 0644)
	if err := a.SaveCase(json.RawMessage(`{"id":"case-alpha","name":"Alpha case"}`)); err != nil {
		t.Fatal(err)
	}
	// a second plant gets its own folder; the first one is not touched
	if _, added, err = a.AddPlant(context.Background(), beta.URL, false); err != nil || !added {
		t.Fatalf("add Beta: %v %v", err, added)
	}
	b := view(t, a, "Beta")
	if !b.Active || samePath(b.Workspace, ws) || !samePath(filepath.Dir(b.Workspace), filepath.Join(tmp, "plants")) || b.Server != beta.URL {
		t.Fatalf("Beta: %+v", b)
	}
	if len(a.listMaps("maps")) != 0 || len(a.Cases()) != 0 {
		t.Fatal("Beta shows maps or cases of Alpha")
	}
	if s := readSite(ws); s.HealthURL != alpha.URL || s.Plant != "Alpha" {
		t.Fatalf("Alpha's site was changed: %+v", s)
	}
	// selecting is a change of folder and asks no server: it works with both servers gone
	alpha.Close()
	beta.Close()
	if err := a.SelectPlant(view(t, a, "Alpha").ID); err != nil {
		t.Fatal(err)
	}
	if m := a.listMaps("maps"); len(m) != 1 || m[0].Name != "ALPHA_v1" || len(a.Cases()) != 1 || !samePath(savedCfg(t, a).Workspace, ws) {
		t.Fatalf("back on Alpha: maps %+v, cases %d", m, len(a.Cases()))
	}
	// the same server again: selected, not added twice
	beta2 := standIn(t, "Beta")
	s := readSite(b.Workspace)
	s.HealthURL = beta2.URL
	writeSite(b.Workspace, s)
	if _, added, err = a.AddPlant(context.Background(), beta2.URL, false); err != nil || added {
		t.Fatalf("add Beta again: %v %v", err, added)
	}
	if ps, _ := a.Plants(); len(ps) != 2 || !view(t, a, "Beta").Active {
		t.Fatalf("after adding Beta again: %+v", ps)
	}
	// rename
	if err := a.RenamePlant(b.ID, "  "); err == nil {
		t.Fatal("an empty name was accepted")
	}
	if err := a.RenamePlant(b.ID, "Beta hall 2"); err != nil {
		t.Fatal(err)
	}
	if p := view(t, a, "Beta hall 2"); p.SitePlant != "Beta" || savedCfg(t, a).Plants[1].Name != "Beta hall 2" {
		t.Fatalf("rename: %+v", p)
	}
	// something still running in this plant's folder: no switch
	var heavy string
	for n, tl := range toolByName {
		if tl.Heavy && n != "site_setup" {
			heavy = n
			break
		}
	}
	a.jobs["jx"] = &Job{ID: "jx", Tool: heavy, State: "running", done: make(chan struct{}), cancel: func() {}}
	if err := a.SelectPlant(view(t, a, "Alpha").ID); err == nil || !view(t, a, "Beta hall 2").Active {
		t.Fatalf("switched plant while %s was running (err %v)", heavy, err)
	}
	delete(a.jobs, "jx")
	// remove: the selected one goes off the list, its folder stays, its sign-in is forgotten on request
	a.Cfg.HealthLogins = map[string]HealthLogin{beta2.URL: {User: "u", PassEnc: "ENC"}, alpha.URL: {User: "v", PassEnc: "ENC2"}}
	folder, err := a.RemovePlant(b.ID, true)
	if err != nil || !samePath(folder, b.Workspace) {
		t.Fatalf("remove: %v %s", err, folder)
	}
	if _, err := os.Stat(filepath.Join(b.Workspace, "site.json")); err != nil {
		t.Fatal("removing a plant deleted its folder")
	}
	c := savedCfg(t, a)
	if len(c.Plants) != 1 || c.Plants[0].Name != "Alpha" || !samePath(c.Workspace, ws) || len(c.HealthLogins) != 1 || c.HealthLogins[alpha.URL].User != "v" {
		t.Fatalf("after remove: %+v", c)
	}
	if _, err := a.RemovePlant(c.Plants[0].ID, false); err == nil {
		t.Fatal("the only plant was removed")
	}
	// the removed plant's folder can be given again and comes back under its site's name
	if err := a.UseFolder(b.Workspace); err != nil {
		t.Fatal(err)
	}
	if p := view(t, a, "Beta"); !p.Active {
		t.Fatalf("folder given again: %+v", p)
	}
}

// One server that does not answer must not hold up the others: every plant is asked at the same
// time and has its own wait.
func TestPlantsCheckInParallel(t *testing.T) {
	a, tmp := plantApp(t)
	plantCheckWait = 600 * time.Millisecond
	good := standIn(t, "Good")
	sites := map[string]string{"Good": good.URL, "Dead1": silent(t), "Dead2": silent(t), "Dead3": silent(t), "Empty": ""}
	for name, url := range sites {
		dir := filepath.Join(tmp, name)
		os.MkdirAll(dir, 0755)
		if url != "" {
			if err := writeSite(dir, Site{HealthURL: url, Plant: name}); err != nil {
				t.Fatal(err)
			}
		}
		if err := a.SetWorkspace(dir); err != nil {
			t.Fatal(err)
		}
	}
	a.RenamePlant(view(t, a, "Empty").ID, "Empty")
	start := time.Now()
	a.CheckPlants()
	if d := time.Since(start); d > 200*time.Millisecond {
		t.Fatalf("starting the check took %v: it must return at once", d)
	}
	var goodAt time.Duration
	for {
		ps, _ := a.Plants()
		busy := false
		for _, p := range ps {
			if p.Status.State == "checking" {
				busy = true
			}
			if p.Name == "Good" && p.Status.State == "ok" && goodAt == 0 {
				goodAt = time.Since(start)
			}
		}
		if !busy {
			break
		}
		if time.Since(start) > 5*time.Second {
			t.Fatalf("still checking after 5 s: %+v", ps)
		}
		time.Sleep(20 * time.Millisecond)
	}
	total := time.Since(start)
	if goodAt == 0 || goodAt > 400*time.Millisecond {
		t.Errorf("the reachable plant was marked after %v: it waited for the others", goodAt)
	}
	if total > 2*plantCheckWait {
		t.Errorf("three unreachable plants took %v, more than one wait of %v: they were not asked at the same time", total, plantCheckWait)
	}
	if p := view(t, a, "Good"); !strings.Contains(p.Status.Text, "0.7.74") {
		t.Errorf("Good: %+v", p.Status)
	}
	for _, n := range []string{"Dead1", "Dead2", "Dead3"} {
		if p := view(t, a, n); p.Status.State != "down" || !strings.Contains(p.Status.Text, "did not answer") {
			t.Errorf("%s: %+v", n, p.Status)
		}
	}
	if p := view(t, a, "Empty"); p.Status.State != "none" {
		t.Errorf("Empty: %+v", p.Status)
	}
}

// "Join a site" on a plant that has maps and cases but no server yet: the server becomes THIS
// plant's, in its own folder, and nothing of it is moved. A server of another plant is refused.
func TestPlantsJoinSiteHere(t *testing.T) {
	a, tmp := plantApp(t)
	alpha, beta := standIn(t, "Alpha site"), standIn(t, "Beta")
	ws := filepath.Join(tmp, "Alpha")
	os.MkdirAll(filepath.Join(ws, "maps"), 0755)
	os.WriteFile(filepath.Join(ws, "maps", "ALPHA_v1.smap"), []byte("x"), 0644)
	if err := writeSite(ws, Site{FleetSSH: "reader@10.0.0.76", Plant: "Alpha"}); err != nil {
		t.Fatal(err)
	}
	if err := a.SetWorkspace(ws); err != nil {
		t.Fatal(err)
	}
	// with data in it, Add plant makes another plant and leaves this one alone
	if _, added, err := a.AddPlant(context.Background(), beta.URL, false); err != nil || !added || samePath(a.Cfg.Workspace, ws) {
		t.Fatalf("add Beta: %v %v, folder %s", err, added, a.Cfg.Workspace)
	}
	if s := readSite(ws); s.HealthURL != "" {
		t.Fatalf("Add plant gave the other plant's server to Alpha: %+v", s)
	}
	if err := a.SelectPlant(view(t, a, "Alpha").ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.AddPlant(context.Background(), beta.URL, true); err == nil || readSite(ws).HealthURL != "" {
		t.Fatalf("Beta's server was accepted as Alpha's (err %v)", err)
	}
	info, added, err := a.AddPlant(context.Background(), alpha.URL, true)
	if err != nil || !added || info.Plant != "Alpha site" {
		t.Fatalf("join here: %v %v %+v", err, added, info)
	}
	p := view(t, a, "Alpha")
	s := readSite(ws)
	if !p.Active || !samePath(p.Workspace, ws) || p.Server != alpha.URL || s.FleetSSH != "reader@10.0.0.76" || s.Plant != "Alpha site" || len(a.listMaps("maps")) != 1 {
		t.Fatalf("after joining here: %+v, site %+v", p, s)
	}
	if ps, _ := a.Plants(); len(ps) != 2 {
		t.Fatalf("joining here made another plant: %+v", ps)
	}
	if _, _, err := a.AddPlant(context.Background(), standIn(t, "Other").URL, true); err == nil {
		t.Fatal("a second server was given to a plant that has one")
	}
}

// A one-off run (--workspace) leaves the saved workspace and the plant list alone.
func TestPlantsOneOffRun(t *testing.T) {
	a, tmp := plantApp(t)
	ws := filepath.Join(tmp, "workspace")
	if err := a.SetWorkspace(ws); err != nil {
		t.Fatal(err)
	}
	before := mustRead(t, a.cfgPath)
	if err := a.UseWorkspaceOnce(filepath.Join(tmp, "one-off")); err != nil {
		t.Fatal(err)
	}
	ps, once := a.Plants()
	if !once || len(ps) != 1 || !ps[0].Active || !samePath(ps[0].Workspace, filepath.Join(tmp, "one-off")) {
		t.Fatalf("one-off run: %+v once=%v", ps, once)
	}
	if _, _, err := a.AddPlant(context.Background(), standIn(t, "X").URL, false); err == nil {
		t.Fatal("a plant was added in a one-off run")
	}
	if err := a.saveCfg(); err != nil {
		t.Fatal(err)
	}
	if after := mustRead(t, a.cfgPath); string(after) != string(before) {
		t.Fatalf("the one-off run changed the settings:\n%s\n---\n%s", before, after)
	}
}
