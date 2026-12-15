package sddiff

import (
	"errors"

	"github.com/f0oster/gontsd"
)

// SDView describes one security descriptor: who owns it and what its DACL
// grants.
type SDView struct {
	Owner        *SIDInfo     `json:"owner,omitempty"`
	Group        *SIDInfo     `json:"group,omitempty"`
	ControlFlags uint16       `json:"control_flags"`
	ACEs         []ACEInfoDTO `json:"aces"`
}

// Describe parses a security descriptor into a form the UI can show.
func Describe(raw []byte, resolver *gontsd.Resolver) (*SDView, error) {
	if len(raw) == 0 {
		return nil, errors.New("security descriptor is empty")
	}
	sd, err := gontsd.Parse(raw, resolver)
	if err != nil {
		return nil, err
	}

	view := &SDView{
		Owner:        sidToInfo(sd.OwnerSID),
		Group:        sidToInfo(sd.GroupSID),
		ControlFlags: uint16(sd.ControlFlags),
		ACEs:         []ACEInfoDTO{},
	}
	if sd.DACL != nil {
		for _, ace := range sd.DACL.ACEs {
			view.ACEs = append(view.ACEs, *aceToInfo(ace))
		}
	}
	return view, nil
}
