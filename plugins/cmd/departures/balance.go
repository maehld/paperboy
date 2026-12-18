package main

import "sort"

// nonEmptySections drops the directions without a departure.
func nonEmptySections(sections []directionSection) []directionSection {
	out := make([]directionSection, 0, len(sections))
	for _, sec := range sections {
		if len(sec.deps) > 0 {
			out = append(out, sec)
		}
	}
	return out
}

// earliestIndices returns the indices of at most k non-empty sections whose
// next departure is earliest, in section order. Ties keep the section order.
func earliestIndices(nonEmpty []directionSection, k int) []int {
	idx := make([]int, len(nonEmpty))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool {
		return nonEmpty[idx[a]].deps[0].when().Before(nonEmpty[idx[b]].deps[0].when())
	})
	if k < len(idx) {
		idx = idx[:k]
	}
	sort.Ints(idx)
	return idx
}

// earliestGroups returns at most k non-empty direction sections whose next
// departure is earliest, in display order. Ties keep the display order.
func earliestGroups(sections []directionSection, k int) []directionSection {
	nonEmpty := nonEmptySections(sections)
	if k <= 0 || len(nonEmpty) == 0 {
		return nil
	}
	if k > len(nonEmpty) {
		k = len(nonEmpty)
	}
	idx := earliestIndices(nonEmpty, k)
	out := make([]directionSection, 0, k)
	for _, i := range idx {
		out = append(out, nonEmpty[i])
	}
	return out
}

// balanceGroups selects at most n departures from the sections. Every group
// gets its next departure first when n allows; remaining rows go to the
// earliest next departure across the groups. With fewer rows than groups, the
// groups with the earliest next departure come first. The result keeps the
// section order and every section keeps its time order.
func balanceGroups(sections []directionSection, n int) []directionSection {
	nonEmpty := nonEmptySections(sections)
	if n <= 0 || len(nonEmpty) == 0 {
		return nil
	}
	chosen := make([][]departure, len(nonEmpty))
	if n <= len(nonEmpty) {
		for _, i := range earliestIndices(nonEmpty, n) {
			chosen[i] = []departure{nonEmpty[i].deps[0]}
		}
	} else {
		type entry struct{ group, dep int }
		var rest []entry
		for gi, sec := range nonEmpty {
			chosen[gi] = []departure{sec.deps[0]}
			for di := 1; di < len(sec.deps); di++ {
				rest = append(rest, entry{gi, di})
			}
		}
		sort.SliceStable(rest, func(a, b int) bool {
			return nonEmpty[rest[a].group].deps[rest[a].dep].when().
				Before(nonEmpty[rest[b].group].deps[rest[b].dep].when())
		})
		left := n - len(nonEmpty)
		if left > len(rest) {
			left = len(rest)
		}
		for _, e := range rest[:left] {
			chosen[e.group] = append(chosen[e.group], nonEmpty[e.group].deps[e.dep])
		}
	}
	out := make([]directionSection, 0, len(nonEmpty))
	for i, sec := range nonEmpty {
		if len(chosen[i]) == 0 {
			continue
		}
		sec.deps = chosen[i]
		out = append(out, sec)
	}
	return out
}

// balancedDepartures flattens the balanced selection into one merged time
// order. Equal times keep the section order.
func balancedDepartures(sections []directionSection, n int) []departure {
	var out []departure
	for _, sec := range balanceGroups(sections, n) {
		out = append(out, sec.deps...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].when().Before(out[j].when()) })
	return out
}
