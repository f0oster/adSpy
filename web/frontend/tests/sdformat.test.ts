import { expect, test } from 'bun:test';
import { formatControlFlags } from '../src/lib/sdformat';

test('each control flag has its documented name', () => {
    const documented: Record<number, string> = {
        0x0001: 'OWNER_DEFAULTED',
        0x0002: 'GROUP_DEFAULTED',
        0x0004: 'DACL_PRESENT',
        0x0008: 'DACL_DEFAULTED',
        0x0010: 'SACL_PRESENT',
        0x0020: 'SACL_DEFAULTED',
        0x0100: 'DACL_AUTO_INHERIT_REQ',
        0x0200: 'SACL_AUTO_INHERIT_REQ',
        0x0400: 'DACL_AUTO_INHERITED',
        0x0800: 'SACL_AUTO_INHERITED',
        0x1000: 'DACL_PROTECTED',
        0x2000: 'SACL_PROTECTED',
        0x4000: 'RM_CONTROL_VALID',
        0x8000: 'SELF_RELATIVE',
    };
    for (const [bit, name] of Object.entries(documented)) {
        const value = Number(bit);
        expect(formatControlFlags(value)).toBe(`${name} [0x${value.toString(16).padStart(4, '0')}]`);
    }
});

test('disabling inheritance is shown as protected, not as inherited', () => {
    expect(formatControlFlags(0x8404)).toBe('DACL_PRESENT, DACL_AUTO_INHERITED, SELF_RELATIVE [0x8404]');
    expect(formatControlFlags(0x9004)).toBe('DACL_PRESENT, DACL_PROTECTED, SELF_RELATIVE [0x9004]');
});

test('missing and empty flags', () => {
    expect(formatControlFlags(undefined)).toBe('(none)');
    expect(formatControlFlags(0)).toBe('[0x0000]');
});
