package sddiff

import (
	"sort"

	"github.com/f0oster/gontsd"
)

// SDDiff represents the computed difference between two security descriptors.
type SDDiff struct {
	OwnerChanged        bool        `json:"owner_changed"`
	OldOwner            *SIDInfo    `json:"old_owner,omitempty"`
	NewOwner            *SIDInfo    `json:"new_owner,omitempty"`
	GroupChanged        bool        `json:"group_changed"`
	OldGroup            *SIDInfo    `json:"old_group,omitempty"`
	NewGroup            *SIDInfo    `json:"new_group,omitempty"`
	ControlFlagsChanged bool        `json:"control_flags_changed"`
	OldControlFlags     uint16      `json:"old_control_flags,omitempty"`
	NewControlFlags     uint16      `json:"new_control_flags,omitempty"`
	DACLDiff            *ACLDiffDTO `json:"dacl_diff,omitempty"`
	HasChanges          bool        `json:"has_changes"`
}

// SIDInfo represents a security identifier with human-readable info.
type SIDInfo struct {
	Raw          string `json:"raw"`
	ResolvedName string `json:"resolved_name,omitempty"`
}

// ACLDiffDTO represents differences in an access control list.
type ACLDiffDTO struct {
	RevisionChanged bool         `json:"revision_changed"`
	OldRevision     uint8        `json:"old_revision,omitempty"`
	NewRevision     uint8        `json:"new_revision,omitempty"`
	ACEDiffs        []ACEDiffDTO `json:"ace_diffs"`
	// Full ACE lists for before/after view
	OldACEs []ACEStateDTO `json:"old_aces,omitempty"`
	NewACEs []ACEStateDTO `json:"new_aces,omitempty"`
}

// ACEStateDTO represents a single ACE with its change status.
type ACEStateDTO struct {
	Position int         `json:"position"`
	ACE      *ACEInfoDTO `json:"ace"`
	// "unchanged", "added", "removed", "modified", "moved", or "shifted".
	// A shifted entry kept its place among the entries around it; only its
	// number changed, because entries before it were added or removed. A
	// moved entry changed its order relative to others.
	Status    string `json:"status" ts:"ACEStatusType"`
	MovedTo   int    `json:"moved_to,omitempty"`
	MovedFrom int    `json:"moved_from,omitempty"`
}

// ACEDiffDTO represents a single ACE change.
type ACEDiffDTO struct {
	// "added", "removed", "modified", "reordered", "modified_reordered", or
	// "shifted": the entry has a new position number only because entries
	// before it were added or removed.
	Type            string      `json:"type"`
	OldPosition     int         `json:"old_position"`
	NewPosition     int         `json:"new_position"`
	OldACE          *ACEInfoDTO `json:"old_ace,omitempty"`
	NewACE          *ACEInfoDTO `json:"new_ace,omitempty"`
	AddedRights     []string    `json:"added_rights,omitempty"`
	RemovedRights   []string    `json:"removed_rights,omitempty"`
	UnchangedRights []string    `json:"unchanged_rights,omitempty"`
}

// ACEInfoDTO represents ACE information for display.
type ACEInfoDTO struct {
	TypeName                string   `json:"type_name"`
	TypeCode                uint8    `json:"type_code"`
	Flags                   []string `json:"flags"`
	SID                     *SIDInfo `json:"sid"`
	Mask                    uint32   `json:"mask"`
	MaskFlags               []string `json:"mask_flags"`
	ObjectTypeGUID          string   `json:"object_type_guid,omitempty"`
	InheritedObjectTypeGUID string   `json:"inherited_object_type_guid,omitempty"`
}

// DiffSecurityDescriptors computes the difference between two security descriptors.
func DiffSecurityDescriptors(oldBytes, newBytes []byte, resolver *gontsd.Resolver) (*SDDiff, error) {
	if len(oldBytes) == 0 && len(newBytes) == 0 {
		return &SDDiff{HasChanges: false}, nil
	}

	var oldSD, newSD *gontsd.SecurityDescriptor
	var err error

	if len(oldBytes) > 0 {
		oldSD, err = gontsd.Parse(oldBytes, resolver)
		if err != nil {
			return nil, err
		}
	}

	if len(newBytes) > 0 {
		newSD, err = gontsd.Parse(newBytes, resolver)
		if err != nil {
			return nil, err
		}
	}

	diff := gontsd.Compare(oldSD, newSD)

	result := &SDDiff{
		HasChanges:          diff.HasChanges(),
		OwnerChanged:        diff.OwnerChanged,
		GroupChanged:        diff.GroupChanged,
		ControlFlagsChanged: diff.ControlFlagsChanged,
	}

	if diff.OwnerChanged {
		result.OldOwner = sidToInfo(diff.OldOwner)
		result.NewOwner = sidToInfo(diff.NewOwner)
	}

	if diff.GroupChanged {
		result.OldGroup = sidToInfo(diff.OldGroup)
		result.NewGroup = sidToInfo(diff.NewGroup)
	}

	if diff.ControlFlagsChanged {
		result.OldControlFlags = uint16(diff.OldControlFlags)
		result.NewControlFlags = uint16(diff.NewControlFlags)
	}

	if diff.DACLDiff != nil {
		var oldDACL, newDACL *gontsd.ACL
		if oldSD != nil {
			oldDACL = oldSD.DACL
		}
		if newSD != nil {
			newDACL = newSD.DACL
		}
		result.DACLDiff = convertACLDiff(diff.DACLDiff, oldDACL, newDACL)
	}

	return result, nil
}

func sidToInfo(sid *gontsd.SID) *SIDInfo {
	if sid == nil {
		return nil
	}
	return &SIDInfo{
		Raw:          sid.Value,
		ResolvedName: sid.Resolved(),
	}
}

func convertACLDiff(aclDiff *gontsd.ACLDiff, oldACL, newACL *gontsd.ACL) *ACLDiffDTO {
	dto := &ACLDiffDTO{
		RevisionChanged: aclDiff.RevisionChanged,
		OldRevision:     aclDiff.OldRevision,
		NewRevision:     aclDiff.NewRevision,
		ACEDiffs:        make([]ACEDiffDTO, 0, len(aclDiff.ACEDiffs)),
	}

	oldStatus := map[int]ACEStateDTO{}
	newStatus := map[int]ACEStateDTO{}

	for _, aceDiff := range aclDiff.ACEDiffs {
		aceDTO := ACEDiffDTO{
			OldPosition: aceDiff.OldPosition,
			NewPosition: aceDiff.NewPosition,
		}

		dt := aceDiff.Type
		switch {
		case dt.Has(gontsd.DiffModified) && dt.Has(gontsd.DiffReordered):
			aceDTO.Type = "modified_reordered"
		case dt.Has(gontsd.DiffModified):
			aceDTO.Type = "modified"
		case dt.Has(gontsd.DiffReordered):
			aceDTO.Type = "reordered"
		case dt.Has(gontsd.DiffAdded):
			aceDTO.Type = "added"
		case dt.Has(gontsd.DiffRemoved):
			aceDTO.Type = "removed"
		}

		if aceDiff.OldACE != nil {
			aceDTO.OldACE = aceToInfo(aceDiff.OldACE)
		}
		if aceDiff.NewACE != nil {
			aceDTO.NewACE = aceToInfo(aceDiff.NewACE)
		}

		aceDTO.AddedRights, aceDTO.RemovedRights, aceDTO.UnchangedRights = aceDiff.CompareAccessRights()

		dto.ACEDiffs = append(dto.ACEDiffs, aceDTO)

		// Track state for full ACE list annotations
		if dt.Has(gontsd.DiffRemoved) {
			oldStatus[aceDiff.OldPosition] = ACEStateDTO{Status: "removed"}
		} else if dt.Has(gontsd.DiffAdded) {
			newStatus[aceDiff.NewPosition] = ACEStateDTO{Status: "added"}
		} else if dt.Has(gontsd.DiffModified) || dt.Has(gontsd.DiffReordered) {
			status := "moved"
			if !dt.Has(gontsd.DiffReordered) {
				status = "modified"
			}
			oldStatus[aceDiff.OldPosition] = ACEStateDTO{Status: status, MovedTo: aceDiff.NewPosition}
			newStatus[aceDiff.NewPosition] = ACEStateDTO{Status: status, MovedFrom: aceDiff.OldPosition}
		}
	}

	markShifted(dto, oldStatus, newStatus, oldACL, newACL)

	dto.OldACEs = annotateACEs(oldACL, oldStatus)
	dto.NewACEs = annotateACEs(newACL, newStatus)

	return dto
}

// markShifted tells entries that were really reordered from entries whose
// position number changed only because others were added or removed.
func markShifted(dto *ACLDiffDTO, oldStatus, newStatus map[int]ACEStateDTO, oldACL, newACL *gontsd.ACL) {
	// Every entry present before and after, as (old position, new position).
	var pairs [][2]int
	for _, d := range dto.ACEDiffs {
		if d.Type != "added" && d.Type != "removed" {
			pairs = append(pairs, [2]int{d.OldPosition, d.NewPosition})
		}
	}
	if oldACL != nil && newACL != nil {
		// An entry with no difference recorded is at the same position in both.
		for i := 0; i < len(oldACL.ACEs) && i < len(newACL.ACEs); i++ {
			_, changedOld := oldStatus[i]
			_, changedNew := newStatus[i]
			if !changedOld && !changedNew {
				pairs = append(pairs, [2]int{i, i})
			}
		}
	}
	kept := keptOrder(pairs)

	for i := range dto.ACEDiffs {
		d := &dto.ACEDiffs[i]
		if !kept[d.NewPosition] {
			continue
		}
		switch d.Type {
		case "reordered":
			d.Type = "shifted"
			o, n := oldStatus[d.OldPosition], newStatus[d.NewPosition]
			o.Status, n.Status = "shifted", "shifted"
			oldStatus[d.OldPosition], newStatus[d.NewPosition] = o, n
		case "modified_reordered":
			d.Type = "modified"
			o, n := oldStatus[d.OldPosition], newStatus[d.NewPosition]
			o.Status, n.Status = "modified", "modified"
			oldStatus[d.OldPosition], newStatus[d.NewPosition] = o, n
		}
	}
}

// keptOrder takes entries as (old position, new position) and returns the
// new positions of a largest set of them that are in the same order before
// and after. The entries left out are the ones that were really reordered.
func keptOrder(pairs [][2]int) map[int]bool {
	sort.Slice(pairs, func(a, b int) bool { return pairs[a][1] < pairs[b][1] })
	// Longest increasing run of old positions, by patience sorting.
	tails := []int{}                    // index into pairs of the last entry of a run of each length
	previous := make([]int, len(pairs)) // the entry before each one in its run
	for i, p := range pairs {
		at := sort.Search(len(tails), func(k int) bool { return pairs[tails[k]][0] >= p[0] })
		previous[i] = -1
		if at > 0 {
			previous[i] = tails[at-1]
		}
		if at == len(tails) {
			tails = append(tails, i)
		} else {
			tails[at] = i
		}
	}
	kept := map[int]bool{}
	if len(tails) > 0 {
		for i := tails[len(tails)-1]; i >= 0; i = previous[i] {
			kept[pairs[i][1]] = true
		}
	}
	return kept
}

func annotateACEs(acl *gontsd.ACL, status map[int]ACEStateDTO) []ACEStateDTO {
	if acl == nil {
		return nil
	}
	result := make([]ACEStateDTO, len(acl.ACEs))
	for i, ace := range acl.ACEs {
		if s, ok := status[i]; ok {
			s.Position = i
			s.ACE = aceToInfo(ace)
			result[i] = s
		} else {
			result[i] = ACEStateDTO{Position: i, ACE: aceToInfo(ace), Status: "unchanged"}
		}
	}
	return result
}

func aceToInfo(ace gontsd.ACE) *ACEInfoDTO {
	info := &ACEInfoDTO{
		TypeCode:  uint8(ace.Type()),
		TypeName:  ace.Type().String(),
		Flags:     ace.AceFlags().Names(),
		SID:       sidToInfo(ace.SID()),
		Mask:      uint32(ace.Mask()),
		MaskFlags: ace.Mask().Names(),
	}
	if g := ace.ObjectTypeGUID(); g != nil {
		info.ObjectTypeGUID = g.Resolved()
	}
	if g := ace.InheritedObjectTypeGUID(); g != nil {
		info.InheritedObjectTypeGUID = g.Resolved()
	}
	return info
}
