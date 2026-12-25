package main

import "strings"

// iconContour is one flattened path contour in thousandths of half the icon's
// largest dimension. Pairs are forward and right: positive forward points to
// the nose and positive right points to the right wing. The generated table
// lives in icons_gen.go.
type iconContour []int16

// iconKey returns the ADS-B Radar family icon of an aircraft, or "" when no
// family icon fits and the generic silhouette is used.
func iconKey(typ, category string) string {
	if key, ok := iconByType[strings.ToUpper(strings.TrimSpace(typ))]; ok {
		if _, ok := flightIcons[key]; ok {
			return key
		}
	}
	cat := strings.ToUpper(strings.TrimSpace(category))
	if len(cat) == 2 {
		key := strings.ToLower(cat)
		if _, ok := flightIcons[key]; ok {
			return key
		}
	}
	return ""
}
