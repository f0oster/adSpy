package snapshot

import (
	"testing"

	"f0oster/adspy/activedirectory"
	"f0oster/adspy/activedirectory/schema"
	"f0oster/adspy/activedirectory/schema/accessors"

	"github.com/google/uuid"
)

func object(attrs map[string][]string) *activedirectory.ActiveDirectoryObject {
	obj := &activedirectory.ActiveDirectoryObject{
		DN:              "CN=alice,DC=example,DC=com",
		ObjectGUID:      uuid.New(),
		AttributeValues: map[string]*schema.AttributeValue{},
	}
	for name, values := range attrs {
		obj.AttributeValues[name] = &schema.AttributeValue{
			Name:            name,
			NormalizedValue: &accessors.NormalizedValue{Values: values},
		}
	}
	return obj
}

func TestCreateSnapshot(t *testing.T) {
	snap, err := NewService().CreateSnapshot(object(map[string][]string{
		"uSNChanged":     {"42"},
		"objectCategory": {"CN=Person,CN=Schema,CN=Configuration,DC=example,DC=com"},
		"whenChanged":    {"2024-01-15T09:30:00Z"},
		"cn":             {"alice"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if snap.USNChanged != 42 {
		t.Errorf("USNChanged = %d, want 42", snap.USNChanged)
	}
	if snap.WhenChanged == nil || snap.WhenChanged.Format("2006-01-02T15:04:05Z") != "2024-01-15T09:30:00Z" {
		t.Errorf("WhenChanged = %v", snap.WhenChanged)
	}
	if snap.IsDeleted {
		t.Error("object should not be marked deleted")
	}
	if len(snap.Attributes) != 4 {
		t.Errorf("snapshot has %d attributes, want 4", len(snap.Attributes))
	}
}

func TestCreateSnapshot_ExcludesConfiguredAttributes(t *testing.T) {
	svc := NewService("LastLogonTimestamp", " logonCount ", "")
	snap, err := svc.CreateSnapshot(object(map[string][]string{
		"uSNChanged":         {"42"},
		"cn":                 {"alice"},
		"lastLogonTimestamp": {"2024-01-01T00:00:00Z"},
		"logonCount":         {"7"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"lastLogonTimestamp", "logonCount"} {
		if _, found := snap.Attributes[name]; found {
			t.Errorf("%s should have been excluded", name)
		}
	}
	if _, found := snap.Attributes["cn"]; !found {
		t.Error("cn should be kept")
	}
}

func TestCreateSnapshot_DeletedObject(t *testing.T) {
	snap, err := NewService().CreateSnapshot(object(map[string][]string{
		"uSNChanged": {"42"},
		"isDeleted":  {"TRUE"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !snap.IsDeleted || snap.ObjectType != "deletedObject" {
		t.Errorf("IsDeleted=%v ObjectType=%q", snap.IsDeleted, snap.ObjectType)
	}
}

func TestCreateSnapshot_RequiresUSN(t *testing.T) {
	if _, err := NewService().CreateSnapshot(object(map[string][]string{"cn": {"alice"}})); err == nil {
		t.Error("expected an error for an object without uSNChanged")
	}
}
