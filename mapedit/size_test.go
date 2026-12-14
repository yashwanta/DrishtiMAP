package mapedit

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"drishtimap/smap"
)

// The verdict rests on two real maps: one that runs on a fleet and one a robot refused.
func TestSizeLevel(t *testing.T) {
	for _, c := range []struct {
		dots int
		want string
	}{
		{SizeWorksDots, "ok"},
		{600000, "ok"},
		{1000000, "unknown"},
		{SizeRefusedDots, "too_large"}, // the map refused with {40052}
		{3000000, "too_large"},
	} {
		if got := SizeLevel(c.dots); got != c.want {
			t.Errorf("%d dots: %s, want %s", c.dots, got, c.want)
		}
	}
}

// The reference plant's fleet map is the "works" anchor: the report must say so and must not
// call it dense or send the user off to erase anything.
func TestSizeReferenceMap(t *testing.T) {
	ws := os.Getenv("DRISHTI_WS")
	if ws == "" {
		t.Skip("DRISHTI_WS not set")
	}
	m, err := smap.Load(filepath.Join(ws, "maps", refName("live_421395c7.smap")))
	if err != nil {
		t.Skip(err)
	}
	s := MeasureSize(m)
	if s.Dots != SizeWorksDots {
		t.Errorf("dots %d, want %d", s.Dots, SizeWorksDots)
	}
	if s.Level != "ok" || s.Dense {
		t.Errorf("level %s dense %v, want ok and not dense", s.Level, s.Dense)
	}
	if d := s.PerBoxM2 - SizeWorksPerM2; d > 0.1 || d < -0.1 {
		t.Errorf("density %.2f, want %.1f", s.PerBoxM2, SizeWorksPerM2)
	}
	sum := 0
	for _, h := range s.Hot {
		sum += h.Dots
	}
	if sum != s.Dots {
		t.Errorf("the 10 m squares hold %d dots, the map has %d", sum, s.Dots)
	}
	if s.Alone > s.Dots || s.At5cm > s.Dots || s.Same >= s.Dots || s.OverHot != 0 {
		t.Errorf("a part is larger than the whole: %+v", s)
	}
	txt := s.Text("live", 5)
	if !strings.Contains(txt, "VERDICT: the size is fine") || !strings.Contains(txt, "Nothing: size is not this map's problem") {
		t.Errorf("report on the map that works:\n%s", txt)
	}
	t.Log("\n" + txt)
}

// Size figures of every real map under DRISHTI_MAPDIRS, to see the range real maps cover.
func TestSizeAllRealMaps(t *testing.T) {
	dirs := os.Getenv("DRISHTI_MAPDIRS")
	if dirs == "" {
		t.Skip("DRISHTI_MAPDIRS not set")
	}
	for _, d := range strings.Split(dirs, ";") {
		filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() || !strings.HasSuffix(strings.ToLower(p), ".smap") {
				return nil
			}
			m, err := smap.Load(p)
			if err != nil {
				return nil
			}
			s := MeasureSize(m)
			if s.Dots > 0 && (s.Alone > s.Dots || s.At5cm > s.Dots || s.Level != "ok" || s.Dense) {
				t.Errorf("%s: a real map that loads on a robot must be ok and not dense: %+v", p, s)
			}
			t.Logf("%-60s %s | %s | mapped %2.0f%% perMapped %3.0f alone %4.1f%% same %2.0f%% at5cm %2.0f%% | %s", filepath.Base(p), s.Level, s.Headline(),
				100*s.MappedArea/s.BoxArea, s.PerMapM2, pct(s.Alone, s.Dots), pct(s.Same, s.Dots), pct(s.At5cm, s.Dots), map[bool]string{true: "DENSE", false: ""}[s.Dense])
			return nil
		})
	}
}
