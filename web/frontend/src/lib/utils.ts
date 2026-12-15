export function extractName(dn: string): string {
  const match = dn.match(/^([A-Za-z]+)=([^,]+)/i);
  return match ? match[2] : dn.split(',')[0] || dn;
}

export function extractType(objectType: string | undefined): string {
  if (!objectType) return 'unknown';
  const match = objectType.match(/^CN=([^,]+)/i);
  return match ? match[1] : objectType;
}

export function formatDate(dateStr: string | undefined): string {
  if (!dateStr) return '';
  const date = new Date(dateStr);
  return date.toLocaleString('en-US', {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  });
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
