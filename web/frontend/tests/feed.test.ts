import { expect, test } from 'bun:test';
import { fetchNewer } from '../src/lib/feed';
import type { Feed, FeedItem } from '../src/lib/types';

const PAGE = 50;

/** A server whose newest change is the given one, counting down to 1. */
function server(newest: number) {
    const state = { newest, requests: 0, onRequest: () => {} };
    const fetchPage = async (offset: number): Promise<Feed> => {
        const start = state.newest - offset;
        const ids = Array.from({ length: PAGE }, (_, i) => start - i).filter((id) => id > 0);
        const feed = {
            items: ids.map((id) => ({ version_id: id }) as FeedItem),
            has_more: start > PAGE,
            limit: PAGE,
            offset,
        };
        state.requests++;
        state.onRequest();
        return feed;
    };
    return { state, fetchPage };
}

const ids = (items: FeedItem[]) => items.map((item) => item.version_id);
const down = (from: number, to: number) => Array.from({ length: from - to + 1 }, (_, i) => from - i);

test('nothing new takes one request', async () => {
    const { state, fetchPage } = server(300);
    expect(await fetchNewer(fetchPage, 300, 10)).toEqual({ items: [], complete: true });
    expect(state.requests).toBe(1);
});

test('more than a page of new changes leaves no hole', async () => {
    const { fetchPage } = server(500);
    const newer = await fetchNewer(fetchPage, 300, 10);
    expect(newer.complete).toBe(true);
    expect(ids(newer.items)).toEqual(down(500, 301));
});

test('changes recorded between requests are neither repeated nor skipped', async () => {
    const { state, fetchPage } = server(500);
    state.onRequest = () => (state.newest += 7);
    const newer = await fetchNewer(fetchPage, 300, 10);
    expect(newer.complete).toBe(true);
    expect(ids(newer.items)).toEqual(down(500, 301));
});

test('too many new changes are reported as incomplete', async () => {
    const { state, fetchPage } = server(5000);
    const newer = await fetchNewer(fetchPage, 300, 10);
    expect(newer.complete).toBe(false);
    expect(ids(newer.items)).toEqual(down(5000, 4501));
    expect(state.requests).toBe(10);
});

test('stops at the end of the feed when the shown changes are gone', async () => {
    const { fetchPage } = server(30);
    const newer = await fetchNewer(fetchPage, 0, 10);
    expect(newer).toMatchObject({ complete: true });
    expect(ids(newer.items)).toEqual(down(30, 1));
});
