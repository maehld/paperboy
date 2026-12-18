package main

import (
	"math"
	"strconv"
	"strings"

	"github.com/maehld/paperboy/sdk/plugin"
)

// point is a WGS84 coordinate from EFA: latitude and longitude in degrees.
type point struct {
	Lat, Lon float64
}

func pointFrom(coord []float64) (point, bool) {
	if len(coord) < 2 {
		return point{}, false
	}
	return point{Lat: coord[0], Lon: coord[1]}, true
}

// direction is one platform group of a stop with its description. The key is
// the platform id (or a fallback built from the platform properties); the
// label is what the widget and the editors show.
type direction struct {
	Key      string
	Label    string
	Platform string
}

// compass8 maps a bearing in degrees to the short German 8-sector compass
// name: N, NO, O, SO, S, SW, W, NW.
func compass8(deg float64) string {
	names := [...]string{"N", "NO", "O", "SO", "S", "SW", "W", "NW"}
	deg = math.Mod(deg, 360)
	if deg < 0 {
		deg += 360
	}
	return names[int(math.Floor((deg+22.5)/45))%len(names)]
}

// distanceKm is the great-circle distance between two coordinates.
func distanceKm(a, b point) float64 {
	const earthKm = 6371.0
	lat1, lat2 := a.Lat*math.Pi/180, b.Lat*math.Pi/180
	dLat := (b.Lat - a.Lat) * math.Pi / 180
	dLon := (b.Lon - a.Lon) * math.Pi / 180
	h := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1)*math.Cos(lat2)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return earthKm * 2 * math.Asin(math.Sqrt(min(1, h)))
}

// bearingDeg is the initial bearing from a to b in degrees, 0 = north.
func bearingDeg(a, b point) float64 {
	lat1, lat2 := a.Lat*math.Pi/180, b.Lat*math.Pi/180
	dLon := (b.Lon - a.Lon) * math.Pi / 180
	y := math.Sin(dLon) * math.Cos(lat2)
	x := math.Cos(lat1)*math.Sin(lat2) - math.Sin(lat1)*math.Cos(lat2)*math.Cos(dLon)
	return math.Mod(math.Atan2(y, x)*180/math.Pi+360, 360)
}

type localityInfo struct {
	name     string // EFA's spelling
	dist     float64
	coord    point
	hasCoord bool
}

type directionGroup struct {
	key        string
	platform   string
	localities map[string]localityInfo
}

// deriveDirections groups departures by platform and builds one description
// per group. A locality qualifies only when exactly one group serves it; the
// farthest qualifying locality names the group, followed by the 8-sector
// compass direction. Without a qualifying locality, or with only one group,
// the stop name is the fallback description.
func deriveDirections(deps []departure, stopCoord point, hasStopCoord bool, stopName string) []direction {
	var order []string
	groups := map[string]*directionGroup{}
	for _, d := range deps {
		key := d.PlatformKey
		g := groups[key]
		if g == nil {
			g = &directionGroup{key: key, platform: d.PlatformName, localities: map[string]localityInfo{}}
			groups[key] = g
			order = append(order, key)
		}
		if g.platform == "" {
			g.platform = d.PlatformName
		}
		loc := strings.TrimSpace(d.DestinationLocality)
		if loc == "" {
			continue
		}
		nk := strings.ToLower(loc)
		dist := -1.0
		if hasStopCoord && d.HasDestinationCoord {
			dist = distanceKm(stopCoord, d.DestinationCoord)
		}
		cur, ok := g.localities[nk]
		if !ok || (dist >= 0 && dist > cur.dist) || (cur.dist < 0 && d.HasDestinationCoord) {
			g.localities[nk] = localityInfo{name: loc, dist: dist, coord: d.DestinationCoord, hasCoord: d.HasDestinationCoord}
		}
	}

	// Count in how many platform groups each locality occurs.
	uses := map[string]int{}
	for _, g := range groups {
		for nk := range g.localities {
			uses[nk]++
		}
	}

	raw := make([]string, len(order))
	counts := map[string]int{}
	for i, key := range order {
		g := groups[key]
		label := ""
		if len(order) > 1 {
			best, found := localityInfo{}, false
			for nk, info := range g.localities {
				if uses[nk] != 1 || !info.hasCoord {
					continue
				}
				if !found {
					best, found = info, true
					continue
				}
				if hasStopCoord {
					if info.dist > best.dist || (info.dist == best.dist && info.name < best.name) {
						best = info
					}
				} else if info.name < best.name {
					best = info
				}
			}
			if found {
				label = best.name
				if hasStopCoord {
					label += " (" + compass8(bearingDeg(stopCoord, best.coord)) + ")"
				}
			}
		}
		if label == "" {
			label = strings.TrimSpace(stopName)
			if label == "" {
				label = g.platform
			}
		}
		raw[i] = label
		counts[label]++
	}

	out := make([]direction, 0, len(order))
	taken := map[string]bool{}
	for i, key := range order {
		g := groups[key]
		label := raw[i]
		if counts[label] > 1 {
			// Keep fallback labels distinct when several groups share the same
			// stop name: add the platform name or key.
			base := label
			suffix := strings.TrimSpace(g.platform)
			if suffix == "" {
				suffix = key
			}
			if suffix != "" {
				label = base + " (" + suffix + ")"
			}
			for n := 2; taken[label]; n++ {
				label = base + " (" + suffix + " " + strconv.Itoa(n) + ")"
			}
		}
		taken[label] = true
		out = append(out, direction{Key: key, Label: label, Platform: g.platform})
	}
	return out
}

// directionSelection reads the direction argument and returns the selected
// labels in their given order. An empty result means all directions. Unknown
// labels fail loudly.
func directionSelection(w plugin.WidgetRequest, dirs []direction) ([]string, error) {
	return parseDirectionSelection(w.Arg().Strings("direction"), dirs)
}

// parseDirectionSelection cleans the direction labels and checks them against
// the known descriptions. An empty result means all directions.
func parseDirectionSelection(raw []string, dirs []direction) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	known := make(map[string]bool, len(dirs))
	for _, d := range dirs {
		known[d.Label] = true
	}
	var out []string
	seen := map[string]bool{}
	for _, label := range raw {
		label = strings.TrimSpace(label)
		if label == "" || seen[label] {
			continue
		}
		if !known[label] {
			names := make([]string, 0, len(dirs))
			for _, d := range dirs {
				names = append(names, d.Label)
			}
			return nil, errUnknownDirection(label, names)
		}
		seen[label] = true
		out = append(out, label)
	}
	return out, nil
}

type directionError struct {
	label string
	known []string
}

func (e directionError) Error() string {
	if len(e.known) == 0 {
		return "direction: " + e.label + " is not available at this stop"
	}
	return "direction: " + e.label + " is not one of " + strings.Join(e.known, ", ")
}

func errUnknownDirection(label string, known []string) error {
	return directionError{label: label, known: known}
}
