// How security descriptor fields are shown, shared by the diff and the
// single-descriptor view.

import type { SIDInfo } from './types';

export function formatSID(sidInfo: SIDInfo | null | undefined): string {
    if (!sidInfo) return '(none)';
    // Some names arrive with the identifier appended; it is shown separately.
    const name = sidInfo.resolved_name?.replace(` (${sidInfo.raw})`, '');
    return name || sidInfo.raw || '(unknown)';
}

const RIGHT_LABELS: Record<string, string> = {
    CREATE_CHILD: 'Create child objects',
    DELETE_CHILD: 'Delete child objects',
    LIST_CONTENTS: 'List contents',
    WRITE_PROPERTY_EXTENDED: 'Validated write',
    READ_PROPERTY: 'Read property',
    WRITE_PROPERTY: 'Write property',
    DELETE_TREE: 'Delete subtree',
    LIST_OBJECT: 'List object',
    CONTROL_ACCESS: 'Extended right',
    DELETE: 'Delete',
    READ_CONTROL: 'Read permissions',
    WRITE_DAC: 'Change permissions',
    WRITE_OWNER: 'Take ownership',
    GENERIC_ALL: 'Full control',
    GENERIC_EXECUTE: 'Generic execute',
    GENERIC_WRITE: 'Generic write',
    GENERIC_READ: 'Generic read',
};

/** A right in plain words: RIGHT_DS_READ_PROPERTY is "Read property". */
export function rightLabel(flag: string): string {
    const short = flag.replace(/^RIGHT_/, '').replace(/^DS_/, '');
    return RIGHT_LABELS[short] ?? short.toLowerCase().replace(/_/g, ' ').replace(/^./, (c) => c.toUpperCase());
}

/** Rights in plain words. */
export function friendlyRights(maskFlags: string[] | undefined): string {
    if (!maskFlags || maskFlags.length === 0) return 'None';
    return maskFlags.map(rightLabel).join(', ');
}

/** How an entry is inherited, from its flags. */
export function formatInheritance(flags: string[] | undefined): string {
    const set = new Set(flags ?? []);
    const parts: string[] = [];
    parts.push(set.has('INHERITED_ACE') ? 'Inherited from a parent' : 'Set on this object');
    const down = set.has('CONTAINER_INHERIT_ACE') || set.has('OBJECT_INHERIT_ACE');
    if (down && set.has('INHERIT_ONLY_ACE')) parts.push('applies to child objects only');
    else if (down) parts.push('also applies to child objects');
    if (set.has('NO_PROPAGATE_INHERIT_ACE')) parts.push('one level only');
    return parts.join(', ');
}

export function accessMaskHex(mask: number | undefined): string {
    return mask === undefined ? '' : '0x' + mask.toString(16).padStart(8, '0');
}

export function formatAceType(typeName: string | undefined): string {
    if (!typeName) return '-';
    // Names as the server sends them: AccessAllowed, AccessDeniedObject, ...
    const named = typeName.match(/^(Access|SystemAudit|SystemAlarm)(Allowed|Denied)?(Callback)?(Object)?$/);
    if (named) {
        const [, family, verdict, callback, object] = named;
        const base = family === 'Access' ? (verdict === 'Denied' ? 'Deny' : 'Allow') : family === 'SystemAudit' ? 'Audit' : 'Alarm';
        const notes = [object && 'object', callback && 'callback'].filter(Boolean).join(', ');
        return notes ? `${base} (${notes})` : base;
    }
    return typeName
        .replace(/^ACCESS_|_ACE$/g, '')
        .replace('SYSTEM_', 'SYS_')
        .replace('DENIED', 'DENY');
}

export function formatControlFlags(flags: number | undefined): string {
    if (flags === undefined) return '(none)';
    const flagNames: [number, string][] = [
        [0x0004, 'PRESENT'],
        [0x0008, 'DEFAULTED'],
        [0x0100, 'TRUSTED'],
        [0x0400, 'AUTO_INHERIT_REQ'],
        [0x1000, 'AUTO_INHERITED'],
        [0x4000, 'PROTECTED'],
    ];
    const matched = flagNames
        .filter(([bit]) => (flags & bit) !== 0)
        .map(([, name]) => name);
    // TODO: Validate control flags are being parsed correctly
    const hex = '0x' + flags.toString(16).padStart(4, '0');
    return matched.length > 0 ? `${matched.join(', ')} [${hex}]` : `[${hex}]`;
}
