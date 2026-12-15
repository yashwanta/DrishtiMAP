package fleet

import (
	"context"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Who pushed the map to the fleet manager.
//
// RDS keeps the time and fingerprint of every scene upload, but no user. A small read-only
// recorder on the fleet manager writes one journal line each time the scene file changes, with
// every device that was connected to the fleet manager at that moment. AMR Health collects those
// lines; this file reads them from AMR Health and takes them apart. Nothing is asked of the fleet
// manager itself.

// PushDevice is one device that was connected to the fleet manager when the map changed.
type PushDevice struct {
	IP    string `json:"ip"`
	MAC   string `json:"mac,omitempty"`   // empty when the device is on another network (the recorder cannot see it)
	Ports string `json:"ports,omitempty"` // fleet manager ports it was connected to
	Since string `json:"since,omitempty"` // connected since, HH:MM:SS plant time
	Left  string `json:"left,omitempty"`  // left at, HH:MM:SS plant time (it had gone just before the push)
	Label string `json:"label,omitempty"` // a known server (never the sender)
}

// ScenePush is one upload of the map (scene) to the fleet manager.
type ScenePush struct {
	At         time.Time    `json:"at"`
	Server     string       `json:"server"`
	Verdict    string       `json:"verdict"` // the recorder's own word, for example rds-network-client
	Candidates []PushDevice `json:"candidates"`
	Servers    []PushDevice `json:"servers,omitempty"` // known servers connected at that moment
	Desktop    string       `json:"desktop,omitempty"` // remote desktop clients on the fleet manager
	MD5        string       `json:"md5,omitempty"`
	PrevMD5    string       `json:"previousMd5,omitempty"`
}

const sceneMark = "DRISHTI-SCENE map-push "

// ParseScenePush reads one recorder line. ok is false for any other line.
func ParseScenePush(raw string) (ScenePush, bool) {
	i := strings.Index(raw, sceneMark)
	if i < 0 {
		return ScenePush{}, false
	}
	f := map[string]string{}
	for _, kv := range strings.Fields(raw[i+len(sceneMark):]) {
		if k, v, ok := strings.Cut(kv, "="); ok {
			f[k] = v
		}
	}
	at, err := time.Parse(time.RFC3339, f["at"])
	if err != nil {
		return ScenePush{}, false
	}
	p := ScenePush{At: at, Verdict: f["who"], MD5: f["md5"], PrevMD5: f["previous_md5"], Candidates: []PushDevice{}}
	if d := f["connected"]; d != "" && d != "none" {
		p.Desktop = d
	}
	seen := map[string]*PushDevice{}
	var order []string
	add := func(list string, left bool) {
		for _, e := range strings.Split(list, ",") {
			part := strings.Split(e, "/")
			if len(part) < 2 || e == "none" {
				continue
			}
			d := seen[part[0]]
			if d == nil {
				d = &PushDevice{IP: part[0]}
				seen[part[0]] = d
				order = append(order, part[0])
			}
			if strings.Count(part[1], ":") == 5 {
				d.MAC = strings.ToLower(part[1])
			}
			for _, x := range part[2:] {
				switch {
				case strings.HasPrefix(x, "since-"):
					d.Since = clock(strings.TrimPrefix(x, "since-"))
				case strings.HasPrefix(x, "left-"):
					if left {
						d.Left = clock(strings.TrimPrefix(x, "left-"))
					}
				case x != "" && x[0] >= '0' && x[0] <= '9':
					if d.Ports == "" {
						d.Ports = x
					}
				case x != "":
					d.Label = x
				}
			}
		}
	}
	add(f["rds_clients"], false)
	add(f["rds_left_recently"], true)

	var cand []string
	switch {
	case f["candidates"] != "" && f["candidates"] != "none":
		cand = strings.Split(f["candidates"], ",")
	case f["client"] != "" && f["client"] != "none":
		cand = []string{f["client"]}
		if seen[f["client"]] == nil {
			seen[f["client"]] = &PushDevice{IP: f["client"]}
		}
		if strings.Count(f["mac"], ":") == 5 {
			seen[f["client"]].MAC = strings.ToLower(f["mac"])
		}
	}
	isCand := map[string]bool{}
	for _, ip := range cand {
		isCand[ip] = true
		if d := seen[ip]; d != nil {
			p.Candidates = append(p.Candidates, *d)
		} else {
			p.Candidates = append(p.Candidates, PushDevice{IP: ip})
		}
	}
	for _, ip := range order {
		if d := seen[ip]; !isCand[ip] && d.Label != "" {
			p.Servers = append(p.Servers, *d)
		}
	}
	return p, true
}

// clock turns 07:06:16-0600 into 07:06:16.
func clock(s string) string {
	if len(s) >= 8 {
		return s[:8]
	}
	return s
}

// ScenePushes lists the map uploads the recorder logged, newest first.
func (h Health) ScenePushes(ctx context.Context, limit int) ([]ScenePush, error) {
	if limit <= 0 || limit > 1000 {
		limit = 300
	}
	q := url.Values{"event_type": {"rds_map_update"}, "source": {"journald_amr"}, "q": {"DRISHTI-SCENE"}, "limit": {itoa(limit)}}
	var rows []struct {
		Raw    string `json:"raw_line"`
		Server string `json:"server_name"`
	}
	if err := h.getOpen(ctx, "/api/logs", q, &rows); err != nil {
		return nil, err
	}
	out := []ScenePush{}
	seen := map[string]bool{}
	for _, r := range rows {
		p, ok := ParseScenePush(r.Raw)
		if !ok {
			continue
		}
		key := p.At.UTC().Format(time.RFC3339) + p.MD5
		if seen[key] {
			continue
		}
		seen[key] = true
		p.Server = r.Server
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out, nil
}

// MapEvents lists what AMR Health noticed about the fleet map (pushes to robots, new versions).
func (h Health) MapEvents(ctx context.Context) ([]MapEvent, error) {
	q := url.Values{"limit": {"500"}}
	if h.Plant != "" {
		q.Set("plant", h.Plant)
	}
	var out struct {
		Events []MapEvent `json:"events"`
	}
	err := h.getOpen(ctx, "/api/amr/map-events", q, &out)
	return out.Events, err
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}
