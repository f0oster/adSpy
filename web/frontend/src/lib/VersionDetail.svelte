<script lang="ts">
    import { untrack } from 'svelte';
    import AttributeDiff from './AttributeDiff.svelte';
    import SnapshotTable from './SnapshotTable.svelte';
    import type { TimelineEntry } from './types';
    import {
        formatFullDate, formatRelative, changeLabels, changeTone, isTechnicalAttribute, versionTime, attributeTitle,
    } from './utils';

    interface Props {
        entry: TimelineEntry;
        /** The versions on either side, where they are loaded. */
        newer?: TimelineEntry;
        older?: TimelineEntry;
        onselect: (versionId: number) => void;
    }

    let { entry: entryProp, newer, older, onselect }: Props = $props();

    // This view is made anew for each version, so the version it shows never
    // changes under it. Holding on to it keeps the view intact while the
    // page behind it moves on to another version or object.
    const entry = untrack(() => entryProp);

    // A deletion or restore noticed by the periodic check of the directory,
    // not read from the object itself: no attribute changed with it.
    const sweep =
        (entry.change_type === 'deleted' || entry.change_type === 'restored') && entry.attributes.length === 0;

    const firstSight = entry.change_type === 'baseline' || entry.change_type === 'created';
    // The complete record is loaded only when asked for.
    let allOpened = $state(false);

    const title = (() => {
        switch (entry.change_type) {
            case 'baseline': return 'Object first seen';
            case 'created': return 'Object created';
            case 'deleted': return 'Object deleted';
            case 'restored': return 'Object restored';
            case 'moved': return 'Object moved or renamed';
        }
        const meaningful = entry.attributes.filter((name) => !isTechnicalAttribute(name));
        if (meaningful.length === 0) return 'Technical attributes updated';
        if (meaningful.length === 1) return `${attributeTitle(meaningful[0])} modified`;
        return `${meaningful.length} attributes modified`;
    })();

    const time = versionTime(entry);
</script>

<header class="event-header">
    <div class="event-title">
        <div class="event-kicker">
            <span class="tag mono">v{entry.number}</span>
            <span class="small {changeTone[entry.change_type] || 'muted'}">{changeLabels[entry.change_type] ?? entry.change_type}</span>
        </div>
        <h2>{title}</h2>
        <p class="muted">
            {formatFullDate(time)} · {formatRelative(time)}
            <span class="usn" title="The directory's update sequence number for this change">· USN {entry.usn_changed}</span>
            <!-- "system" is the poller itself, which is every version so far. -->
            {#if entry.modified_by && entry.modified_by !== 'system'}· by {entry.modified_by}{/if}
        </p>
    </div>
    <div class="step" role="group" aria-label="Move between versions">
        <button class="small-btn" disabled={!newer} onclick={() => newer && onselect(newer.version_id)}>‹ Newer</button>
        <button class="small-btn" disabled={!older} onclick={() => older && onselect(older.version_id)}>Older ›</button>
    </div>
</header>

{#if entry.gap}
    <p class="notice warn">
        <strong>Changes may be combined.</strong>
        The poller was not running between {formatFullDate(entry.gap.started_at)} and
        {formatFullDate(entry.gap.ended_at)}. If this object changed more than once in that time, those changes
        are shown here as one.
    </p>
{/if}

{#if sweep}
    <section class="panel lifecycle">
        <h3>{entry.change_type === 'deleted' ? 'No longer in the directory' : 'Found in the directory again'}</h3>
        {#if entry.change_type === 'deleted'}
            <p>
                adSpy found this object missing when it checked the directory on {formatFullDate(entry.observed_at)}.
                It was deleted, or moved out of the part of the directory being monitored, some time before that.
            </p>
            <p class="notice">
                <strong>The exact time is not known.</strong> adSpy did not see a tombstone for this object, so
                the time above is when the check ran, not when the object went.
            </p>
        {:else}
            <p>adSpy found this object in the directory again when it checked on {formatFullDate(entry.observed_at)}.</p>
        {/if}
    </section>
    <section class="panel"><SnapshotTable versionId={entry.version_id} title="Last known attributes" /></section>
{:else if firstSight}
    <section class="panel lifecycle">
        <h3>{entry.change_type === 'created' ? 'New object' : 'Initial observation'}</h3>
        {#if entry.change_type === 'created'}
            <p>The object was created in the directory. Its attributes at that point are below.</p>
        {:else}
            <p>
                This is the first time adSpy recorded this object, on {formatFullDate(entry.observed_at)}. There
                is no earlier state to compare with, so its attributes at that point are below.
            </p>
            <p class="notice">
                <strong>First seen is not when it was created.</strong> The object may have existed long before
                adSpy started watching.
            </p>
        {/if}
    </section>
    <section class="panel"><SnapshotTable versionId={entry.version_id} title="Attributes when first seen" /></section>
{:else}
    {#if entry.change_type === 'deleted'}
        <p class="notice">
            <strong>The object was deleted.</strong> The directory keeps a tombstone of it for a time. The changes
            below are what deletion did to the object.
        </p>
    {:else if entry.change_type === 'restored'}
        <p class="notice"><strong>The object was restored</strong> after having been deleted.</p>
    {/if}
    <AttributeDiff versionId={entry.version_id} />
    <section class="panel">
        <details class="disclosure fold" ontoggle={(e) => (allOpened ||= e.currentTarget.open)}>
            <summary>
                <div class="grow">
                    <h3>All attributes at this version</h3>
                    <p class="small muted">The complete record, including what did not change</p>
                </div>
            </summary>
            {#if allOpened}
                <SnapshotTable versionId={entry.version_id} />
            {/if}
        </details>
    </section>
{/if}

<style>
    .event-header {
        display: flex;
        justify-content: space-between;
        align-items: flex-start;
        gap: 12px 20px;
        flex-wrap: wrap;
        padding: 0 2px 18px;
    }

    .event-title {
        min-width: 0;
    }

    .event-kicker {
        display: flex;
        align-items: center;
        gap: 10px;
        margin-bottom: 6px;
    }

    .event-header p {
        margin-top: 4px;
        font-variant-numeric: tabular-nums;
    }

    .usn {
        white-space: nowrap;
    }

    .step {
        display: flex;
        gap: 6px;
    }

    .lifecycle {
        padding: 18px 20px;
    }

    .lifecycle p {
        margin-top: 8px;
        max-width: 760px;
    }

    .lifecycle .notice {
        margin: 14px 0 0;
    }
</style>
