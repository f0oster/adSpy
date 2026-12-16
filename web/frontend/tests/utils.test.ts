import { expect, test } from 'bun:test';
import { summarizeAttributes } from '../src/lib/utils';

test('replication and backup bookkeeping is summarized as technical', () => {
    const routine = ['dSASignature', 'replUpToDateVector', 'repsFrom', 'uSNChanged', 'whenChanged'];
    expect(summarizeAttributes(routine)).toBe('technical attributes only');
    expect(summarizeAttributes([...routine, 'gPLink'])).toBe('gPLink');
});
