package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"drishtimap/fleet"
)

// Real reply of an AMR Health server (set DRISHTI_WS): the recorder's lines from 2026-10-07 to
// 2026-12-15. Every push line must be read, and the answer must name a device for each push.
func TestMapPushesRealReply(t *testing.T) {
	ws := os.Getenv("DRISHTI_WS")
	if ws == "" {
		t.Skip("DRISHTI_WS not set")
	}
	b, err := os.ReadFile(filepath.Join(ws, "history", "scene_pushes_20261215.json"))
	if err != nil {
		t.Skip("no recorded reply: " + err.Error())
	}
	var rows []struct {
		Raw string `json:"raw_line"`
	}
	if err := json.Unmarshal(b, &rows); err != nil {
		t.Fatal(err)
	}
	var all []fleet.ScenePush
	lines := 0
	for _, r := range rows {
		if strings.Contains(r.Raw, "DRISHTI-SCENE map-push ") {
			lines++
		}
		if p, ok := fleet.ParseScenePush(r.Raw); ok {
			all = append(all, p)
		}
	}
	if lines == 0 || len(all) != lines {
		t.Fatalf("read %d of %d push lines", len(all), lines)
	}
	alone, several, none, withMAC := 0, 0, 0, 0
	for _, p := range all {
		switch len(p.Candidates) {
		case 0:
			none++
		case 1:
			alone++
		default:
			several++
		}
		for _, d := range p.Candidates {
			if d.IP == "" {
				t.Fatalf("%s: a candidate without an address", p.At)
			}
			if d.Label != "" {
				t.Fatalf("%s: known server %s named as a candidate", p.At, d.Label)
			}
			if d.MAC != "" {
				withMAC++
			}
		}
	}
	t.Logf("%d pushes: %d from one device, %d from one of several, %d with no device; %d candidates with a MAC", len(all), alone, several, none, withMAC)
	if alone == 0 || several == 0 || withMAC == 0 {
		t.Fatal("the recorded reply holds all three cases; one was not read")
	}

	// The newest push: three devices, the one on the plant network with its MAC and connect time.
	p := all[0]
	if got := p.At.Format("2006-01-02 15:04:05"); got != "2026-12-15 16:14:07" {
		t.Fatalf("newest push at %s", got)
	}
	if len(p.Candidates) != 3 || p.Candidates[0].MAC == "" || p.Candidates[0].Since != "07:06:16" || p.Candidates[1].Left == "" || p.Candidates[2].MAC != "" {
		t.Fatalf("newest push read as %+v", p.Candidates)
	}
	if len(p.Servers) < 2 {
		t.Fatalf("known servers at the newest push: %+v", p.Servers)
	}

	now := time.Date(2026, 12, 15, 23, 0, 0, 0, time.UTC)
	devs := []Device{{MAC: strings.ToUpper(strings.ReplaceAll(p.Candidates[0].MAC, ":", "-")), Name: "TEST-PC", Owner: "test owner"}}
	txt, shown := pushText(all, nil, devs, 30, now)
	if len(shown) == 0 || len(shown) >= len(all) {
		t.Fatalf("30 days show %d of %d", len(shown), len(all))
	}
	for _, want := range []string{"One of these 3 devices", "Sent by:", "TEST-PC, test owner", "not in the device list", "MAC not visible", "as the only device"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("answer lacks %q:\n%s", want, txt)
		}
	}
	if none, _ := pushText(nil, nil, nil, 30, now); !strings.Contains(none, "No map push is on record") {
		t.Fatal("empty answer")
	}
}
