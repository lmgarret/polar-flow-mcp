package trackprivacy

import (
	"reflect"
	"strings"
	"testing"
)

// specExample is the policy file from the design spec.
const specExample = `{
  "salt": "long-random-string",
  "zones": [
    { "name": "home", "around": { "lat": 46.5191, "lon": 6.6323 }, "radius_m": 500 },
    { "name": "work", "polygon": [[46.52, 6.56], [46.523, 6.56], [46.523, 6.566], [46.52, 6.566]] }
  ],
  "keep": [],
  "close_loop": true,
  "join_tolerance_m": 15,
  "max_extra_trim_m": 1000,
  "start_rounding_min": 0
}`

func TestLoadPolicyValid(t *testing.T) {
	p, err := LoadPolicy(strings.NewReader(specExample))
	if err != nil {
		t.Fatal(err)
	}
	zones := p.Zones()
	if len(zones) != 2 || zones[0].Name != "home" || zones[1].Name != "work" {
		t.Fatalf("zones = %+v", zones)
	}
	wantWork := Polygon{{46.52, 6.56}, {46.523, 6.56}, {46.523, 6.566}, {46.52, 6.566}}
	if !reflect.DeepEqual(zones[1].Polygon, wantWork) {
		t.Errorf("work polygon = %v", zones[1].Polygon)
	}
	home := LatLon{46.5191, 6.6323}
	if !reflect.DeepEqual(zones[0].Polygon, mustDerive(t, "long-random-string", "home", home, 500)) {
		t.Error("home polygon is not the derived one")
	}
	assertOptions(t, p, map[string]bool{}, true)
}

func TestLoadPolicyDefaults(t *testing.T) {
	p, err := LoadPolicy(strings.NewReader(`{"zones": [{"name": "w", "polygon": [[0,0],[0,1],[1,1]]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	assertOptions(t, p, map[string]bool{"elevation": true}, true)

	p, err = LoadPolicy(strings.NewReader(`{"zones": [], "keep": ["hr", "power"], "close_loop": false, "allow_no_zones": true}`))
	if err != nil {
		t.Fatal(err)
	}
	assertOptions(t, p, map[string]bool{"hr": true, "power": true}, false)
}

// assertOptions checks keep and close_loop, and that the numeric options hold
// their defaults (the spec example sets them to the default values).
func assertOptions(t *testing.T, p *Policy, keep map[string]bool, closeLoop bool) {
	t.Helper()
	if !reflect.DeepEqual(p.keep, keep) {
		t.Errorf("keep = %v, want %v", p.keep, keep)
	}
	if p.closeLoop != closeLoop {
		t.Errorf("closeLoop = %v, want %v", p.closeLoop, closeLoop)
	}
	if p.joinToleranceM != 15 || p.maxExtraTrimM != 1000 || p.startRoundingMin != 0 {
		t.Errorf("numeric options = %v, %v, %v; want 15, 1000, 0",
			p.joinToleranceM, p.maxExtraTrimM, p.startRoundingMin)
	}
}

func TestLoadPolicyErrors(t *testing.T) {
	const poly = `"polygon": [[0,0],[0,1],[1,1]]`
	const around = `"around": {"lat": 46.5, "lon": 6.6}, "radius_m": 500`
	withZones := func(extra string) string {
		return `{"zones": [{"name": "z", ` + poly + `}]` + extra + `}`
	}
	for _, tc := range []struct {
		name, in, want string // want "" = valid
	}{
		{"missing zones", `{}`, "zones"},
		{"empty zones", `{"zones": []}`, "allow_no_zones"},
		{"empty zones allowed", `{"zones": [], "allow_no_zones": true}`, ""},
		{"unknown key", withZones(`, "foo": 1`), "foo"},
		{"around and polygon", `{"salt": "s", "zones": [{"name": "z", ` + around + `, ` + poly + `}]}`, "zones[0]"},
		{"neither", `{"zones": [{"name": "z"}]}`, "zones[0]"},
		{"no salt", `{"zones": [{"name": "z", ` + around + `}]}`, "salt"},
		{"radius 0", `{"salt": "s", "zones": [{"name": "z", "around": {"lat": 46.5, "lon": 6.6}, "radius_m": 0}]}`, "radius_m"},
		{"radius 20001", `{"salt": "s", "zones": [{"name": "z", "around": {"lat": 46.5, "lon": 6.6}, "radius_m": 20001}]}`, "radius_m"},
		{"radius missing", `{"salt": "s", "zones": [{"name": "z", "around": {"lat": 46.5, "lon": 6.6}}]}`, "radius_m"},
		{"radius with polygon", `{"zones": [{"name": "z", "radius_m": 500, ` + poly + `}]}`, "radius_m"},
		{"lat 91", `{"salt": "s", "zones": [{"name": "z", "around": {"lat": 91, "lon": 6.6}, "radius_m": 500}]}`, "lat"},
		{"lon 181", `{"salt": "s", "zones": [{"name": "z", "around": {"lat": 46.5, "lon": 181}, "radius_m": 500}]}`, "lon"},
		{"lat missing", `{"salt": "s", "zones": [{"name": "z", "around": {"lon": 6.6}, "radius_m": 500}]}`, "lat"},
		{"polygon 2 vertices", `{"zones": [{"name": "z", "polygon": [[0,0],[0,1]]}]}`, "polygon"},
		{"polygon vertex not a pair", `{"zones": [{"name": "z", "polygon": [[46.5],[0,1],[1,1]]}]}`, "polygon"},
		{"polygon vertex lat 91", `{"zones": [{"name": "z", "polygon": [[91,0],[0,1],[1,1]]}]}`, "polygon"},
		{"polygon collinear", `{"zones": [{"name": "z", "polygon": [[0,0],[0,1],[0,2]]}]}`, "polygon"},
		{"polygon edges cross", `{"zones": [{"name": "z", "polygon": [[46.52,6.56],[46.523,6.567],[46.5235,6.5595],[46.5198,6.566]]}]}`, "zones[0].polygon: edges cross"},
		{"polygon repeated vertex", `{"zones": [{"name": "z", "polygon": [[0,0],[0,1],[0,1],[1,1]]}]}`, "zones[0].polygon: edges cross"},
		{"around lat 85", `{"salt": "s", "zones": [{"name": "z", "around": {"lat": 85, "lon": 6.6}, "radius_m": 20000}]}`, ""},
		{"around lat -85", `{"salt": "s", "zones": [{"name": "z", "around": {"lat": -85, "lon": 6.6}, "radius_m": 20000}]}`, ""},
		{"around lat 85.01", `{"salt": "s", "zones": [{"name": "z", "around": {"lat": 85.01, "lon": 6.6}, "radius_m": 500}]}`, "zones[0].around.lat"},
		{"around lat -89.99", `{"salt": "s", "zones": [{"name": "z", "around": {"lat": -89.99, "lon": 6.6}, "radius_m": 500}]}`, "zones[0].around.lat"},
		{"around lat 90", `{"salt": "s", "zones": [{"name": "z", "around": {"lat": 90, "lon": 6.6}, "radius_m": 500}]}`, "zones[0].around.lat"},
		{"around crosses +180", `{"salt": "s", "zones": [{"name": "z", "around": {"lat": -16.8, "lon": 179.995}, "radius_m": 2000}]}`, "zones[0].around: "},
		{"around crosses -180", `{"salt": "s", "zones": [{"name": "z", "around": {"lat": 65.5, "lon": -179.9}, "radius_m": 5000}]}`, "zones[0].around: "},
		{"around on 180", `{"salt": "s", "zones": [{"name": "z", "around": {"lat": 0, "lon": 180}, "radius_m": 50}]}`, "zones[0].around: "},
		{"around near 180 but clear", `{"salt": "s", "zones": [{"name": "z", "around": {"lat": -16.8, "lon": 179.9}, "radius_m": 2000}]}`, ""},
		{"duplicate name", `{"zones": [{"name": "home", ` + poly + `}, {"name": "home", ` + poly + `}]}`, "home"},
		{"empty name", `{"zones": [{"name": "", ` + poly + `}]}`, "name"},
		{"missing name", `{"zones": [{` + poly + `}]}`, "name"},
		{"keep unknown", withZones(`, "keep": ["heartrate"]`), "heartrate"},
		{"join_tolerance_m 4", withZones(`, "join_tolerance_m": 4`), "join_tolerance_m"},
		{"join_tolerance_m 51", withZones(`, "join_tolerance_m": 51`), "join_tolerance_m"},
		{"max_extra_trim_m -1", withZones(`, "max_extra_trim_m": -1`), "max_extra_trim_m"},
		{"max_extra_trim_m 5001", withZones(`, "max_extra_trim_m": 5001`), "max_extra_trim_m"},
		{"start_rounding_min -1", withZones(`, "start_rounding_min": -1`), "start_rounding_min"},
		{"start_rounding_min 1441", withZones(`, "start_rounding_min": 1441`), "start_rounding_min"},
		{"trailing object", withZones(``) + ` {}`, "trailing"},
		{"trailing garbage", withZones(``) + ` x`, "trailing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := LoadPolicy(strings.NewReader(tc.in))
			if tc.want == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("no error, want one containing %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not contain %q", err, tc.want)
			}
		})
	}
}

// TestLoadPolicyErrorsOmitCoordinates keeps protected positions out of error
// text, which may end up in logs or chat.
func TestLoadPolicyErrorsOmitCoordinates(t *testing.T) {
	for _, tc := range []struct {
		in     string
		coords []string
	}{
		{`{"zones": [{"name": "z", "around": {"lat": 46.5191, "lon": 6.6323}, "radius_m": 500}]}`, []string{"46.5191", "6.632"}},
		{`{"salt": "s", "zones": [{"name": "z", "around": {"lat": 46.5191, "lon": 6.6323}, "radius_m": 3}]}`, []string{"46.5191", "6.632"}},
		{`{"zones": [{"name": "z", "polygon": [[46.5191, 6.6323], [46.5191, 6.6324]]}]}`, []string{"46.5191", "6.632"}},
		{`{"zones": [{"name": "z", "polygon": [[46.5191, 6.6323], [46.5191, 6.6324], [46.5191, 6.6325]]}]}`, []string{"46.5191", "6.632"}},
		{`{"zones": [{"name": "z", "polygon": [[46.52,6.56],[46.523,6.567],[46.5235,6.5595],[46.5198,6.566]]}]}`, []string{"46.52", "6.56", "6.5595"}},
		{`{"salt": "s", "zones": [{"name": "z", "around": {"lat": 89.9917, "lon": 6.6323}, "radius_m": 500}]}`, []string{"89.99", "6.632"}},
		{`{"salt": "s", "zones": [{"name": "z", "around": {"lat": -16.8123, "lon": 179.9951}, "radius_m": 2000}]}`, []string{"16.81", "179.99"}},
	} {
		_, err := LoadPolicy(strings.NewReader(tc.in))
		if err == nil {
			t.Fatalf("no error for %s", tc.in)
		}
		for _, c := range tc.coords {
			if strings.Contains(err.Error(), c) {
				t.Errorf("error leaks coordinate %s: %v", c, err)
			}
		}
	}
}
