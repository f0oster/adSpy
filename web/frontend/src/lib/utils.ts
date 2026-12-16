/** Splits a distinguished name at its commas, leaving escaped ones alone. */
function splitDN(dn: string): string[] {
  return dn.match(/(?:\\.|[^,\\])+/g) ?? [dn];
}

/** Reads one part of a DN as text: "Smith\, John" is "Smith, John". */
function unescapeDNValue(value: string): string {
  return value
    .replace(/\\([0-9A-Fa-f]{2})/g, (_, hex) => String.fromCharCode(parseInt(hex, 16)))
    .replace(/\\(.)/g, '$1');
}

/**
 * The object's own name: the value of the first part of its DN. A deleted
 * object is renamed to "name<newline>DEL:guid"; only the name is returned.
 */
export function extractName(dn: string): string {
  const first = splitDN(dn)[0] ?? dn;
  const eq = first.indexOf('=');
  const name = unescapeDNValue(eq >= 0 ? first.slice(eq + 1) : first);
  return name.split('\nDEL:')[0];
}

/**
 * Where an object sits, nearest container last: "Accounts / Staff" for
 * CN=Meg,OU=Staff,OU=Accounts,DC=example,DC=com. It tells apart objects
 * that share a name. Empty for an object at the top of its partition.
 */
export function parentPath(dn: string): string {
  return splitDN(dn)
    .slice(1)
    .filter((part) => !/^dc=/i.test(part.trim()))
    .map((part) => unescapeDNValue(part.trim().replace(/^[A-Za-z]+=/, '')))
    .reverse()
    .join(' / ');
}

export function extractType(objectType: string | undefined): string {
  if (!objectType) return 'unknown';
  // An object already deleted when first seen: its tombstone has no type.
  if (objectType === 'deletedObject') return 'Deleted object';
  const match = objectType.match(/^CN=([^,]+)/i);
  return match ? match[1] : objectType;
}

/** A short date. The year is included unless it is the current one. */
export function formatDate(dateStr: string | undefined): string {
  if (!dateStr) return '';
  const date = new Date(dateStr);
  return date.toLocaleString(undefined, {
    year: date.getFullYear() === new Date().getFullYear() ? undefined : 'numeric',
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  });
}

/** How long ago a time was, such as "5 min ago". */
export function formatRelative(dateStr: string | undefined, now: number = Date.now()): string {
  if (!dateStr) return '';
  const seconds = Math.max(0, Math.round((now - new Date(dateStr).getTime()) / 1000));
  if (seconds < 10) return 'just now';
  if (seconds < 60) return `${seconds}s ago`;
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return `${minutes} min ago`;
  const hours = Math.round(minutes / 60);
  if (hours < 24) return `${hours} ${hours === 1 ? 'hour' : 'hours'} ago`;
  const days = Math.round(hours / 24);
  return `${days} ${days === 1 ? 'day' : 'days'} ago`;
}

/** Relative for the last day, a date before that. */
export function formatWhen(dateStr: string | undefined, now: number = Date.now()): string {
  if (!dateStr) return '';
  const age = now - new Date(dateStr).getTime();
  return age < 24 * 60 * 60 * 1000 ? formatRelative(dateStr, now) : formatDate(dateStr);
}

// Attributes the directory maintains itself. They change with nearly every
// version, so the UI keeps them out of the way. They are still recorded.
const TECHNICAL_ATTRIBUTES = new Set(
  [
    'uSNChanged', 'uSNCreated', 'whenChanged', 'dSCorePropagationData', 'replPropertyMetaData',
    // On the head of each partition: replication state, and a signature that
    // is updated by each backup of a domain controller.
    'replUpToDateVector', 'repsFrom', 'repsTo', 'dSASignature',
  ].map((name) => name.toLowerCase())
);

export function isTechnicalAttribute(name: string): boolean {
  return TECHNICAL_ATTRIBUTES.has(name.toLowerCase());
}

/**
 * A one-line summary of the attributes that changed in a version, leaving
 * out the technical ones.
 */
export function summarizeAttributes(names: string[], max = 6): string {
  if (names.length === 0) return '';
  const meaningful = names.filter((name) => !isTechnicalAttribute(name));
  if (meaningful.length === 0) return 'technical attributes only';
  const shown = meaningful.slice(0, max).join(', ');
  const more = meaningful.length - max;
  return more > 0 ? `${shown}, and ${more} more` : shown;
}

/**
 * Whether the DN or type is that of a tombstone. This catches an object that
 * was already deleted when adSpy first saw it; for anything else, use the
 * deleted_at the server sends.
 */
export function isTombstone(dn: string, objectType: string): boolean {
  return objectType === 'deletedObject' || dn.includes('\\0ADEL:');
}

/** A time of day, such as "4:48 pm". */
export function formatTime(dateStr: string | undefined): string {
  if (!dateStr) return '';
  return new Date(dateStr).toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' });
}

/** The day a time falls on: "Today", "Yesterday", or a date. */
export function formatDay(dateStr: string, now: number = Date.now()): string {
  const date = new Date(dateStr);
  const startOfDay = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  const days = Math.round((startOfDay(new Date(now)) - startOfDay(date)) / 86_400_000);
  if (days === 0) return 'Today';
  if (days === 1) return 'Yesterday';
  return date.toLocaleDateString(undefined, {
    weekday: 'short',
    day: 'numeric',
    month: 'short',
    year: date.getFullYear() === new Date(now).getFullYear() ? undefined : 'numeric',
  });
}

/**
 * When a version happened. An object seen for the first time has no change
 * to date: the time is when adSpy first saw it.
 */
export function versionTime(v: { change_type: string; observed_at: string; when_changed?: string }): string {
  return v.change_type === 'baseline' ? v.observed_at : (v.when_changed ?? v.observed_at);
}

// Plain names for attributes people meet often. The LDAP name is always
// shown beside the plain one.
const ATTRIBUTE_LABELS: Record<string, string> = {
  ntsecuritydescriptor: 'Security permissions',
  usnchanged: 'Update sequence number',
  usncreated: 'Creation sequence number',
  whenchanged: 'Last changed',
  whencreated: 'Created',
  dscorepropagationdata: 'Security propagation data',
  replpropertymetadata: 'Replication metadata',
  member: 'Members',
  memberof: 'Member of',
  useraccountcontrol: 'Account control flags',
  samaccountname: 'Logon name',
  userprincipalname: 'User principal name',
  displayname: 'Display name',
  distinguishedname: 'Distinguished name',
  description: 'Description',
  pwdlastset: 'Password last set',
  lastlogontimestamp: 'Last logon',
  accountexpires: 'Account expires',
  serviceprincipalname: 'Service principal names',
  admincount: 'Protected account marker',
  isdeleted: 'Deleted',
  managedby: 'Managed by',
  manager: 'Manager',
  mail: 'Email address',
  primarygroupid: 'Primary group',
  objectcategory: 'Object category',
  objectclass: 'Object class',
  samaccounttype: 'Account type',
  gplink: 'Linked group policies',
  'msds-allowedtoactonbehalfofotheridentity': 'Resource-based delegation',
  'msds-allowedtodelegateto': 'Delegation targets',
  sidhistory: 'SID history',
};

/** A plain name for an attribute, or nothing when it has none. */
export function attributeLabel(name: string): string {
  return ATTRIBUTE_LABELS[name.toLowerCase()] ?? '';
}

/** The plain name of an attribute where it has one, its LDAP name otherwise. */
export function attributeTitle(name: string): string {
  return attributeLabel(name) || name;
}

/** How each kind of change is named in the UI. */
export const changeLabels: Record<string, string> = {
  baseline: 'First seen',
  created: 'Created',
  modified: 'Modified',
  moved: 'Moved or renamed',
  deleted: 'Deleted',
  restored: 'Restored',
};

/** The colour each kind of change is shown in. */
export const changeTone: Record<string, string> = {
  baseline: '',
  created: 'green',
  modified: '',
  moved: 'blue',
  deleted: 'red',
  restored: 'green',
};

/** A readable name for a directory partition. */
export function namingContextLabel(dn: string): string {
  const lower = dn.toLowerCase();
  if (lower.startsWith('cn=schema,cn=configuration,')) return 'Schema';
  if (lower.startsWith('cn=configuration,')) return 'Configuration';
  if (lower.startsWith('dc=domaindnszones,')) return 'DNS zones (domain)';
  if (lower.startsWith('dc=forestdnszones,')) return 'DNS zones (forest)';
  return dn
    .split(',')
    .filter((part) => /^dc=/i.test(part.trim()))
    .map((part) => part.trim().slice(3))
    .join('.') || dn;
}

/** Whether a partition holds ordinary directory objects, not configuration. */
export function isDomainContext(dn: string): boolean {
  return !/^(cn=schema,cn=configuration,|cn=configuration,|dc=domaindnszones,|dc=forestdnszones,)/i.test(dn);
}

// A time as the server writes it: RFC 3339 in UTC.
const RFC3339_PATTERN = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$/;

export function isTimestamp(value: string): boolean {
  return RFC3339_PATTERN.test(value);
}

/**
 * Whether a time is the directory's zero: 1 January 1601, which is what an
 * unset time reads as.
 */
export function isUnsetTimestamp(value: string): boolean {
  return value.startsWith('1601-01-01T');
}

/** A number of things in words: "1 object", "12,400 objects". */
export function formatCount(count: number, noun: string): string {
  return `${count.toLocaleString()} ${noun}${count === 1 ? '' : 's'}`;
}

export function formatFullDate(dateStr: string | undefined): string {
  if (!dateStr) return '';
  return new Date(dateStr).toLocaleString();
}

const SECURITY_DESCRIPTOR_ATTR = 'ntsecuritydescriptor';

export function isSecurityDescriptor(attr: string): boolean {
  return attr.toLowerCase() === SECURITY_DESCRIPTOR_ATTR;
}

export function getBase64Value(value: unknown): string {
  if (typeof value === 'string') {
    return value;
  }
  if (Array.isArray(value) && value.length > 0) {
    return String(value[0]);
  }
  return '';
}

// A distinguished name: one or more "type=value" parts separated by commas,
// ending in a domain component. The check is strict so that ordinary text
// with an equals sign and a comma is not turned into a link.
const DN_PATTERN = /^(?:[A-Za-z][A-Za-z0-9-]*=(?:[^,\\]|\\.)+,)+DC=[^,]+$/i;

export function isDN(value: string): boolean {
  return DN_PATTERN.test(value);
}

const BASE64_TAG = 'base64:';

/** Whether the server stored this value as base64 because it is not text. */
export function isTaggedBase64(value: string): boolean {
  return value.startsWith(BASE64_TAG);
}

/** Turns the value of a datetime-local input into an RFC 3339 time. */
export function localInputToRFC3339(value: string): string {
  if (!value) return '';
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? '' : date.toISOString();
}

export function formatDNValue(value: string): string {
  return isDN(value) ? extractName(value) : value;
}

export function getErrorMessage(error: unknown): string {
  return error instanceof Error ? error.message : 'Unknown error';
}
