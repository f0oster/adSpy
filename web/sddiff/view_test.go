package sddiff

import (
	"encoding/binary"
	"slices"
	"sort"
	"testing"

	"github.com/f0oster/gontsd"
)

// localSystem is the SID S-1-5-18.
var localSystem = []byte{1, 1, 0, 0, 0, 0, 0, 5, 18, 0, 0, 0}

// selfRelativeSD builds a security descriptor owned by Local System whose
// DACL has one entry granting Local System the given access mask.
func selfRelativeSD(mask uint32) []byte {
	const headerLen = 20
	ownerOffset := uint32(headerLen)
	groupOffset := ownerOffset + uint32(len(localSystem))
	daclOffset := groupOffset + uint32(len(localSystem))

	sd := make([]byte, headerLen)
	sd[0] = 1                                     // revision
	binary.LittleEndian.PutUint16(sd[2:], 0x8004) // self-relative, DACL present
	binary.LittleEndian.PutUint32(sd[4:], ownerOffset)
	binary.LittleEndian.PutUint32(sd[8:], groupOffset)
	binary.LittleEndian.PutUint32(sd[12:], 0) // no SACL
	binary.LittleEndian.PutUint32(sd[16:], daclOffset)
	sd = append(sd, localSystem...)
	sd = append(sd, localSystem...)

	ace := make([]byte, 8)
	ace[0] = 0                                                         // ACCESS_ALLOWED
	binary.LittleEndian.PutUint16(ace[2:], uint16(8+len(localSystem))) // ACE size
	binary.LittleEndian.PutUint32(ace[4:], mask)
	ace = append(ace, localSystem...)

	acl := make([]byte, 8)
	acl[0] = 2                                                 // ACL revision
	binary.LittleEndian.PutUint16(acl[2:], uint16(8+len(ace))) // ACL size
	binary.LittleEndian.PutUint16(acl[4:], 1)                  // ACE count
	return append(append(sd, acl...), ace...)
}

func TestDescribe(t *testing.T) {
	view, err := Describe(selfRelativeSD(0x000F01FF), gontsd.NewResolver())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if view.Owner == nil || view.Owner.Raw != "S-1-5-18" {
		t.Errorf("owner = %+v, want S-1-5-18", view.Owner)
	}
	if view.Group == nil || view.Group.Raw != "S-1-5-18" {
		t.Errorf("group = %+v, want S-1-5-18", view.Group)
	}
	if view.ControlFlags != 0x8004 {
		t.Errorf("control flags = %#x, want 0x8004", view.ControlFlags)
	}
	if len(view.ACEs) != 1 {
		t.Fatalf("got %d ACEs, want 1", len(view.ACEs))
	}
	ace := view.ACEs[0]
	if ace.SID == nil || ace.SID.Raw != "S-1-5-18" || ace.Mask != 0x000F01FF {
		t.Errorf("ACE = %+v", ace)
	}
}

func TestDescribe_RejectsBadInput(t *testing.T) {
	if _, err := Describe(nil, gontsd.NewResolver()); err == nil {
		t.Error("expected an error for an empty descriptor")
	}
	if _, err := Describe([]byte{1, 2, 3}, gontsd.NewResolver()); err == nil {
		t.Error("expected an error for a truncated descriptor")
	}
}

// An identical pair has nothing to report, which is why the UI needs
// Describe to show a descriptor on its own.
func TestDiffSecurityDescriptors_IdenticalHasNoChanges(t *testing.T) {
	sd := selfRelativeSD(0x000F01FF)
	diff, err := DiffSecurityDescriptors(sd, sd, gontsd.NewResolver())
	if err != nil {
		t.Fatal(err)
	}
	if diff.HasChanges {
		t.Error("identical descriptors reported as changed")
	}
}

func TestKeptOrder(t *testing.T) {
	moved := func(pairs [][2]int) []int {
		kept := keptOrder(pairs)
		var out []int
		for _, p := range pairs {
			if !kept[p[1]] {
				out = append(out, p[1])
			}
		}
		sort.Ints(out)
		return out
	}
	cases := []struct {
		name  string
		pairs [][2]int
		want  []int // new positions of the entries that were really reordered
	}{
		{"nothing changed", [][2]int{{0, 0}, {1, 1}, {2, 2}}, nil},
		{"one entry added at the top", [][2]int{{0, 1}, {1, 2}, {2, 3}}, nil},
		{"one entry removed from the top", [][2]int{{1, 0}, {2, 1}, {3, 2}}, nil},
		{"added in the middle", [][2]int{{0, 0}, {1, 2}, {2, 3}}, nil},
		{"last entry moved to the top", [][2]int{{0, 1}, {1, 2}, {2, 3}, {3, 0}}, []int{0}},
		{"added at the top and last moved up", [][2]int{{0, 2}, {1, 3}, {2, 4}, {3, 1}}, []int{1}},
		{"none", nil, nil},
	}
	for _, c := range cases {
		if got := moved(c.pairs); !slices.Equal(got, c.want) {
			t.Errorf("%s: reordered %v, want %v", c.name, got, c.want)
		}
	}
	// Two entries swapped: one of them is reported, not both.
	if got := moved([][2]int{{0, 1}, {1, 0}, {2, 2}}); len(got) != 1 {
		t.Errorf("swap: reordered %v, want exactly one entry", got)
	}
}
