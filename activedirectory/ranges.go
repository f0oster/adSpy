package activedirectory

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/go-ldap/ldap/v3"
)

// Range retrieval.
//
// A domain controller returns at most MaxValRange values of an attribute in
// one response (1,500 by default). When an attribute has more, the entry
// carries it under a name with a range option, such as "member;range=0-1499",
// next to an empty attribute with the plain name. The remaining values have
// to be requested range by range until the server answers with a range that
// ends in "*".

// rangeFetcher returns the values of attr on the object dn starting at index
// start. It returns the ranged attribute the server answered with, or nil if
// there are no values at that index.
type rangeFetcher func(dn, attr string, start int) (*ldap.EntryAttribute, error)

// parseRangedName splits an attribute description with a range option.
// For "member;range=0-1499" it returns ("member", 1499, false, true), and for
// "member;range=1500-*" it returns ("member", 0, true, true).
func parseRangedName(name string) (base string, high int, last bool, ok bool) {
	base, option, found := strings.Cut(name, ";")
	if !found {
		return "", 0, false, false
	}
	bounds, isRange := strings.CutPrefix(strings.ToLower(option), "range=")
	if !isRange {
		return "", 0, false, false
	}
	_, highStr, found := strings.Cut(bounds, "-")
	if !found {
		return "", 0, false, false
	}
	if highStr == "*" {
		return base, 0, true, true
	}
	high, err := strconv.Atoi(highStr)
	if err != nil {
		return "", 0, false, false
	}
	return base, high, false, true
}

// expandRangedAttributes replaces every ranged attribute of entry with the
// complete attribute under its plain name, fetching the remaining values
// with fetch.
func expandRangedAttributes(entry *ldap.Entry, fetch rangeFetcher) error {
	ranged := make(map[string]bool)
	for _, attr := range entry.Attributes {
		if base, _, _, ok := parseRangedName(attr.Name); ok {
			ranged[strings.ToLower(base)] = true
		}
	}
	if len(ranged) == 0 {
		return nil
	}

	attributes := make([]*ldap.EntryAttribute, 0, len(entry.Attributes))
	for _, attr := range entry.Attributes {
		base, high, last, ok := parseRangedName(attr.Name)
		if !ok {
			// Drop the empty placeholder the server sends under the plain
			// name; the expanded attribute takes its place.
			if ranged[strings.ToLower(attr.Name)] && len(attr.ByteValues) == 0 {
				continue
			}
			attributes = append(attributes, attr)
			continue
		}

		full := &ldap.EntryAttribute{
			Name:       base,
			Values:     append([]string(nil), attr.Values...),
			ByteValues: append([][]byte(nil), attr.ByteValues...),
		}
		for !last {
			start := high + 1
			next, err := fetch(entry.DN, base, start)
			if err != nil {
				return fmt.Errorf("fetching %s values from %d: %w", base, start, err)
			}
			if next == nil || len(next.ByteValues) == 0 {
				break
			}
			full.Values = append(full.Values, next.Values...)
			full.ByteValues = append(full.ByteValues, next.ByteValues...)

			_, nextHigh, nextLast, ok := parseRangedName(next.Name)
			if !ok {
				return fmt.Errorf("server answered a range request for %s with attribute %q", base, next.Name)
			}
			if !nextLast && nextHigh <= high {
				return fmt.Errorf("range retrieval of %s made no progress at %d", base, start)
			}
			high, last = nextHigh, nextLast
		}
		attributes = append(attributes, full)
	}

	entry.Attributes = attributes
	return nil
}

// fetchRange asks the domain controller for the values of attr on dn from
// index start onwards.
func (ad *ActiveDirectoryInstance) fetchRange(dn, attr string, start int) (*ldap.EntryAttribute, error) {
	req := ldap.NewSearchRequest(
		dn,
		ldap.ScopeBaseObject,
		ldap.NeverDerefAliases,
		0, 0, false,
		"(objectClass=*)",
		[]string{fmt.Sprintf("%s;range=%d-*", attr, start)},
		[]ldap.Control{ldap.NewControlMicrosoftShowDeleted()},
	)
	res, err := ad.client.Search(req)
	if err != nil {
		return nil, err
	}
	if len(res.Entries) == 0 {
		return nil, nil
	}
	prefix := strings.ToLower(attr) + ";range="
	for _, candidate := range res.Entries[0].Attributes {
		if strings.HasPrefix(strings.ToLower(candidate.Name), prefix) {
			return candidate, nil
		}
	}
	return nil, nil
}
