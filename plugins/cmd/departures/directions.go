package main

import (
	"math"
	"strconv"
	"strings"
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
	Platform string
	Only     string // display stop name of the label source
	Locality string // display locality of the label source
	Raw      string // fixed label when Only is empty
	Suffix   string // platform suffix for colliding labels
	Label    string
}

// labelFor builds the direction label with a place format.
func (d direction) labelFor(mode string) string {
	base := d.Raw
	if d.Only != "" {
		base = formatPlace(d.Only, d.Locality, mode)
	}
	if base == "" {
		base = d.Platform
	}
	if d.Suffix != "" {
		base += " (" + d.Suffix + ")"
	}
	return base
}

// applyDirectionLocality updates the labels for the locality format of one
// request.
func (v *stopView) applyDirectionLocality(mode string) {
	for i := range v.directions {
		v.directions[i].Label = v.directions[i].labelFor(mode)
	}
}

// matchDirectionLabels maps selected direction labels to the platform keys of
// the stop. It returns the selected keys and every known label.
func matchDirectionLabels(labels []string, dirs []direction) (keys, known map[string]bool) {
	keys, known = map[string]bool{}, map[string]bool{}
	byLabel := make(map[string]string, len(dirs))
	for _, d := range dirs {
		if d.Label != "" {
			known[d.Label] = true
			if _, ok := byLabel[d.Label]; !ok {
				byLabel[d.Label] = d.Key
			}
		}
	}
	for _, label := range labels {
		if key, ok := byLabel[label]; ok {
			keys[key] = true
		}
	}
	return keys, known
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

type directionGroup struct {
	key      string
	platform string
	deps     []departure
}

// directionSource is a candidate name for a platform group, with the distance
// from the monitored stop.
type directionSource struct {
	only     string
	locality string
	dist     float64
	sortKey  string
}

// deriveDirections groups departures by platform. The label comes from the
// configured stop pool: the farthest configured stop that the group's routes
// pass names the group. Short-turners on the same platform inherit the label.
// Without a passed configured stop, the farthest EFA terminus names the group.
// A single platform group or missing coordinates fall back to the stop name.
func deriveDirections(deps []departure, self stopRef, pool []stopRef) []direction {
	var order []string
	groups := map[string]*directionGroup{}
	for _, d := range deps {
		key := d.PlatformKey
		g := groups[key]
		if g == nil {
			g = &directionGroup{key: key, platform: d.PlatformName}
			groups[key] = g
			order = append(order, key)
		}
		if g.platform == "" {
			g.platform = d.PlatformName
		}
		g.deps = append(g.deps, d)
	}

	stopName := strings.TrimSpace(self.name)
	if stopName == "" {
		stopName = self.spec.Query
	}
	neutral := len(order) <= 1 || !self.hasCoord

	raw := make([]directionSource, len(order))
	for i, key := range order {
		raw[i] = directionSource{only: "", locality: "", sortKey: stopName}
		if neutral {
			raw[i] = directionSource{only: "", locality: "", dist: -1, sortKey: stopName}
			continue
		}
		g := groups[key]
		if best, ok := bestPoolStop(g, self, pool); ok {
			raw[i] = best
			continue
		}
		if best, ok := bestTerminus(g, self); ok {
			raw[i] = best
			continue
		}
		raw[i] = directionSource{only: "", locality: "", dist: -1, sortKey: stopName}
	}

	baseKey := func(d directionSource) string {
		if d.only != "" {
			return "stop\x00" + strings.ToLower(d.only) + "\x00" + strings.ToLower(d.locality)
		}
		return "raw\x00" + d.sortKey
	}
	counts := map[string]int{}
	for _, src := range raw {
		counts[baseKey(src)]++
	}

	out := make([]direction, 0, len(order))
	taken := map[string]bool{}
	for i, key := range order {
		g := groups[key]
		src := raw[i]
		dir := direction{
			Key: key, Platform: g.platform,
			Only: src.only, Locality: src.locality,
		}
		if src.only == "" {
			dir.Raw = src.sortKey
		}
		if counts[baseKey(src)] > 1 || taken[dir.labelFor(defaultLocality)] {
			suffix := strings.TrimSpace(g.platform)
			if suffix == "" {
				suffix = key
			}
			dir.Suffix = suffix
			for n := 2; suffix != "" && taken[dir.labelFor(defaultLocality)]; n++ {
				dir.Suffix = suffix + " " + strconv.Itoa(n)
			}
		}
		label := dir.labelFor(defaultLocality)
		taken[label] = true
		dir.Label = label
		out = append(out, dir)
	}
	return out
}

// bestPoolStop returns the farthest configured pool stop passed by any route
// of the group. The monitored stop itself never names a direction.
func bestPoolStop(g *directionGroup, self stopRef, pool []stopRef) (directionSource, bool) {
	var best directionSource
	found := false
	for _, d := range g.deps {
		for _, o := range d.Onward {
			for _, ref := range pool {
				if sameStop(ref, self) || !o.matches(ref) {
					continue
				}
				pt, hasCoord := ref.coord, ref.hasCoord
				if !hasCoord {
					pt, hasCoord = o.Coord, o.HasCoord
				}
				if !hasCoord {
					continue
				}
				dist := distanceKm(self.coord, pt)
				only, locality := ref.displayParts()
				if only == "" {
					if city, stop, ok := splitLocality(o.Name); ok {
						only, locality = stop, city
					} else {
						only, locality = o.Name, ""
					}
				}
				if only == "" {
					continue
				}
				src := directionSource{only: only, locality: locality, dist: dist, sortKey: only + "\x00" + locality}
				if !found || src.dist > best.dist ||
					(src.dist == best.dist && src.sortKey < best.sortKey) {
					best, found = src, true
				}
			}
		}
	}
	return best, found
}

// bestTerminus returns the farthest EFA terminus among the group's routes.
func bestTerminus(g *directionGroup, self stopRef) (directionSource, bool) {
	var best directionSource
	found := false
	for _, d := range g.deps {
		if !d.HasDestinationCoord {
			continue
		}
		name := strings.TrimSpace(d.Destination)
		if name == "" {
			continue
		}
		only, locality := name, ""
		if city, stop, ok := splitLocality(name); ok {
			only, locality = stop, city
		}
		dist := distanceKm(self.coord, d.DestinationCoord)
		src := directionSource{only: only, locality: locality, dist: dist, sortKey: only + "\x00" + locality}
		if !found || src.dist > best.dist ||
			(src.dist == best.dist && src.sortKey < best.sortKey) {
			best, found = src, true
		}
	}
	return best, found
}
