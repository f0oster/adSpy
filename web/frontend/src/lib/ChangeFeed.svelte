<script lang="ts">
    import { onMount, untrack } from 'svelte';
    import { fetchChanges, fetchChangedAttributes, fetchObjectTypes } from './api';
    import { fetchNewer } from './feed';
    import { healthMonitor } from './health.svelte';
    import type { FeedItem } from './types';
    import {
        extractName, extractType, formatTime, formatDay, formatRelative, formatFullDate, getErrorMessage,
        localInputToRFC3339, summarizeAttributes, isTombstone, changeLabels, changeTone, parentPath,
    } from './utils';
    import { router, links } from './router.svelte';

    const PAGE_SIZE = 50;
    const REFRESH_MS = 15_000;
    // How far a refresh goes back to reach the changes already shown. Past
    // this, the feed starts again from the newest changes.
    const MAX_REFRESH_PAGES = 10;

    let items: FeedItem[] = $state([]);
    let hasMore = $state(false);
    let loading = $state(true);
    let loadingMore = $state(false);
    let error: string | null = $state(null);

    // The filters. They are kept in the URL, so a filtered feed can be
    // bookmarked and shared.
    let search = $state('');
    let attribute = $state('');
    let objectType = $state('');
    let changeType = $state('');
    let since = $state('');
    let until = $state('');

    let autoRefresh = $state(true);
    let now = $state(Date.now());

    let attributeNames: string[] = $state([]);
    let objectTypes: string[] = $state([]);

    // Guards against an older, slower request overwriting a newer one.
    let requestId = 0;
    let refreshing = false;
    let typingTimeout: ReturnType<typeof setTimeout> | undefined;

    function currentQuery(): Record<string, string> {
        return {
            search: search.trim(),
            attribute: attribute.trim(),
            type: objectType,
            change_type: changeType,
            since,
            until,
        };
    }

    function requestParams() {
        return {
            search: search.trim(),
            attribute: attribute.trim(),
            type: objectType,
            changeType,
            since: localInputToRFC3339(since),
            until: localInputToRFC3339(until),
        };
    }

    // "From" later than "To" can match nothing.
    let rangeInverted = $derived(Boolean(since && until && new Date(since) > new Date(until)));

    let filtered = $derived(Boolean(search.trim() || attribute.trim() || objectType || changeType || since || until));

    // The query of the URL the filters were last written to. When the URL
    // shows something else, it was changed from outside (a link, or the
    // back button) and the filters follow it.
    let writtenQuery: string | null = null;

    $effect(() => {
        const route = router.current;
        if (route.name !== 'changes') return;
        const query = links.changes(route.query);
        if (query !== writtenQuery) {
            search = route.query.search ?? '';
            attribute = route.query.attribute ?? '';
            objectType = route.query.type ?? '';
            // A link may carry a kind of change that does not exist.
            const kind = route.query.change_type ?? '';
            changeType = kind === 'baseline' || kind in changeLabels ? kind : '';
            since = route.query.since ?? '';
            until = route.query.until ?? '';
            writtenQuery = query;
        }
        // Reload only when the URL changes, not on every keystroke.
        untrack(load);
    });

    /** Puts the filters in the URL, which reloads the feed. */
    function applyFilters() {
        const href = links.changes(currentQuery());
        if (href === writtenQuery) return;
        writtenQuery = href;
        router.replace(href);
    }

    function onTyping() {
        if (typingTimeout) clearTimeout(typingTimeout);
        typingTimeout = setTimeout(applyFilters, 300);
    }

    function clearFilters() {
        search = '';
        attribute = '';
        objectType = '';
        changeType = '';
        since = '';
        until = '';
        applyFilters();
    }

    async function load() {
        const id = ++requestId;
        loading = true;
        error = null;
        try {
            const feed = await fetchChanges({ ...requestParams(), limit: PAGE_SIZE, offset: 0 });
            if (id !== requestId) return;
            items = feed.items;
            hasMore = feed.has_more;
            now = Date.now();
        } catch (e) {
            if (id !== requestId) return;
            error = getErrorMessage(e);
            items = [];
            hasMore = false;
        } finally {
            if (id === requestId) loading = false;
        }
    }

    async function loadMore() {
        const oldest = items.at(-1);
        if (loadingMore || !oldest) return;
        const id = requestId;
        loadingMore = true;
        try {
            const feed = await fetchChanges({ ...requestParams(), limit: PAGE_SIZE, before: oldest.version_id });
            if (id !== requestId) return;
            items = [...items, ...feed.items];
            hasMore = feed.has_more;
        } catch (e) {
            error = getErrorMessage(e);
        } finally {
            loadingMore = false;
        }
    }

    /** Adds changes recorded since the feed was loaded to the top. */
    async function refresh() {
        if (loading || loadingMore || refreshing || document.hidden) return;
        const id = requestId;
        const params = requestParams();
        refreshing = true;
        try {
            const newer = await fetchNewer(
                (offset) => fetchChanges({ ...params, limit: PAGE_SIZE, offset }),
                items[0]?.version_id ?? 0,
                // An empty feed has nothing to reach: the first page will do.
                items.length > 0 ? MAX_REFRESH_PAGES : 1
            );
            if (id !== requestId) return;
            if (newer.complete) {
                if (newer.items.length > 0) items = [...newer.items, ...items];
            } else {
                // Too many to catch up with. Keeping the older ones would
                // leave a hole, so "Show older changes" leads to them. An
                // older page still on its way no longer fits the list.
                requestId++;
                items = newer.items;
                hasMore = true;
            }
            now = Date.now();
        } catch {
            // The health banner reports a server that cannot be reached.
        } finally {
            refreshing = false;
        }
    }

    // When a change happened. An object seen for the first time has no
    // change to date: the time shown is when adSpy first saw it, which is
    // also what the feed is ordered by.
    function itemTime(item: FeedItem): string {
        return item.change_type === 'baseline' ? item.observed_at : (item.when_changed ?? item.observed_at);
    }

    function isRecent(time: string, now: number): boolean {
        return now - new Date(time).getTime() < 24 * 60 * 60 * 1000;
    }

    onMount(() => {
        fetchChangedAttributes().then((names) => (attributeNames = names)).catch(() => {});
        fetchObjectTypes().then((types) => (objectTypes = types)).catch(() => {});
        const timer = setInterval(() => {
            if (autoRefresh) refresh();
        }, REFRESH_MS);
        return () => {
            clearInterval(timer);
            if (typingTimeout) clearTimeout(typingTimeout);
        };
    });
</script>

<div class="page-head">
    <div>
        <h1>Recent changes</h1>
        <p>What changed in the directory, newest first.</p>
    </div>
    <label class="auto-refresh">
        <input type="checkbox" bind:checked={autoRefresh} />
        Show new changes as they arrive
    </label>
</div>

<section class="panel filters" aria-label="Filters">
    <label class="field">
        Object
        <input type="text" placeholder="Name or DN" bind:value={search} oninput={onTyping} />
    </label>
    <label class="field">
        Attribute
        <input type="text" list="changed-attributes" placeholder="Any" bind:value={attribute} oninput={onTyping} />
        <datalist id="changed-attributes">
            {#each attributeNames as name}
                <option value={name}></option>
            {/each}
        </datalist>
    </label>
    <label class="field">
        Object type
        <select bind:value={objectType} onchange={applyFilters}>
            <option value="">Any</option>
            {#each objectTypes as type}
                <option value={type}>{extractType(type)}</option>
            {/each}
            <!-- A link may name a type no object has. Show it, so the
                 filter in force is visible. -->
            {#if objectType && !objectTypes.includes(objectType)}
                <option value={objectType}>{extractType(objectType)} (no such objects)</option>
            {/if}
        </select>
    </label>
    <label class="field">
        Change
        <select bind:value={changeType} onchange={applyFilters}>
            <option value="">Everything except first seen</option>
            <option value="created">Created</option>
            <option value="modified">Modified</option>
            <option value="moved">Moved or renamed</option>
            <option value="deleted">Deleted</option>
            <option value="restored">Restored</option>
            <option value="baseline">Baseline (first seen)</option>
        </select>
    </label>
    <label class="field">
        From
        <input type="datetime-local" bind:value={since} onchange={applyFilters} />
    </label>
    <label class="field">
        To
        <input type="datetime-local" bind:value={until} onchange={applyFilters} />
    </label>
    {#if filtered}
        <button class="clear" onclick={clearFilters}>Clear filters</button>
    {/if}
</section>

{#if loading}
    <div class="empty">Loading changes...</div>
{:else if error && items.length === 0}
    <div class="empty error">{error}</div>
{:else if items.length === 0}
    <div class="empty">
        {#if rangeInverted}
            <strong>Nothing can match</strong>
            The "From" time is after the "To" time. Swap them to see changes.
        {:else if filtered}
            <strong>No changes match these filters</strong>
            <button class="link-btn" onclick={clearFilters}>Clear filters</button>
        {:else}
            <strong>No changes have been recorded yet</strong>
            {#if healthMonitor.health?.status === 'syncing' && healthMonitor.health.first_sync}
                The initial sync is still running. Changes appear here once it has finished.
            {:else}
                Changes appear here once the poller has seen them.
            {/if}
        {/if}
    </div>
{:else}
    <section class="panel list">
        <ul>
            {#each items as item, i (item.version_id)}
                {@const time = itemTime(item)}
                {@const day = formatDay(time, now)}
                {#if i === 0 || formatDay(itemTime(items[i - 1]), now) !== day}
                    <li class="day label">{day}</li>
                {/if}
                <li>
                    <a class="item" href={links.version(item.object_id, item.version_id)}>
                        <span class="when" title={formatFullDate(time)}>
                            {formatTime(time)}
                            {#if isRecent(time, now)}
                                <span class="ago">{formatRelative(time, now)}</span>
                            {/if}
                        </span>
                        <span class="kind">
                            <span class="tag {changeTone[item.change_type] ?? ''}">{changeLabels[item.change_type] ?? item.change_type}</span>
                        </span>
                        <span class="what">
                            <span class="name" title={item.dn}>
                                <strong>{extractName(item.dn)}</strong>
                                {#if item.object_deleted || isTombstone(item.dn, item.object_type)}
                                    <span class="tag red">Deleted</span>
                                {/if}
                                {#if parentPath(item.dn)}
                                    <span class="path">{parentPath(item.dn)}</span>
                                {/if}
                            </span>
                            {#if item.attributes.length > 0}
                                <span class="attributes" title={item.attributes.join(', ')}>
                                    {summarizeAttributes(item.attributes)}
                                </span>
                            {/if}
                        </span>
                        <span class="type"><span class="tag" title={item.object_type}>{extractType(item.object_type)}</span></span>
                    </a>
                </li>
            {/each}
        </ul>
    </section>
    {#if error}
        <p class="error-text">{error}</p>
    {/if}
    {#if hasMore}
        <button class="load-more" onclick={loadMore} disabled={loadingMore}>
            {loadingMore ? 'Loading...' : 'Show older changes'}
        </button>
    {/if}
{/if}

<style>
    .auto-refresh {
        display: flex;
        align-items: center;
        gap: 8px;
        color: var(--muted);
        font-size: 13px;
        cursor: pointer;
    }

    .auto-refresh input {
        accent-color: var(--accent);
    }

    .filters {
        display: grid;
        grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
        gap: 12px;
        padding: 14px 16px;
        align-items: end;
        overflow: visible;
    }

    .clear {
        height: 34px;
        justify-self: start;
    }

    ul {
        list-style: none;
        margin: 0;
        padding: 0;
    }

    .day {
        padding: 9px 20px 7px;
        background: var(--inset);
        border-top: 1px solid var(--line);
    }

    li:first-child.day {
        border-top: 0;
    }

    .item {
        display: grid;
        grid-template-columns: 124px 132px minmax(0, 1fr) auto;
        gap: 14px;
        align-items: baseline;
        padding: 9px 20px;
        border-top: 1px solid var(--line);
        color: var(--text);
    }

    .item:hover {
        background: var(--surface2);
        text-decoration: none;
    }

    .when {
        color: var(--muted);
        font-size: 13px;
        font-variant-numeric: tabular-nums;
        white-space: nowrap;
    }

    .ago {
        font-size: 11px;
        margin-left: 6px;
    }

    .what {
        min-width: 0;
        display: flex;
        flex-direction: column;
    }

    .name {
        display: flex;
        align-items: baseline;
        gap: 8px;
        flex-wrap: wrap;
        min-width: 0;
    }

    .name strong {
        font-weight: 600;
        overflow-wrap: anywhere;
    }

    .path {
        color: var(--muted);
        font-size: 12px;
    }

    .attributes {
        font-family: var(--mono);
        font-size: 12px;
        color: var(--muted);
        overflow: hidden;
        text-overflow: ellipsis;
        white-space: nowrap;
    }

    .load-more {
        display: block;
        margin: 0 auto;
    }

    @media (max-width: 820px) {
        /* Each change becomes two lines: when and what kind, then what. */
        .item {
            grid-template-columns: auto auto minmax(0, 1fr);
            gap: 4px 12px;
            padding: 10px 14px;
        }

        .what {
            grid-column: 1 / -1;
            grid-row: 2;
        }

        .type {
            justify-self: end;
        }

        .day {
            padding-left: 14px;
            padding-right: 14px;
        }

        .attributes {
            white-space: normal;
        }
    }
</style>
