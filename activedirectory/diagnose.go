package activedirectory

import (
	"encoding/binary"
	"fmt"
	"io"
	"strings"

	"github.com/f0oster/gontsd"
	"github.com/go-ldap/ldap/v3"
)

// deletedObjectsWKGUID is the well-known GUID of the Deleted Objects
// container of a naming context.
const deletedObjectsWKGUID = "18E2EA80684F11D2B9AA00C04F79F805"

// DiagnoseDeletedObjects reports, in plain text, whether the account can see
// deleted objects, trying each way of looking for them. baseDN is where the
// poller searches. It only reads from the directory.
func (ad *ActiveDirectoryInstance) DiagnoseDeletedObjects(w io.Writer, baseDN, account string) {
	showDeleted := func() []ldap.Control { return []ldap.Control{ldap.NewControlMicrosoftShowDeleted()} }

	try := func(label, base string, scope int, filter string, controls []ldap.Control) {
		req := ldap.NewSearchRequest(base, scope, ldap.NeverDerefAliases, 0, 0, false, filter,
			[]string{"isDeleted", "whenChanged", "uSNChanged", "objectCategory", "lastKnownParent"}, controls)
		count := 0
		var samples []string
		err := ad.searchPaged(req, func(entries []*ldap.Entry) error {
			for _, e := range entries {
				count++
				if len(samples) < 3 {
					samples = append(samples, fmt.Sprintf("%s  [isDeleted=%q whenChanged=%s uSNChanged=%s objectCategory=%t]",
						e.DN, e.GetAttributeValue("isDeleted"), e.GetAttributeValue("whenChanged"),
						e.GetAttributeValue("uSNChanged"), e.GetAttributeValue("objectCategory") != ""))
				}
			}
			return nil
		})
		fmt.Fprintf(w, "\n%s\n  base:   %s\n  filter: %s\n", label, base, filter)
		if err != nil {
			fmt.Fprintf(w, "  ERROR:  %v\n", err)
			return
		}
		fmt.Fprintf(w, "  found:  %d\n", count)
		for _, s := range samples {
			fmt.Fprintf(w, "    %s\n", s)
		}
	}

	container := ad.deletedObjectsDN()
	if !ad.BaseDNIsDomain() {
		fmt.Fprintf(w, "%s is only part of the domain %s. The Deleted Objects container is outside it,\n"+
			"so checks 3 and 4 are expected to find nothing.\n", baseDN, ad.RootDSE.DefaultNamingContext)
	}

	try("1. The Deleted Objects container itself", container, ldap.ScopeBaseObject, "(objectClass=*)", showDeleted())
	try("2. Objects directly inside the Deleted Objects container", container, ldap.ScopeSingleLevel, "(objectClass=*)", showDeleted())
	try("3. Deleted objects found from the base DN (what the poller relies on)", baseDN, ldap.ScopeWholeSubtree, "(isDeleted=TRUE)", showDeleted())
	try("4. The poller's own filter, deleted objects only", baseDN, ldap.ScopeWholeSubtree,
		"(&(|(objectCategory=*)(isDeleted=TRUE))(isDeleted=TRUE)(uSNChanged>=1))", showDeleted())
	try("5. Same as 3 without the show-deleted control (expected: 0)", baseDN, ldap.ScopeWholeSubtree, "(isDeleted=TRUE)", nil)

	ad.diagnoseContainerAccess(w, container, account)
}

// sidString renders a binary SID as S-1-5-...
func sidString(b []byte) string {
	if len(b) < 8 || len(b) < 8+4*int(b[1]) {
		return ""
	}
	var authority uint64
	for _, x := range b[2:8] {
		authority = authority<<8 | uint64(x)
	}
	out := fmt.Sprintf("S-%d-%d", b[0], authority)
	for i := 0; i < int(b[1]); i++ {
		out += fmt.Sprintf("-%d", binary.LittleEndian.Uint32(b[8+4*i:]))
	}
	return out
}

// diagnoseContainerAccess reports what the account is allowed to do on the
// Deleted Objects container: whether it can read the container's own
// properties, and which entries of its access list apply to the account.
func (ad *ActiveDirectoryInstance) diagnoseContainerAccess(w io.Writer, container, account string) {
	fmt.Fprintf(w, "\n6. Access of %q to the Deleted Objects container\n", account)

	base := func(dn, filter string, scope int, attrs []string, controls ...ldap.Control) (*ldap.Entry, error) {
		res, err := ad.client.Search(ldap.NewSearchRequest(dn, scope, ldap.NeverDerefAliases, 0, 0, false, filter, attrs, controls))
		if err != nil {
			return nil, err
		}
		if len(res.Entries) == 0 {
			return nil, fmt.Errorf("not found")
		}
		return res.Entries[0], nil
	}

	// Who the account is: its own SID and those of every group it is in.
	mine := map[string]string{
		"S-1-5-11": "Authenticated Users", "S-1-1-0": "Everyone",
		"S-1-5-32-554": "Pre-Windows 2000 Compatible Access",
	}
	name := account
	if i := strings.IndexAny(name, "@"); i >= 0 {
		name = name[:i]
	}
	if i := strings.LastIndex(name, "\\"); i >= 0 {
		name = name[i+1:]
	}
	user, err := base(ad.RootDSE.DefaultNamingContext, fmt.Sprintf("(|(sAMAccountName=%s)(userPrincipalName=%s))", ldap.EscapeFilter(name), ldap.EscapeFilter(account)),
		ldap.ScopeWholeSubtree, []string{"objectSid"})
	if err != nil {
		fmt.Fprintf(w, "  could not find the account in the directory: %v\n", err)
	} else {
		mine[sidString(user.GetRawAttributeValue("objectSid"))] = "the account itself"
		if tg, err := base(user.DN, "(objectClass=*)", ldap.ScopeBaseObject, []string{"tokenGroups"}); err == nil {
			for _, raw := range tg.GetRawAttributeValues("tokenGroups") {
				sid := sidString(raw)
				if _, known := mine[sid]; !known {
					mine[sid] = "a group the account is in"
				}
			}
		}
		fmt.Fprintf(w, "  account: %s\n  member of %d groups (nested included)\n", user.DN, len(mine)-4)
	}

	sdFlags := ldap.NewControlMicrosoftSDFlags()
	sdFlags.ControlValue = sdFlagOwner | sdFlagDACL
	entry, err := base(container, "(objectClass=*)", ldap.ScopeBaseObject,
		[]string{"isDeleted", "whenChanged", "nTSecurityDescriptor"}, ldap.NewControlMicrosoftShowDeleted(), sdFlags)
	if err != nil {
		fmt.Fprintf(w, "  could not read the container: %v\n", err)
		return
	}
	fmt.Fprintf(w, "  can read the container's properties (READ PROPERTY): %t\n", entry.GetAttributeValue("isDeleted") != "")

	raw := entry.GetRawAttributeValue("nTSecurityDescriptor")
	if len(raw) == 0 {
		fmt.Fprintf(w, "  can read the container's access list: false\n")
		return
	}
	sd, err := gontsd.Parse(raw, nil)
	if err != nil || sd.DACL == nil {
		fmt.Fprintf(w, "  could not parse the container's access list: %v\n", err)
		return
	}
	if sd.OwnerSID != nil {
		fmt.Fprintf(w, "  container owner: %s\n", sd.OwnerSID.Value)
	}
	fmt.Fprintf(w, "  access list (%d entries); those that apply to the account are marked *\n", len(sd.DACL.ACEs))
	for _, ace := range sd.DACL.ACEs {
		sid := ""
		if ace.SID() != nil {
			sid = ace.SID().Value
		}
		mark, who := " ", ""
		if why, ok := mine[sid]; ok {
			mark, who = "*", "  <- "+why
		}
		fmt.Fprintf(w, "   %s %-22s %-48s %s%s\n", mark, ace.Type().String(), sid, strings.Join(ace.Mask().Names(), ","), who)
	}
}

// deletedObjectsDN names the domain's Deleted Objects container. The
// container is found through the head of the domain partition, not through
// the configured base DN, which may be an OU.
func (ad *ActiveDirectoryInstance) deletedObjectsDN() string {
	return fmt.Sprintf("<WKGUID=%s,%s>", deletedObjectsWKGUID, ad.RootDSE.DefaultNamingContext)
}

// BaseDNIsDomain reports whether LDAP_BASEDN is the domain the domain
// controller reported, ignoring differences in case and spacing. Otherwise
// the Deleted Objects container is outside what is polled.
func (ad *ActiveDirectoryInstance) BaseDNIsDomain() bool {
	base, err := ldap.ParseDN(ad.BaseDn)
	if err != nil {
		return false
	}
	domain, err := ldap.ParseDN(ad.RootDSE.DefaultNamingContext)
	if err != nil {
		return false
	}
	return base.EqualFold(domain)
}

// CanReadDeletedObjects reports whether the account can read the domain's
// Deleted Objects container. Without that, deleted objects are invisible to
// it and a poll never shows a deletion.
func (ad *ActiveDirectoryInstance) CanReadDeletedObjects() (bool, error) {
	res, err := ad.client.Search(ldap.NewSearchRequest(
		ad.deletedObjectsDN(),
		ldap.ScopeBaseObject, ldap.NeverDerefAliases, 0, 0, false,
		"(objectClass=*)", []string{"isDeleted"},
		[]ldap.Control{ldap.NewControlMicrosoftShowDeleted()},
	))
	if err != nil {
		return false, err
	}
	return len(res.Entries) > 0 && res.Entries[0].GetAttributeValue("isDeleted") != "", nil
}
