package mapedit

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"drishtimap/smap"
)

// Real maps anchor the size verdict. There is no published limit, so the report compares with
// these instead of inventing a number. The "works" figures were measured on 27 real map files
// of two plants (go test ./mapedit -run TestSizeAllRealMaps).
const (
	// SizeWorksDots: the reference plant's fleet map (20,000 m2 bounding box, 11.8 MB).
	SizeWorksDots = 422207
	// SizeHeldDots: the largest map found stored on a robot (another plant, 38,600 m2, 18 MB).
	SizeHeldDots = 616232
	// SizeRefusedDots: a 13,300 m2 map that a robot (firmware 2.4.2.22) refused on Push Map with
	// "{40052} map is too large", and that made RoboShop fail on Save.
	SizeRefusedDots = 2050784
	// Figures of the reference plant's fleet map, shown beside every report.
	SizeWorksPerM2    = 21.1  // wall dots per m2 of bounding box; real maps: 10 to 23; the refused map: 154
	SizeWorksPerMapM2 = 111.0 // wall dots per 1 m square that holds dots
	SizeWorksHot      = 17667 // wall dots in its fullest 10 m square
)

// HotSquare is one 10 m square of the map and the wall dots inside it.
type HotSquare struct {
	X0    float64 `json:"x0"`
	Y0    float64 `json:"y0"`
	X1    float64 `json:"x1"`
	Y1    float64 `json:"y1"`
	Dots  int     `json:"dots"`
	Share float64 `json:"share"` // percent of all wall dots
	Near  string  `json:"near,omitempty"`
}

// Size is the answer to "is this map too large, and where are its dots".
type Size struct {
	Dots       int         `json:"dots"`
	Rssi       int         `json:"reflectionPoints"`
	FileMB     float64     `json:"fileMB"`
	Resolution float64     `json:"resolution"`
	Width      float64     `json:"width"`
	Height     float64     `json:"height"`
	BoxArea    float64     `json:"boxArea"`    // width x height, what RoboShop shows as Area
	MappedArea float64     `json:"mappedArea"` // 1 m squares that hold at least one dot
	PerBoxM2   float64     `json:"perBoxM2"`
	PerMapM2   float64     `json:"perMappedM2"`
	Same       int         `json:"samePlace"` // dots that share a resolution cell with an earlier dot
	At5cm      int         `json:"at5cm"`     // dots left when only one is kept per 5 cm cell
	Alone      int         `json:"alone"`     // dots with no other dot within 10 cm
	Hot        []HotSquare `json:"hot"`       // every 10 m square that holds dots, fullest first
	OverHot    int         `json:"overHot"`   // squares fuller than the fullest square of the map that works
	OverDots   int         `json:"overDots"`  // dots in those squares above that figure
	Level      string      `json:"level"`     // ok | unknown | too_large
	Dense      bool        `json:"dense"`
}

type cell32 struct{ x, y int32 }

func sizeCell(p smap.Pt, size float64) cell32 {
	return cell32{int32(math.Floor(p.X / size)), int32(math.Floor(p.Y / size))}
}

// SizeLevel judges a number of wall dots against the known maps.
func SizeLevel(dots int) string {
	switch {
	case dots >= SizeRefusedDots*95/100:
		return "too_large"
	case dots <= SizeHeldDots:
		return "ok"
	}
	return "unknown"
}

// MeasureSize counts the wall dots of a map, how tightly they are packed and where they are.
func MeasureSize(m *smap.Map) Size {
	w := m.Walls()
	mn, mx := m.Bounds()
	s := Size{Dots: len(w), Rssi: len(m.Root.A("rssiPosList")), FileMB: math.Round(float64(m.Size)/1e4) / 100,
		Resolution: m.Root.O("header").F("resolution"), Width: mx.X - mn.X, Height: mx.Y - mn.Y, Hot: []HotSquare{}}
	s.BoxArea = s.Width * s.Height
	s.Level = SizeLevel(s.Dots)
	if len(w) == 0 {
		return s
	}
	res := s.Resolution
	if res <= 0 {
		res = 0.02
	}
	fine := make(map[cell32]struct{}, len(w))
	c5 := make(map[cell32]struct{}, len(w)/2)
	c10 := make(map[cell32][]int32, len(w)/2)
	m1 := map[cell32]struct{}{}
	hot := map[cell32]int{}
	for i, p := range w {
		k := sizeCell(p, res)
		if _, ok := fine[k]; ok {
			s.Same++
		} else {
			fine[k] = struct{}{}
		}
		c5[sizeCell(p, 0.05)] = struct{}{}
		k10 := sizeCell(p, 0.1)
		c10[k10] = append(c10[k10], int32(i))
		m1[sizeCell(p, 1)] = struct{}{}
		hot[sizeCell(p, 10)]++
	}
	s.At5cm = len(c5)
	s.MappedArea = float64(len(m1))
	s.PerBoxM2 = float64(s.Dots) / math.Max(s.BoxArea, 1)
	s.PerMapM2 = float64(s.Dots) / s.MappedArea
	for k, idx := range c10 {
		for _, i := range idx {
			p, alone := w[i], true
		look:
			for dx := int32(-1); dx <= 1; dx++ {
				for dy := int32(-1); dy <= 1; dy++ {
					for _, j := range c10[cell32{k.x + dx, k.y + dy}] {
						if j != i && math.Hypot(w[j].X-p.X, w[j].Y-p.Y) <= 0.1 {
							alone = false
							break look
						}
					}
				}
			}
			if alone {
				s.Alone++
			}
		}
	}
	sts := m.Stations()
	for k, n := range hot {
		h := HotSquare{X0: float64(k.x) * 10, Y0: float64(k.y) * 10, X1: float64(k.x)*10 + 10, Y1: float64(k.y)*10 + 10, Dots: n,
			Share: math.Round(1000*float64(n)/float64(s.Dots)) / 10}
		if len(sts) > 0 {
			h.Near = nearestStation(sts, smap.Pt{X: h.X0 + 5, Y: h.Y0 + 5})
		}
		if n > SizeWorksHot {
			s.OverHot++
			s.OverDots += n - SizeWorksHot
		}
		s.Hot = append(s.Hot, h)
	}
	sort.Slice(s.Hot, func(i, j int) bool {
		a, b := s.Hot[i], s.Hot[j]
		if a.Dots != b.Dots {
			return a.Dots > b.Dots
		}
		if a.X0 != b.X0 {
			return a.X0 < b.X0
		}
		return a.Y0 < b.Y0
	})
	s.Dense = s.PerBoxM2 > 3*SizeWorksPerM2
	return s
}

func thousands(n int) string {
	t := fmt.Sprint(n)
	for i := len(t) - 3; i > 0; i -= 3 {
		t = t[:i] + "," + t[i:]
	}
	return t
}

func pct(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return 100 * float64(a) / float64(b)
}

// Headline is the one-line size of a map, for comparing two maps.
func (s Size) Headline() string {
	return fmt.Sprintf("%s wall dots, %.1f MB, %.0f x %.0f m = %s m2, %.0f dots per m2", thousands(s.Dots), s.FileMB, s.Width, s.Height, thousands(int(math.Round(s.BoxArea))), s.PerBoxM2)
}

// Text is the size report in plain words. hot = how many 10 m squares to list.
func (s Size) Text(name string, hot int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "MAP SIZE of %s\n", name)
	switch s.Level {
	case "too_large":
		fmt.Fprintf(&b, "VERDICT: TOO LARGE. %s wall dots. A robot refused a map of %s dots with \"{40052} map is too large\" (firmware 2.4.2.22), and RoboShop failed to save it.\n", thousands(s.Dots), thousands(SizeRefusedDots))
	case "ok":
		fmt.Fprintf(&b, "VERDICT: the size is fine. %s wall dots; maps of up to %s dots are known to load on robots.\n", thousands(s.Dots), thousands(SizeHeldDots))
	default:
		fmt.Fprintf(&b, "VERDICT: NOT KNOWN. %s wall dots is more than the largest map known to load on a robot (%s) and less than one a robot refused (%s, error 40052). The limit itself is not published: ask the robot maker for the figure for your firmware, or try Push Map on ONE robot.\n",
			thousands(s.Dots), thousands(SizeHeldDots), thousands(SizeRefusedDots))
	}
	if s.Dots == 0 {
		return b.String()
	}
	fmt.Fprintf(&b, "\nfile %.1f MB, resolution %v m, reflection points %s\n", s.FileMB, s.Resolution, thousands(s.Rssi))
	fmt.Fprintf(&b, "area %.1f x %.1f m = %s m2 (bounding box: the Area that RoboShop shows)\n", s.Width, s.Height, thousands(int(math.Round(s.BoxArea))))
	b.WriteString("\nHOW TIGHTLY THE DOTS ARE PACKED                      this map    a map that works\n")
	fmt.Fprintf(&b, "  dots per m2 of bounding box                        %8.0f    %.0f (real maps: 10 to 23)\n", s.PerBoxM2, SizeWorksPerM2)
	fmt.Fprintf(&b, "  dots per 1 m square that holds any                 %8.0f    %.0f\n", s.PerMapM2, SizeWorksPerMapM2)
	fmt.Fprintf(&b, "  share of the bounding box that holds dots          %6.0f %%    19 %%\n", 100*s.MappedArea/math.Max(s.BoxArea, 1))
	fmt.Fprintf(&b, "  dots standing alone (none other within 10 cm)      %6.1f %%    0.3 %%\n", pct(s.Alone, s.Dots))
	fmt.Fprintf(&b, "  dots sharing a resolution cell with another dot    %6.0f %%    8 %%\n", pct(s.Same, s.Dots))
	fmt.Fprintf(&b, "  dots left with one per 5 cm cell                   %6.0f %%    32 %%\n", pct(s.At5cm, s.Dots))
	if s.Dense {
		fmt.Fprintf(&b, "  -> %.0f times as dense as a map that works. The dot count comes from what was kept in the map, not from the size of the floor.\n", s.PerBoxM2/SizeWorksPerM2)
	}
	if hot > 0 && len(s.Hot) > 0 {
		fmt.Fprintf(&b, "\nWHERE THE DOTS ARE (squares of 10 m, fullest first; %d squares hold dots)\n", len(s.Hot))
		sum, n := 0, 0
		for i, h := range s.Hot {
			if i >= hot {
				break
			}
			sum += h.Dots
			n++
			near := ""
			if h.Near != "" {
				near = "  near " + h.Near
			}
			fmt.Fprintf(&b, "  x %.0f..%.0f, y %.0f..%.0f: %s dots (%.1f %%)%s\n", h.X0, h.X1, h.Y0, h.Y1, thousands(h.Dots), h.Share, near)
		}
		fmt.Fprintf(&b, "  these %d squares hold %.0f %% of all dots\n", n, pct(sum, s.Dots))
		if s.OverHot > 0 {
			fmt.Fprintf(&b, "  %d squares are fuller than the fullest square of a map that works (%s dots). Bringing each down to that figure would remove %s dots (%.0f %%).\n",
				s.OverHot, thousands(SizeWorksHot), thousands(s.OverDots), pct(s.OverDots, s.Dots))
		}
	}
	b.WriteString("\nWHAT TO DO\n")
	if s.Level == "ok" && !s.Dense {
		b.WriteString("  Nothing: size is not this map's problem.\n")
	} else {
		b.WriteString("  1. In RoboShop, Edit Map: erase what is not fixed structure (pallets, rack contents, carts, parked vehicles), scatter on open floor, and everything outside the building. Start with the squares listed above.\n")
		b.WriteString("  2. If it is still too large: scan again with the area tidy and one pass per aisle.\n")
		b.WriteString("  3. Map stitching does NOT help: it joins maps into one, so the dot count goes up. Two separate maps with a map switch point are for a floor that is really too big.\n")
		b.WriteString("  This program has not seen which dots are clutter: a person decides what to erase. See KB-10.\n")
	}
	return b.String()
}
