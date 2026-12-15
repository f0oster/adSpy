<script lang="ts">
    import { fetchObjectTimeline } from './api';
    import type { ADObject, TimelineEntry } from './types';
    import type { Snippet } from 'svelte';
    import { formatDate, formatFullDate, getErrorMessage } from './utils';
    import { links } from './router.svelte';

    interface Props {
        object: ADObject | null;
        onexpand?: (event: CustomEvent<number>) => void;
        changes?: Snippet<[TimelineEntry]>;
    }

    let { object, onexpand, changes }: Props = $props();

    const PAGE_SIZE = 50;

    let timeline: TimelineEntry[] = $state([]);
    let total = $state(0);
    let loadingMore = $state(false);
    let loading = $state(false);
    let error: string | null = $state(null);
    let expandedVersion: number | null = $state(null);

    $effect(() => {
        if (object) {
            loadTimeline(object.id);
        }
    });

    async function loadTimeline(objectId: string) {
        loading = true;
        error = null;
        expandedVersion = null;
        try {
            const page = await fetchObjectTimeline(objectId, PAGE_SIZE, 0);
            timeline = page.versions;
            total = page.total;
        } catch (e) {
            error = getErrorMessage(e);
            timeline = [];
            total = 0;
        } finally {
            loading = false;
        }
    }

    async function loadMore() {
        if (!object || loadingMore) return;
        const objectId = object.id;
        loadingMore = true;
        try {
            const page = await fetchObjectTimeline(objectId, PAGE_SIZE, timeline.length);
            // Ignore the answer if another object was selected meanwhile.
            if (object?.id === objectId) {
                timeline = [...timeline, ...page.versions];
                total = page.total;
            }
        } catch (e) {
            error = getErrorMessage(e);
        } finally {
            loadingMore = false;
        }
    }

    function toggleVersion(versionId: number) {
        if (expandedVersion === versionId) {
            expandedVersion = null;
        } else {
            expandedVersion = versionId;
            onexpand?.(new CustomEvent('expand', { detail: versionId }));
        }
    }
</script>

<div class="timeline-container">
    {#if loading}
        <div class="status">Loading timeline...</div>
    {:else if error}
        <div class="status error">{error}</div>
    {:else if timeline.length === 0}
        <div class="status">No change history found</div>
    {:else}
        <div class="timeline">
            {#each timeline as entry, index}
                <div class="version" class:expanded={expandedVersion === entry.version_id}>
                    <button class="version-header" onclick={() => toggleVersion(entry.version_id)}>
                        <div class="version-meta">
                            <span class="version-number">v{total - index}</span>
                            <span class="usn">{entry.change_type}</span>
                            <span class="usn">USN {entry.usn_changed}</span>
                        </div>
                        <div class="version-info">
                            <span class="timestamp" title={formatFullDate(entry.when_changed ?? entry.observed_at)}>
                                {formatDate(entry.when_changed ?? entry.observed_at)}
                            </span>
                            {#if entry.modified_by}
                                <span class="modified-by">{entry.modified_by}</span>
                            {/if}
                        </div>
                        <span class="expand-icon">{expandedVersion === entry.version_id ? '▼' : '▶'}</span>
                    </button>

                    {#if expandedVersion === entry.version_id}
                        <div class="version-details">
                            {#if entry.gap}
                                <p class="gap-note">
                                    The poller was not running between {formatFullDate(entry.gap.started_at)}
                                    and {formatFullDate(entry.gap.ended_at)}. If this object changed more than
                                    once in that time, those changes are combined here.
                                </p>
                            {/if}
                            {#if changes}
                                {@render changes(entry)}
                            {/if}
                            {#if object}
                                <a class="open-version" href={links.version(object.id, entry.version_id)}>
                                    See every attribute at this version
                                </a>
                            {/if}
                        </div>
                    {/if}
                </div>
            {/each}
            {#if timeline.length < total}
                <button class="load-more" onclick={loadMore} disabled={loadingMore}>
                    {loadingMore ? 'Loading...' : `Show older versions (${total - timeline.length} more)`}
                </button>
            {/if}
        </div>
    {/if}
</div>

<style>
    .open-version {
        display: inline-block;
        margin-top: 1rem;
        color: var(--accent-primary);
        font-size: 0.85rem;
        text-decoration: none;
    }

    .open-version:hover {
        text-decoration: underline;
    }

    .gap-note {
        margin: 0 0 1rem;
        padding: 0.6rem 0.9rem;
        border-left: 3px solid var(--diff-move);
        background: var(--diff-move-bg);
        color: var(--text-secondary);
        font-size: 0.85rem;
    }

    .load-more {
        display: block;
        width: 100%;
        margin-bottom: 1rem;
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

    .timeline-container {
        display: flex;
        flex-direction: column;
        height: 100%;
        overflow: hidden;
    }

    .status {
        display: flex;
        align-items: center;
        justify-content: center;
        height: 100%;
        color: var(--text-muted);
        font-size: 1rem;
    }

    .status.error {
        color: var(--diff-remove);
    }

    .timeline {
        flex: 1;
        overflow-y: auto;
        padding: 0;
    }

    .version {
        margin-bottom: 1rem;
        border-radius: 8px;
        background: var(--bg-surface);
        overflow: hidden;
        width: 100%;
        opacity: 0.7;
        transition: all 0.2s ease;
    }

    .version:hover {
        opacity: 0.9;
    }

    .version.expanded {
        opacity: 1;
        box-shadow: var(--shadow-soft);
        background: var(--bg-elevated);
    }

    .version-header {
        display: flex;
        align-items: center;
        width: 100%;
        padding: 1rem 1.25rem;
        background: none;
        border: none;
        cursor: pointer;
        color: var(--text-secondary);
        transition: all 0.15s ease;
    }

    .version-header:hover {
        background: var(--bg-hover);
    }

    .version.expanded .version-header {
        color: var(--text-primary);
        background: transparent;
    }

    .version-meta {
        display: flex;
        align-items: center;
        gap: 1rem;
        min-width: 160px;
    }

    .version-number {
        font-weight: 600;
        color: var(--accent-primary);
        font-size: 0.95rem;
    }

    .usn {
        font-family: 'JetBrains Mono', monospace;
        font-size: 0.8rem;
        color: var(--text-muted);
        padding: 0.2rem 0.5rem;
        background: var(--bg-hover);
        border-radius: 4px;
    }

    .version-info {
        flex: 1;
        display: flex;
        align-items: center;
        gap: 1.25rem;
    }

    .timestamp {
        font-size: 0.875rem;
        color: var(--text-secondary);
    }

    .modified-by {
        font-size: 0.8rem;
        color: var(--text-muted);
        background: var(--bg-hover);
        padding: 0.25rem 0.625rem;
        border-radius: 4px;
        font-family: 'JetBrains Mono', monospace;
    }

    .expand-icon {
        color: var(--text-muted);
        font-size: 0.75rem;
        margin-left: 0.75rem;
        transition: transform 0.2s ease;
    }

    .version.expanded .expand-icon {
        color: var(--accent-primary);
        transform: rotate(0deg);
    }

    .version-details {
        padding: 0;
        background: var(--bg-base);
        max-height: 70vh;
        overflow: auto;
        width: 100%;
    }
</style>
