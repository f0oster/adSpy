<script lang="ts">
    import { tick, untrack } from 'svelte';
    import { fetchObject, fetchObjectTimeline, ApiError } from './api';
    import VersionDetail from './VersionDetail.svelte';
    import TypeIcon from './TypeIcon.svelte';
    import type { ADObject, TimelineEntry } from './types';
    import {
        extractName, extractType, formatDate, formatFullDate, getErrorMessage, summarizeAttributes, changeLabels,
        isTechnicalAttribute, isTombstone, parentPath, namingContextLabel, versionTime, attributeTitle,
    } from './utils';
    import { router, links } from './router.svelte';

    interface Props {
        objectId: string;
        /** The version the URL names. Without one, the newest is shown. */
        versionId?: number | null;
    }

    let { objectId: objectIdProp, versionId = null }: Props = $props();

    // The parent reads the id from the route, which is replaced on every
    // navigation. Deriving it here means a move between versions of the
    // same object is not mistaken for a move to another object.
    let objectId = $derived(objectIdProp);

    const PAGE_SIZE = 50;
    // Larger pages when working back to an old version named in the URL.
    const SEEK_PAGE_SIZE = 200;

    let object = $state<ADObject | null>(null);
    let objectError: string | null = $state(null);

    let timeline: TimelineEntry[] = $state([]);
    let total = $state(0);
    let loading = $state(false);
    let loadingMore = $state(false);
    let error: string | null = $state(null);
    // Show only the versions that changed this attribute.
    let attributeFilter = $state('');
    let copyStatus = $state('');

    let changedAttributes = $derived(
        (object?.summary?.changed_attributes ?? []).filter((name) => !isTechnicalAttribute(name))
    );
    let allVersions = $derived(object?.summary?.versions ?? total);
    let deleted = $derived(object ? Boolean(object.deleted_at) || isTombstone(object.dn, object.type) : false);

    // Load the object named in the URL, and then its history.
    $effect(() => {
        const id = objectId;
        untrack(() => {
            object = null;
            objectError = null;
            timeline = [];
            total = 0;
            attributeFilter = '';
            copyStatus = '';
            document.title = 'adSpy';
        });
        fetchObject(id)
            .then((found) => {
                if (objectId !== id) return;
                object = found;
                document.title = `${extractName(found.dn)} - adSpy`;
                loadTimeline();
            })
            .catch((e) => {
                if (objectId !== id) return;
                objectError = e instanceof ApiError && (e.status === 404 || e.status === 400)
                    ? 'This object has not been recorded. The link may be wrong, or the data may have been reset.'
                    : getErrorMessage(e);
            });
    });

    async function loadTimeline() {
        const id = objectId;
        loading = true;
        error = null;
        try {
            const page = await fetchObjectTimeline(id, PAGE_SIZE, 0, attributeFilter);
            if (objectId !== id) return;
            timeline = page.versions;
            total = page.total;
        } catch (e) {
            if (objectId !== id) return;
            error = getErrorMessage(e);
            timeline = [];
            total = 0;
        } finally {
            if (objectId === id) loading = false;
        }
    }

    async function loadMore(pageSize = PAGE_SIZE) {
        if (loadingMore) return;
        const id = objectId;
        loadingMore = true;
        try {
            const page = await fetchObjectTimeline(id, pageSize, timeline.length, attributeFilter);
            // Ignore the answer if another object was opened meanwhile.
            if (objectId === id) {
                // A version recorded since the first page shifts the offsets;
                // skip anything already shown.
                const shown = new Set(timeline.map((v) => v.version_id));
                timeline = [...timeline, ...page.versions.filter((v) => !shown.has(v.version_id))];
                total = page.total;
            }
        } catch (e) {
            error = getErrorMessage(e);
        } finally {
            loadingMore = false;
        }
    }

    function applyAttributeFilter() {
        // The version in the URL may not be among the filtered ones.
        if (versionId !== null) router.replace(links.object(objectId));
        loadTimeline();
    }

    let targetLoaded = $derived(versionId !== null && timeline.some((v) => v.version_id === versionId));

    // The URL names a version this object does not have.
    let targetMissing = $derived(
        versionId !== null && !attributeFilter && object !== null && !loading && !loadingMore && !error &&
        !targetLoaded && timeline.length >= total
    );

    let selected = $derived(
        versionId !== null ? timeline.find((v) => v.version_id === versionId) : timeline[0]
    );
    let selectedIndex = $derived(selected ? timeline.indexOf(selected) : -1);

    // The history is paged, so an old version named in the URL may need
    // more pages loaded before it can be shown.
    $effect(() => {
        if (versionId === null || loading || loadingMore || error || targetLoaded || !object) return;
        if (timeline.length < total && !attributeFilter) {
            untrack(() => loadMore(SEEK_PAGE_SIZE));
        }
    });

    // Keep the selected version visible in the list.
    $effect(() => {
        const id = selected?.version_id;
        if (id === undefined) return;
        tick().then(() => {
            const item = document.getElementById(`version-${id}`);
            const list = item?.closest('.version-list');
            if (!item || !list) return;
            const itemBox = item.getBoundingClientRect();
            const listBox = list.getBoundingClientRect();
            if (itemBox.top < listBox.top || itemBox.bottom > listBox.bottom) {
                list.scrollTop += itemBox.top - listBox.top - listBox.height / 3;
            }
        });
    });

    // Choosing a version replaces the address instead of adding to the
    // history, so Back leaves the object in one step.
    function select(id: number) {
        router.replace(links.version(objectId, id));
    }

    // A deletion or restore noticed by the periodic check of the directory,
    // not read from the object itself: no attribute changed with it.
    function isFoundBySweep(entry: TimelineEntry): boolean {
        return (entry.change_type === 'deleted' || entry.change_type === 'restored') && entry.attributes.length === 0;
    }

    function describe(entry: TimelineEntry): string {
        if (entry.change_type === 'baseline') return 'Initial observation';
        if (entry.change_type === 'created') return 'New object';
        if (isFoundBySweep(entry)) {
            return entry.change_type === 'deleted' ? 'No longer in the directory' : 'Found in the directory again';
        }
        const meaningful = entry.attributes.filter((name) => !isTechnicalAttribute(name));
        if (meaningful.length === 1) return attributeTitle(meaningful[0]);
        return summarizeAttributes(entry.attributes, 3);
    }

    async function copyDN() {
        if (!object) return;
        const text = object.dn;
        try {
            if (navigator.clipboard && window.isSecureContext) {
                await navigator.clipboard.writeText(text);
            } else {
                // Browsers offer the clipboard only on secure pages; this
                // older way works on the rest.
                const area = document.createElement('textarea');
                area.value = text;
                area.style.position = 'fixed';
                area.style.opacity = '0';
                document.body.append(area);
                area.select();
                const ok = document.execCommand('copy');
                area.remove();
                if (!ok) throw new Error('copy unavailable');
            }
            copyStatus = 'Copied';
        } catch {
            copyStatus = 'Could not copy. Select the name instead.';
        }
        setTimeout(() => (copyStatus = ''), 2500);
    }
</script>

{#if objectError}
    <div class="empty message"><strong>Object not found</strong>{objectError}</div>
{:else if !object}
    <div class="empty message">Loading object...</div>
{:else}
    <nav class="breadcrumb" aria-label="Where this object is">
        <a href={links.objects()}>Objects</a>
        <span aria-hidden="true">/</span>
        <span>{namingContextLabel(object.naming_context)}</span>
        {#if parentPath(object.dn)}
            <span aria-hidden="true">/</span>
            <span>{parentPath(object.dn)}</span>
        {/if}
    </nav>

    <section class="object-header" aria-label="Object">
        <div class="avatar" class:deleted><TypeIcon type={object.type} size={27} /></div>
        <div class="identity">
            <div class="name-line">
                <h1>{extractName(object.dn)}</h1>
                <span class="tag" title={object.type}>{extractType(object.type)}</span>
                {#if deleted}
                    <span class="tag red" title="This object has been deleted from the directory. Its history is kept.">Deleted</span>
                {/if}
            </div>
            <div class="dn">
                <code>{object.dn}</code>
                <button class="small-btn" onclick={copyDN} aria-label="Copy distinguished name">Copy DN</button>
                <span class="small green" role="status">{copyStatus}</span>
            </div>
            {#if object.summary}
                {@const summary = object.summary}
                <div class="object-meta">
                    <span><strong>{summary.versions.toLocaleString()}</strong> {summary.versions === 1 ? 'version' : 'versions'}</span>
                    <span title="When adSpy first recorded this object. It may have existed before then.">
                        First seen by adSpy <strong>{formatDate(summary.first_seen_at)}</strong>
                    </span>
                    <span title={formatFullDate(summary.last_changed_at)}>
                        Last changed <strong>{formatDate(summary.last_changed_at)}</strong>
                    </span>
                    {#if object.deleted_at}
                        <span title={formatFullDate(object.deleted_at)}>Deleted <strong>{formatDate(object.deleted_at)}</strong></span>
                    {/if}
                </div>
            {/if}
        </div>
    </section>

    <div class="layout">
        <aside class="sidebar">
            <div class="side-title">
                <h3>Version history</h3>
                <span class="small muted">
                    {#if attributeFilter && !loading}
                        {total.toLocaleString()} of {allVersions.toLocaleString()}
                    {:else}
                        {allVersions.toLocaleString()} {allVersions === 1 ? 'version' : 'versions'}
                    {/if}
                </span>
            </div>
            {#if changedAttributes.length > 0 && allVersions > 5}
                <label class="field filter">
                    Versions that changed
                    <select bind:value={attributeFilter} onchange={applyAttributeFilter}>
                        <option value="">anything</option>
                        {#each changedAttributes as name}
                            <option value={name}>{name}</option>
                        {/each}
                    </select>
                </label>
            {/if}
            {#if loading}
                <p class="side-note muted small">Loading history...</p>
            {:else if error && timeline.length === 0}
                <p class="side-note error-text small">{error}</p>
            {:else if timeline.length === 0}
                <p class="side-note muted small">
                    {attributeFilter ? `No version changed ${attributeFilter}.` : 'No history has been recorded.'}
                </p>
            {:else}
                <nav class="version-list" aria-label="Versions of this object">
                    {#each timeline as entry (entry.version_id)}
                        <button
                            class="version {entry.change_type}"
                            id="version-{entry.version_id}"
                            aria-current={selected?.version_id === entry.version_id}
                            onclick={() => select(entry.version_id)}
                        >
                            <span class="dot"></span>
                            <span class="version-text">
                                <span class="version-top">
                                    <strong>{changeLabels[entry.change_type] ?? entry.change_type}</strong>
                                    <span class="version-id">v{entry.number}</span>
                                </span>
                                <span class="version-desc" title={entry.attributes.join(', ')}>{describe(entry)}</span>
                                <span class="version-date" title={formatFullDate(versionTime(entry))}>
                                    {formatDate(versionTime(entry))}
                                </span>
                            </span>
                        </button>
                    {/each}
                    {#if timeline.length < total}
                        <button class="load-more" onclick={() => loadMore()} disabled={loadingMore}>
                            {loadingMore ? 'Loading...' : `Show older (${(total - timeline.length).toLocaleString()} more)`}
                        </button>
                    {/if}
                </nav>
            {/if}
        </aside>

        <section class="main" aria-label="Selected version">
            {#if targetMissing}
                <div class="empty">
                    <strong>This version is not in the history</strong>
                    The link names a version this object does not have. It may have been removed by the retention
                    setting, or the data may have been reset.
                    <p><button class="link-btn" onclick={() => router.replace(links.object(objectId))}>Show the newest version</button></p>
                </div>
            {:else if selected}
                {#key selected.version_id}
                    <VersionDetail
                        entry={selected}
                        newer={timeline[selectedIndex - 1]}
                        older={timeline[selectedIndex + 1]}
                        onselect={select}
                    />
                {/key}
            {:else if loading || loadingMore || versionId !== null}
                <div class="empty">{error ?? 'Loading version...'}</div>
            {:else if error}
                <div class="empty error">{error}</div>
            {:else}
                <div class="empty">
                    {attributeFilter ? `No version changed ${attributeFilter}.` : 'No history has been recorded for this object.'}
                </div>
            {/if}
        </section>
    </div>
{/if}

<style>
    .message {
        margin-top: 40px;
    }

    .breadcrumb {
        display: flex;
        flex-wrap: wrap;
        gap: 6px;
        color: var(--muted);
        font-size: 12px;
        margin-bottom: 18px;
    }

    .object-header {
        display: flex;
        gap: 16px;
        align-items: flex-start;
        margin-bottom: 24px;
    }

    .avatar {
        width: 52px;
        height: 52px;
        border-radius: 12px;
        display: grid;
        place-items: center;
        background: var(--accent-bg);
        color: var(--accent);
        flex: none;
    }

    .avatar.deleted {
        background: var(--red-bg);
        color: var(--red);
    }

    .identity {
        flex: 1;
        min-width: 0;
    }

    .name-line {
        display: flex;
        align-items: center;
        gap: 10px;
        flex-wrap: wrap;
    }

    .dn {
        display: flex;
        align-items: center;
        gap: 8px;
        flex-wrap: wrap;
        margin-top: 8px;
    }

    .dn code {
        min-width: 0;
    }

    .object-meta {
        display: flex;
        flex-wrap: wrap;
        gap: 6px 22px;
        color: var(--muted);
        font-size: 12px;
        margin-top: 10px;
    }

    .object-meta strong {
        color: var(--text);
        font-weight: 600;
    }

    .layout {
        display: grid;
        grid-template-columns: 258px minmax(0, 1fr);
        gap: 24px;
        align-items: start;
    }

    .sidebar {
        border: 1px solid var(--line);
        border-radius: 12px;
        background: var(--surface);
        min-width: 0;
        padding: 16px 10px 10px;
        position: sticky;
        top: 16px;
        display: flex;
        flex-direction: column;
        max-height: calc(100vh - 32px);
    }

    .side-title {
        padding: 0 9px 12px;
        display: flex;
        justify-content: space-between;
        align-items: baseline;
        gap: 8px;
    }

    .side-title h3 {
        font-size: 15px;
        white-space: nowrap;
    }

    .side-title .small {
        white-space: nowrap;
    }

    .filter {
        padding: 0 9px 12px;
    }

    .side-note {
        padding: 4px 9px 10px;
    }

    .version-list {
        display: grid;
        gap: 4px;
        overflow-y: auto;
        min-height: 0;
        padding: 2px;
        margin: -2px;
    }

    .version {
        width: 100%;
        text-align: left;
        background: transparent;
        border-color: transparent;
        padding: 10px 9px;
        display: grid;
        grid-template-columns: 10px minmax(0, 1fr);
        gap: 9px;
    }

    .version:hover:not([aria-current='true']) {
        background: var(--surface2);
        border-color: transparent;
    }

    .version[aria-current='true'] {
        background: var(--accent-bg);
        border-color: var(--accent-line);
    }

    .dot {
        height: 7px;
        width: 7px;
        border-radius: 50%;
        background: #878c9e;
        margin-top: 7px;
    }

    .version[aria-current='true'] .dot {
        background: var(--accent);
    }

    .version.deleted .dot {
        background: var(--red);
    }

    .version.restored .dot,
    .version.created .dot {
        background: var(--green);
    }

    .version.moved .dot {
        background: var(--blue);
    }

    .version-text {
        display: flex;
        flex-direction: column;
        min-width: 0;
    }

    .version-top {
        display: flex;
        justify-content: space-between;
        gap: 6px;
        align-items: baseline;
    }

    .version strong {
        font-size: 13px;
        font-weight: 600;
    }

    .version-id {
        font-size: 11px;
        color: var(--muted);
        font-family: var(--mono);
    }

    .version-desc {
        font-size: 12px;
        color: var(--muted);
        margin-top: 2px;
        overflow: hidden;
        text-overflow: ellipsis;
        white-space: nowrap;
    }

    .version-date {
        font-size: 11px;
        color: var(--muted);
        margin-top: 2px;
        font-variant-numeric: tabular-nums;
    }

    .load-more {
        margin-top: 4px;
        font-size: 12px;
    }

    .main {
        min-width: 0;
    }

    .empty p {
        margin-top: 8px;
    }

    @media (max-width: 950px) {
        .layout {
            grid-template-columns: 216px minmax(0, 1fr);
            gap: 16px;
        }
    }

    @media (max-width: 720px) {
        /* The history sits above the selected version and scrolls on its own. */
        .layout {
            display: block;
        }

        .sidebar {
            position: static;
            margin-bottom: 20px;
            max-height: 300px;
        }

        .version-list {
            grid-template-columns: repeat(2, minmax(0, 1fr));
        }

        .version-list .load-more {
            grid-column: 1 / -1;
        }

        .object-header {
            gap: 12px;
        }

        .avatar {
            width: 42px;
            height: 42px;
        }
    }

    @media (max-width: 400px) {
        .version-list {
            grid-template-columns: 1fr;
        }

        .avatar {
            display: none;
        }
    }
</style>
