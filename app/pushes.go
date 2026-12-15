package app

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"drishtimap/fleet"
)

// Device is one line of the workspace's device list (devices.json): which PC an address belongs to.
// The list is written by a person from the IT inventory; the program only reads it.
type Device struct {
	MAC   string `json:"mac"`
	IP    string `json:"ip"`
	Name  string `json:"name"`  // the name IT gave the device
	Owner string `json:"owner"` // who it belongs to
}

const devicesFile = "devices.json"

func (a *App) devices() []Device {
	var d []Device
	if b, err := os.ReadFile(a.ws(devicesFile)); err == nil {
		_ = json.Unmarshal(b, &d)
	}
	return d
}

// deviceName finds a device in the list: by MAC first (it stays the same), then by address.
func deviceName(list []Device, d fleet.PushDevice) string {
	norm := func(m string) string { return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(m), "-", ":")) }
	hit := func(x Device) string {
		s := strings.TrimSpace(x.Name)
		if o := strings.TrimSpace(x.Owner); o != "" {
			if s != "" {
				s += ", "
			}
			s += o
		}
		return s
	}
	if d.MAC != "" {
		for _, x := range list {
			if norm(x.MAC) == d.MAC {
				return hit(x)
			}
		}
	}
	for _, x := range list {
		if x.MAC == "" && strings.TrimSpace(x.IP) == d.IP {
			return hit(x)
		}
	}
	return ""
}

func init() {
	reg(&Tool{Name: "map_pushes", Desc: "READ-ONLY: who pushed the map to the fleet manager (RDS), and when. For every upload of the map in the last days it lists the devices that were connected to the fleet manager at that moment (address, MAC when the device is on the plant network, connected since), named from the workspace's device list when the device is in it. RDS has no sign-in per person, so the answer is a device or a short list of devices, not a login. Needs an AMR Health server set for this workspace and the scene recorder running on the fleet manager.",
		Params: obj(`"days":{"type":"integer","description":"how many days back (default 30)"}`),
		Run: func(c *Ctx, args json.RawMessage) (*Result, error) {
			var p struct{ Days int }
			if err := parse(args, &p); err != nil {
				return nil, err
			}
			if p.Days <= 0 {
				p.Days = 30
			}
			site := c.App.Site()
			if site.HealthURL == "" {
				return nil, fmt.Errorf("no AMR Health server is set for this workspace; enter its address in History sources")
			}
			h := fleet.Health{URL: site.HealthURL, Plant: site.Plant, Insecure: site.HealthInsecure}
			all, err := h.ScenePushes(c, 300)
			if err != nil {
				return nil, err
			}
			events, _ := h.MapEvents(c) // extra detail only; the list stands without it
			txt, shown := pushText(all, events, c.App.devices(), p.Days, time.Now())
			return &Result{Summary: txt, Data: map[string]any{"pushes": shown, "days": p.Days}}, nil
		}})
}

// pushText writes the answer. It is separate from the tool so a test can run it on a recorded reply.
func pushText(all []fleet.ScenePush, events []fleet.MapEvent, devs []Device, days int, now time.Time) (string, []fleet.ScenePush) {
	var b strings.Builder
	from := now.AddDate(0, 0, -days)
	shown := []fleet.ScenePush{}
	for _, p := range all {
		if p.At.After(from) {
			shown = append(shown, p)
		}
	}
	if len(all) == 0 {
		b.WriteString("No map push is on record.\nAMR Health has no line from the scene recorder. Either the recorder is not installed on this plant's fleet manager, or AMR Health does not collect that server's journal.\n")
		return b.String(), shown
	}
	fmt.Fprintf(&b, "Map pushes to the fleet manager in the last %d days: %d", days, len(shown))
	if len(shown) == 0 {
		fmt.Fprintf(&b, "\nThe last one on record was %s.\n", all[0].At.Format("2006-01-02 15:04"))
		return b.String(), shown
	}
	fmt.Fprintf(&b, "  (%s)\n", shown[0].Server)
	b.WriteString("RDS has no sign-in per person. \"Who\" is the device that was connected to the fleet manager when the map file changed. Times are plant time.\n")
	if len(devs) == 0 {
		b.WriteString("No device list yet: put " + devicesFile + " in the workspace folder to see names and owners (see KB-11).\n")
	}

	name := func(d fleet.PushDevice) string {
		if n := deviceName(devs, d); n != "" {
			return n
		}
		return "not in the device list"
	}
	line := func(d fleet.PushDevice) string {
		mac := "MAC not visible (other network or VPN)"
		if d.MAC != "" {
			mac = "MAC " + d.MAC
		}
		when := ""
		switch {
		case d.Left != "":
			when = ", left " + d.Left
		case d.Since != "":
			when = ", connected since " + d.Since
		}
		return fmt.Sprintf("%-15s %s%s  ->  %s", d.IP, mac, when, name(d))
	}
	type tally struct {
		d            fleet.PushDevice
		alone, among int
		last         time.Time
	}
	by := map[string]*tally{}
	for _, p := range shown {
		fmt.Fprintf(&b, "\n%s", p.At.Format("2006-01-02 15:04:05"))
		for _, e := range events {
			if e.Kind == "map_pushed" && e.At.Sub(p.At) > -3*time.Minute && e.At.Sub(p.At) < 3*time.Minute {
				fmt.Fprintf(&b, "   map %s, sent on to the robots", e.Map)
				break
			}
		}
		b.WriteString("\n")
		switch n := len(p.Candidates); {
		case n == 1:
			b.WriteString("  Sent by:  " + line(p.Candidates[0]) + "\n")
		case n > 1:
			fmt.Fprintf(&b, "  One of these %d devices:\n", n)
			for _, d := range p.Candidates {
				b.WriteString("    " + line(d) + "\n")
			}
		case p.Desktop != "":
			b.WriteString("  From a remote desktop session on the fleet manager: " + p.Desktop + "\n")
		default:
			b.WriteString("  No device was connected: done on the fleet manager itself (its own screen or the server console).\n")
		}
		for _, d := range p.Candidates {
			k := d.MAC
			if k == "" {
				k = d.IP
			}
			t := by[k]
			if t == nil {
				t = &tally{d: d, last: p.At}
				by[k] = t
			}
			if len(p.Candidates) == 1 {
				t.alone++
			} else {
				t.among++
			}
		}
	}

	var ts []*tally
	for _, t := range by {
		ts = append(ts, t)
	}
	sort.Slice(ts, func(i, j int) bool {
		if ts[i].alone+ts[i].among != ts[j].alone+ts[j].among {
			return ts[i].alone+ts[i].among > ts[j].alone+ts[j].among
		}
		return ts[i].d.IP < ts[j].d.IP
	})
	b.WriteString("\nDevices seen at these pushes, most often first:\n")
	for i, t := range ts {
		if i == 12 {
			fmt.Fprintf(&b, "  ... and %d more\n", len(ts)-i)
			break
		}
		id := t.d.IP
		if t.d.MAC != "" {
			id = "MAC " + t.d.MAC + " (address changes; last " + t.d.IP + ")"
		}
		fmt.Fprintf(&b, "  %d pushes (%d as the only device)  %s  ->  %s\n", t.alone+t.among, t.alone, id, name(t.d))
	}
	b.WriteString("\nA MAC stays with a device; an address can change from day to day. Give IT the MAC (or the address and time) to learn the device name and who it belongs to.\n")
	return b.String(), shown
}
