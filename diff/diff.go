package diff

import (
	"slices"
	"sort"
)

// FindChanges compares two attribute snapshots and returns the attributes
// that differ, ordered by name. singleValued reports whether an attribute
// holds at most one value; all other attributes are compared as sets, so a
// change in the order of their values is not a change.
func FindChanges(prev, curr map[string][]string, singleValued func(name string) bool) []AttributeChange {
	names := make(map[string]struct{}, len(prev)+len(curr))
	for name := range prev {
		names[name] = struct{}{}
	}
	for name := range curr {
		names[name] = struct{}{}
	}

	var changes []AttributeChange
	for name := range names {
		oldVal, newVal := prev[name], curr[name]

		if singleValued(name) {
			if !slices.Equal(oldVal, newVal) {
				changes = append(changes, AttributeChange{Name: name, Old: oldVal, New: newVal})
			}
			continue
		}

		added, removed := setDifference(newVal, oldVal), setDifference(oldVal, newVal)
		if len(added) > 0 || len(removed) > 0 {
			changes = append(changes, AttributeChange{Name: name, MultiValued: true, Added: added, Removed: removed})
		}
	}

	sort.Slice(changes, func(i, j int) bool { return changes[i].Name < changes[j].Name })
	return changes
}

// setDifference returns the distinct values of a that are not in b, in the
// order they appear in a.
func setDifference(a, b []string) []string {
	exclude := make(map[string]struct{}, len(b))
	for _, v := range b {
		exclude[v] = struct{}{}
	}

	var result []string
	for _, v := range a {
		if _, found := exclude[v]; !found {
			exclude[v] = struct{}{} // also drops duplicates within a
			result = append(result, v)
		}
	}
	return result
}
