package diff

import (
	"reflect"
	"testing"
)

func single(names ...string) func(string) bool {
	set := map[string]bool{}
	for _, n := range names {
		set[n] = true
	}
	return func(name string) bool { return set[name] }
}

func TestFindChanges(t *testing.T) {
	tests := []struct {
		name       string
		prev, curr map[string][]string
		want       []AttributeChange
	}{
		{
			name: "no change",
			prev: map[string][]string{"cn": {"a"}, "member": {"x", "y"}},
			curr: map[string][]string{"cn": {"a"}, "member": {"x", "y"}},
		},
		{
			name: "single-valued changed, added and removed",
			prev: map[string][]string{"cn": {"a"}, "title": {"old"}},
			curr: map[string][]string{"cn": {"b"}, "mail": {"new"}},
			want: []AttributeChange{
				{Name: "cn", Old: []string{"a"}, New: []string{"b"}},
				{Name: "mail", New: []string{"new"}},
				{Name: "title", Old: []string{"old"}},
			},
		},
		{
			name: "multi-valued reorder is not a change",
			prev: map[string][]string{"member": {"x", "y", "z"}},
			curr: map[string][]string{"member": {"z", "x", "y"}},
		},
		{
			name: "multi-valued records added and removed values",
			prev: map[string][]string{"member": {"x", "y"}},
			curr: map[string][]string{"member": {"y", "z", "w"}},
			want: []AttributeChange{
				{Name: "member", MultiValued: true, Added: []string{"z", "w"}, Removed: []string{"x"}},
			},
		},
		{
			name: "multi-valued attribute appears and disappears",
			prev: map[string][]string{"servicePrincipalName": {"a/b"}},
			curr: map[string][]string{"member": {"x"}},
			want: []AttributeChange{
				{Name: "member", MultiValued: true, Added: []string{"x"}},
				{Name: "servicePrincipalName", MultiValued: true, Removed: []string{"a/b"}},
			},
		},
		{
			name: "duplicate values are counted once",
			prev: map[string][]string{"member": {"x"}},
			curr: map[string][]string{"member": {"x", "y", "y"}},
			want: []AttributeChange{
				{Name: "member", MultiValued: true, Added: []string{"y"}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := FindChanges(tt.prev, tt.curr, single("cn", "title", "mail"))
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v\nwant %+v", got, tt.want)
			}
		})
	}
}
