package diff

// AttributeChange describes how one attribute differs between two snapshots.
//
// A single-valued attribute carries Old and New; Old is nil when the
// attribute was added and New is nil when it was removed. A multi-valued
// attribute carries the values Added and Removed instead, because its values
// are an unordered set.
type AttributeChange struct {
	Name        string
	MultiValued bool
	Old         []string
	New         []string
	Added       []string
	Removed     []string
}
