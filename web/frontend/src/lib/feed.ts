// Keeping the change feed up to date without leaving holes in it.

import type { Feed, FeedItem } from './types';

export interface NewerChanges {
    /** Changes newer than the ones shown, newest first. */
    items: FeedItem[];
    /**
     * Whether the items reach all the way to the ones shown. When false,
     * there are more changes in between that were not fetched.
     */
    complete: boolean;
}

/**
 * Fetches the changes newer than newestShown, a page at a time, until it
 * reaches a change that is already shown or has fetched maxPages pages.
 *
 * The feed is ordered by version_id, newest first.
 */
export async function fetchNewer(
    fetchPage: (offset: number) => Promise<Feed>,
    newestShown: number,
    maxPages: number
): Promise<NewerChanges> {
    const items: FeedItem[] = [];
    let offset = 0;
    for (let page = 0; page < maxPages; page++) {
        const feed = await fetchPage(offset);
        for (const item of feed.items) {
            if (item.version_id <= newestShown) return { items, complete: true };
            // A change recorded between two requests moves the rest down, so
            // the next page can repeat what the last one ended with.
            const last = items.at(-1);
            if (!last || item.version_id < last.version_id) items.push(item);
        }
        if (!feed.has_more) return { items, complete: true };
        offset += feed.items.length;
    }
    return { items, complete: false };
}
