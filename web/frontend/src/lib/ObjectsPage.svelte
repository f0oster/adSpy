<script lang="ts">
    import { onDestroy, untrack } from 'svelte';
    import { fetchObjects, fetchObjectTypes, fetchNamingContexts } from './api';
    import type { ADObject, NamingContext } from './types';
    import {
        extractName, extractType, formatFullDate, formatWhen, getErrorMessage, isTombstone,
        namingContextLabel, isDomainContext, parentPath,
    } from './utils';
    import { router, links } from './router.svelte';
    import TypeIcon from './TypeIcon.svelte';

    const LIMIT = 50;

    let objects: ADObject[] = $state([]);
    let total = $state(0);
    let loading = $state(true);
    let error: string | null = $state(null);

    // The filters. They are kept in the URL, so coming back from an object
    // returns to the same place in the list.
    let search = $state('');
    let selectedType = $state('');
    /** The partition shown. Empty means all of them. */
    let selectedContext = $state('');
    let offset = $state(0);

    let objectTypes: string[] = $state([]);
    let namingContexts: NamingContext[] = $state([]);
    // The partition shown when the URL names none: the domain itself. The
    // Configuration and Schema partitions hold thousands of objects few
    // people look for.
    let defaultContext = '';

    const ready = Promise.all([
        fetchObjectTypes().then((types) => (objectTypes = types)).catch(() => {}),
        fetchNamingContexts()
            .then((contexts) => {
                namingContexts = contexts;
                if (contexts.length > 1) defaultContext = contexts.find((nc) => isDomainContext(nc.dn))?.dn ?? '';
            })
            .catch(() => {}),
    ]);

    let requestId = 0;
    let typingTimeout: ReturnType<typeof setTimeout> | undefined;
    // The address the filters were last written to. A different one means
    // it was changed from outside, and the filters follow it.
    let writtenHref: string | null = null;

    function currentQuery(): Record<string, string> {
        return {
            search: search.trim(),
            type: selectedType,
            nc: selectedContext === defaultContext ? '' : selectedContext || 'all',
            offset: offset > 0 ? String(offset) : '',
        };
    }

    $effect(() => {
        const route = router.current;
        if (route.name !== 'objects') return;
        const query = route.query;
        untrack(() => {
            ready.then(() => {
                const href = links.objects(query);
                if (href !== writtenHref) {
                    search = query.search ?? '';
                    selectedType = query.type ?? '';
                    selectedContext = query.nc === 'all' ? '' : (query.nc ?? defaultContext);
                    offset = Math.max(0, Number(query.offset) || 0);
                    writtenHref = href;
                }
                load();
            });
        });
    });

    /** Puts the filters in the address, which reloads the list. */
    function apply() {
        const href = links.objects(currentQuery());
        if (href === writtenHref) return;
        writtenHref = href;
        router.replace(href);
    }

    function filterChanged() {
        offset = 0;
        apply();
    }

    function onTyping() {
        if (typingTimeout) clearTimeout(typingTimeout);
        typingTimeout = setTimeout(filterChanged, 300);
    }

    function page(step: number) {
        offset = Math.max(0, offset + step * LIMIT);
        apply();
        window.scrollTo({ top: 0 });
    }

    async function load() {
        const id = ++requestId;
        loading = true;
        error = null;
        try {
            const result = await fetchObjects({
                type: selectedType,
                search: search.trim(),
                namingContext: selectedContext,
                limit: LIMIT,
                offset,
            });
            if (id !== requestId) return;
            objects = result.objects;
            total = result.total;
        } catch (e) {
            if (id !== requestId) return;
            error = getErrorMessage(e);
            objects = [];
            total = 0;
        } finally {
            if (id === requestId) loading = false;
        }
    }

    onDestroy(() => {
        if (typingTimeout) clearTimeout(typingTimeout);
    });
</script>

<div class="page-head">
    <div>
        <h1>Objects</h1>
        <p>
            {#if loading && total === 0}
                Every object adSpy has recorded.
            {:else}
                {total.toLocaleString()} {total === 1 ? 'object' : 'objects'}, most recently changed first.
            {/if}
        </p>
    </div>
</div>

<section class="panel filters" aria-label="Filters">
    <label class="field wide">
        Search
        <input type="text" placeholder="Name or distinguished name" bind:value={search} oninput={onTyping} />
    </label>
    <label class="field">
        Object type
        <select bind:value={selectedType} onchange={filterChanged}>
            <option value="">All types</option>
            {#each objectTypes as type}
                <option value={type}>{extractType(type)}</option>
            {/each}
        </select>
    </label>
    {#if namingContexts.length > 1}
        <label class="field">
            Directory partition
            <select bind:value={selectedContext} onchange={filterChanged}>
                <option value="">All partitions</option>
                {#each namingContexts as nc}
                    <option value={nc.dn}>{namingContextLabel(nc.dn)} ({nc.objects.toLocaleString()})</option>
                {/each}
            </select>
        </label>
    {/if}
</section>

{#if error}
    <div class="empty error">{error}</div>
{:else if loading && objects.length === 0}
    <div class="empty">Loading objects...</div>
{:else if objects.length === 0}
    <div class="empty">
        <strong>No objects found</strong>
        {search.trim() || selectedType ? 'Nothing matches these filters.' : 'The poller has not recorded any objects here yet.'}
    </div>
{:else}
    <section class="panel list" class:loading aria-busy={loading}>
        <div class="row head label" aria-hidden="true">
            <span>Name</span><span>Type</span><span>Last change recorded</span>
        </div>
        <ul>
            {#each objects as obj (obj.id)}
                <li>
                    <a class="row" href={links.object(obj.id)} title={obj.dn}>
                        <span class="who">
                            <span class="icon"><TypeIcon type={obj.type} size={18} /></span>
                            <span class="text">
                                <span class="name">
                                    <strong>{extractName(obj.dn)}</strong>
                                    {#if obj.deleted_at || isTombstone(obj.dn, obj.type)}
                                        <span class="tag red">Deleted</span>
                                    {/if}
                                </span>
                                {#if parentPath(obj.dn)}
                                    <span class="path">{parentPath(obj.dn)}</span>
                                {/if}
                            </span>
                        </span>
                        <span><span class="tag" title={obj.type}>{extractType(obj.type)}</span></span>
                        <span class="when" title={formatFullDate(obj.updated_at)}>{formatWhen(obj.updated_at)}</span>
                    </a>
                </li>
            {/each}
        </ul>
    </section>
    <div class="pagination">
        <button onclick={() => page(-1)} disabled={offset === 0 || loading}>Previous</button>
        <span class="muted small">
            {(offset + 1).toLocaleString()}–{Math.min(offset + LIMIT, total).toLocaleString()} of {total.toLocaleString()}
        </span>
        <button onclick={() => page(1)} disabled={offset + LIMIT >= total || loading}>Next</button>
    </div>
{/if}

<style>
    .filters {
        display: grid;
        grid-template-columns: minmax(0, 2fr) minmax(0, 1fr) minmax(0, 1fr);
        gap: 12px;
        padding: 14px 16px;
        overflow: visible;
    }

    .list.loading {
        opacity: 0.6;
    }

    ul {
        list-style: none;
        margin: 0;
        padding: 0;
    }

    .row {
        display: grid;
        grid-template-columns: minmax(0, 1fr) 190px 170px;
        gap: 14px;
        align-items: center;
        padding: 8px 20px;
        color: var(--text);
    }

    .row.head {
        padding-top: 9px;
        padding-bottom: 9px;
        background: var(--inset);
    }

    a.row {
        border-top: 1px solid var(--line);
    }

    a.row:hover {
        background: var(--surface2);
        text-decoration: none;
    }

    .who {
        display: flex;
        align-items: center;
        gap: 12px;
        min-width: 0;
    }

    .icon {
        width: 32px;
        height: 32px;
        display: grid;
        place-items: center;
        border-radius: 8px;
        background: var(--accent-bg);
        color: var(--accent);
        flex: none;
    }

    .text {
        min-width: 0;
        display: flex;
        flex-direction: column;
    }

    .name {
        display: flex;
        align-items: baseline;
        gap: 8px;
        flex-wrap: wrap;
    }

    .name strong {
        font-weight: 600;
        overflow-wrap: anywhere;
    }

    .path {
        color: var(--muted);
        font-size: 12px;
        overflow: hidden;
        text-overflow: ellipsis;
        white-space: nowrap;
    }

    .when {
        color: var(--muted);
        font-size: 13px;
        font-variant-numeric: tabular-nums;
    }

    .pagination {
        display: flex;
        align-items: center;
        justify-content: center;
        gap: 16px;
        font-variant-numeric: tabular-nums;
    }

    @media (max-width: 820px) {
        .filters {
            grid-template-columns: 1fr 1fr;
        }

        .filters .wide {
            grid-column: 1 / -1;
        }

        .row {
            grid-template-columns: minmax(0, 1fr) auto;
            padding: 9px 14px;
        }

        .row.head {
            display: none;
        }

        .when {
            grid-column: 1 / -1;
            padding-left: 44px;
            font-size: 12px;
        }
    }
</style>
