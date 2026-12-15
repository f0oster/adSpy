package diff

import (
	"slices"
	"sort"
)

// FindChanges compares two attribute snapshots and returns the attributes
// that differ, ordered by name.
func FindChanges(prev, curr map[string][]string) []AttributeChange {
	var changes []AttributeChange

	// Detect changed or added attributes
	for name, newVal := range curr {
		oldVal, exists := prev[name]
		if !exists || !slices.Equal(oldVal, newVal) {
			changes = append(changes, AttributeChange{Name: name, Old: oldVal, New: newVal})
		}
	}

	// Detect removed attributes
	for name, oldVal := range prev {
		if _, exists := curr[name]; !exists {
			changes = append(changes, AttributeChange{Name: name, Old: oldVal})
		}
	}

	sort.Slice(changes, func(i, j int) bool { return changes[i].Name < changes[j].Name })
	return changes
}
