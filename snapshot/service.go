package snapshot

import (
	"f0oster/adspy/activedirectory"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Service handles snapshot creation for Active Directory objects.
type Service struct {
	exclude map[string]struct{}
}

// NewService creates a snapshot service. Attributes named in exclude are
// left out of every snapshot, and therefore out of every diff. Names are
// matched without regard to case.
func NewService(exclude ...string) *Service {
	s := &Service{exclude: make(map[string]struct{}, len(exclude))}
	for _, name := range exclude {
		if name = strings.TrimSpace(name); name != "" {
			s.exclude[strings.ToLower(name)] = struct{}{}
		}
	}
	return s
}

func (s *Service) excluded(name string) bool {
	_, ok := s.exclude[strings.ToLower(name)]
	return ok
}

// CreateSnapshot converts an ActiveDirectoryObject into a Snapshot for storage.
// It extracts the object type (handling deleted objects specially) and builds
// a normalized attribute map suitable for database storage.
func (s *Service) CreateSnapshot(obj *activedirectory.ActiveDirectoryObject) (*Snapshot, error) {
	if obj == nil {
		return nil, fmt.Errorf("cannot create snapshot from nil object")
	}

	// Extract uSNChanged - this is required for versioning
	usnChangedStr, ok := obj.GetNormalizedAttribute("uSNChanged")
	if !ok {
		return nil, fmt.Errorf("object %s is missing required uSNChanged attribute", obj.DN)
	}
	usnChanged, err := strconv.ParseInt(usnChangedStr, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("failed to parse uSNChanged value '%s': %w", usnChangedStr, err)
	}

	// Extract object type, handling deleted objects specially
	objectType := extractObjectType(obj)

	// Build normalized attributes map
	attributes := make(map[string][]string, len(obj.AttributeValues))
	for name, attr := range obj.AttributeValues {
		if attr.NormalizedValue != nil && !s.excluded(name) {
			attributes[name] = attr.NormalizedValue.Values
		}
	}

	// Check if object is deleted
	isDeleted := false
	if deletedAttr, ok := obj.GetNormalizedAttribute("isDeleted"); ok && deletedAttr == "TRUE" {
		isDeleted = true
	}

	var whenChanged *time.Time
	if value, ok := obj.GetNormalizedAttribute("whenChanged"); ok {
		if parsed, err := time.Parse(time.RFC3339, value); err == nil {
			whenChanged = &parsed
		}
	}

	return &Snapshot{
		ObjectGUID:  obj.ObjectGUID,
		ObjectType:  objectType,
		DN:          obj.DN,
		IsDeleted:   isDeleted,
		USNChanged:  usnChanged,
		Attributes:  attributes,
		ObservedAt:  time.Now().UTC(),
		WhenChanged: whenChanged,
	}, nil
}

// extractObjectType determines the object type from an ActiveDirectoryObject.
// For deleted objects (missing objectCategory), it returns "deletedObject".
// Otherwise, it returns the normalized objectCategory value.
func extractObjectType(obj *activedirectory.ActiveDirectoryObject) string {
	// Try to get objectCategory first
	if objectCategory, ok := obj.GetNormalizedAttribute("objectCategory"); ok {
		return objectCategory
	}

	// Check if this is a deleted object
	if isDeleted, ok := obj.GetNormalizedAttribute("isDeleted"); ok && isDeleted == "TRUE" {
		return "deletedObject"
	}

	// Fallback to "unknown" (shouldn't happen in practice)
	return "unknown"
}
