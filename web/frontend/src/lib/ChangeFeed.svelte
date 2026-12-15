<script lang="ts">
    import { onMount } from 'svelte';
    import { fetchChanges, fetchChangedAttributes, fetchObjectTypes } from './api';
    import type { FeedItem } from './types';
    import { extractName, extractType, formatDate, formatFullDate, getErrorMessage, localInputToRFC3339 } from './utils';
    import { links } from './router.svelte';

    const PAGE_SIZE = 50;
    // How many attribute names to list on one feed entry before summarising.
    const MAX_ATTRIBUTES_SHOWN = 6;

    let items: FeedItem[] = $state([]);
    let hasMore = $state(false);
    let loading = $state(true);
    let loadingMore = $state(false);
    let error: string | null = $state(null);

    let attribute = $state('');
    let objectType = $state('');
    let changeType = $state('');
    let since = $state('');
    let until = $state('');

    let attributeNames: string[] = $state([]);
    let objectTypes: string[] = $state([]);

    // Guards against an older, slower request overwriting a newer one.
    let requestId = 0;
    let attributeTimeout: ReturnType<typeof setTimeout> | undefined;

    function filters() {
        return {
            attribute: attribute.trim(),
            type: objectType,
            changeType,
            since: localInputToRFC3339(since),
            until: localInputToRFC3339(until),
        };
    }

    let filtered = $derived(Boolean(attribute.trim() || objectType || changeType || since || until));

    async function load() {
        const id = ++requestId;
        loading = true;
        error = null;
        try {
            const feed = await fetchChanges({ ...filters(), limit: PAGE_SIZE, offset: 0 });
            if (id !== requestId) return;
            items = feed.items;
            hasMore = feed.has_more;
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
        if (loadingMore) return;
        const id = requestId;
        loadingMore = true;
        try {
            const feed = await fetchChanges({ ...filters(), limit: PAGE_SIZE, offset: items.length });
            if (id !== requestId) return;
            // New changes may have arrived since the first page, shifting
            // the offsets; skip anything already shown.
            const shown = new Set(items.map((item) => item.version_id));
            items = [...items, ...feed.items.filter((item) => !shown.has(item.version_id))];
            hasMore = feed.has_more;
        } catch (e) {
            error = getErrorMessage(e);
        } finally {
            loadingMore = false;
        }
    }

    function onAttributeInput() {
        if (attributeTimeout) clearTimeout(attributeTimeout);
        attributeTimeout = setTimeout(load, 300);
    }

    function clearFilters() {
        attribute = '';
        objectType = '';
        changeType = '';
        since = '';
        until = '';
        load();
    }

    onMount(() => {
        load();
        fetchChangedAttributes().then((names) => (attributeNames = names)).catch(() => {});
        fetchObjectTypes().then((types) => (objectTypes = types)).catch(() => {});
        return () => {
            if (attributeTimeout) clearTimeout(attributeTimeout);
        };
    });
</script>

<div class="feed">
    <header class="feed-header">
        <h2>Recent changes</h2>
        <div class="filters">
            <label>
                Attribute
                <input
                    type="text"
                    list="changed-attributes"
                    placeholder="Any"
                    bind:value={attribute}
                    oninput={onAttributeInput}
                />
                <datalist id="changed-attributes">
                    {#each attributeNames as name}
                        <option value={name}></option>
                    {/each}
                </datalist>
            </label>
            <label>
                Object type
                <select bind:value={objectType} onchange={load}>
                    <option value="">Any</option>
                    {#each objectTypes as type}
                        <option value={type}>{extractType(type)}</option>
                    {/each}
                </select>
            </label>
            <label>
                Change
                <select bind:value={changeType} onchange={load}>
                    <option value="">Created, modified, moved</option>
                    <option value="created">Created</option>
                    <option value="modified">Modified</option>
                    <option value="moved">Moved or renamed</option>
                    <option value="baseline">Baseline (first seen)</option>
                </select>
            </label>
            <label>
                From
                <input type="datetime-local" bind:value={since} onchange={load} />
            </label>
            <label>
                To
                <input type="datetime-local" bind:value={until} onchange={load} />
            </label>
            {#if filtered}
                <button class="clear" onclick={clearFilters}>Clear filters</button>
            {/if}
        </div>
    </header>

    <div class="feed-list">
        {#if loading}
            <div class="status">Loading changes...</div>
        {:else if error && items.length === 0}
            <div class="status error">{error}</div>
        {:else if items.length === 0}
            <div class="status">
                {filtered
                    ? 'No changes match these filters.'
                    : 'No changes have been recorded yet. Changes appear here once the poller has seen them.'}
            </div>
        {:else}
            <ul>
                {#each items as item (item.version_id)}
                    <li>
                        <a class="item" href={links.version(item.object_id, item.version_id)}>
                            <span class="when" title={formatFullDate(item.when_changed ?? item.observed_at)}>
                                {formatDate(item.when_changed ?? item.observed_at)}
                            </span>
                            <span class="change-type {item.change_type}">{item.change_type}</span>
                            <span class="type-badge" title={item.object_type}>{extractType(item.object_type)}</span>
                            <span class="what">
                                <span class="name" title={item.dn}>{extractName(item.dn)}</span>
                                {#if item.attributes.length > 0}
                                    <span class="attributes">
                                        {item.attributes.slice(0, MAX_ATTRIBUTES_SHOWN).join(', ')}{#if item.attributes.length > MAX_ATTRIBUTES_SHOWN}, and {item.attributes.length - MAX_ATTRIBUTES_SHOWN} more{/if}
                                    </span>
                                {/if}
                            </span>
                        </a>
                    </li>
                {/each}
            </ul>
            {#if error}
                <div class="status error">{error}</div>
            {/if}
            {#if hasMore}
                <button class="load-more" onclick={loadMore} disabled={loadingMore}>
                    {loadingMore ? 'Loading...' : 'Show older changes'}
                </button>
            {/if}
        {/if}
    </div>
</div>

<style>
    .feed {
        display: flex;
        flex-direction: column;
        height: 100%;
        overflow: hidden;
    }

    .feed-header {
        padding-bottom: 1rem;
        margin-bottom: 1rem;
        border-bottom: 1px solid var(--border-subtle);
    }

    h2 {
        margin: 0 0 1rem;
        font-size: 1.25rem;
        font-weight: 500;
        color: var(--text-primary);
    }

    .filters {
        display: flex;
        flex-wrap: wrap;
        align-items: flex-end;
        gap: 0.75rem 1rem;
    }

    label {
        display: flex;
        flex-direction: column;
        gap: 0.25rem;
        font-size: 0.75rem;
        color: var(--text-muted);
    }

    input,
    select {
        padding: 0.45rem 0.6rem;
        min-width: 10rem;
        background: var(--bg-surface);
        border: 1px solid var(--border-medium);
        border-radius: 6px;
        color: var(--text-primary);
        font: inherit;
        font-size: 0.85rem;
        color-scheme: dark;
    }

    input:focus,
    select:focus {
        outline: none;
        border-color: var(--accent-primary);
    }

    .clear {
        padding: 0.45rem 0.75rem;
        background: none;
        border: 1px solid var(--border-medium);
        border-radius: 6px;
        color: var(--text-secondary);
        font-size: 0.85rem;
        cursor: pointer;
    }

    .clear:hover {
        color: var(--text-primary);
        background: var(--bg-hover);
    }

    .feed-list {
        flex: 1;
        overflow-y: auto;
    }

    ul {
        list-style: none;
        margin: 0;
        padding: 0;
    }

    .item {
        display: grid;
        grid-template-columns: 8.5rem 5.5rem 9rem 1fr;
        align-items: baseline;
        gap: 1rem;
        padding: 0.7rem 1rem;
        border-radius: 6px;
        color: var(--text-secondary);
        text-decoration: none;
    }

    .item:hover {
        background: var(--bg-surface);
        color: var(--text-primary);
    }

    .when {
        font-size: 0.85rem;
        color: var(--text-muted);
        white-space: nowrap;
    }

    .change-type {
        font-size: 0.75rem;
        font-weight: 500;
        text-transform: uppercase;
        letter-spacing: 0.04em;
        color: var(--text-secondary);
    }

    .change-type.created {
        color: var(--diff-add);
    }

    .change-type.moved {
        color: var(--diff-move);
    }

    .change-type.baseline {
        color: var(--text-muted);
    }

    .type-badge {
        overflow: hidden;
        font-size: 0.8rem;
        color: var(--accent-primary);
        text-overflow: ellipsis;
        white-space: nowrap;
    }

    .what {
        display: flex;
        flex-direction: column;
        min-width: 0;
    }

    .name {
        overflow: hidden;
        color: var(--text-primary);
        text-overflow: ellipsis;
        white-space: nowrap;
    }

    .attributes {
        overflow: hidden;
        font-size: 0.8rem;
        color: var(--text-muted);
        text-overflow: ellipsis;
        white-space: nowrap;
    }

    .status {
        padding: 3rem 1rem;
        text-align: center;
        color: var(--text-muted);
    }

    .status.error {
        color: var(--diff-remove);
    }

    .load-more {
        display: block;
        width: 100%;
        margin: 1rem 0;
        padding: 0.75rem;
        background: var(--bg-surface);
        border: 1px solid var(--border-subtle);
        border-radius: 8px;
        color: var(--text-secondary);
        cursor: pointer;
    }

    .load-more:hover:not(:disabled) {
        background: var(--bg-hover);
        color: var(--text-primary);
    }
</style>
