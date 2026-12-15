package diff

// AttributeChange represents a change between two snapshots of an attribute.
// Old is nil when the attribute was added and New is nil when it was removed.
type AttributeChange struct {
	Name string
	Old  []string
	New  []string
}
