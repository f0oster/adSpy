<script lang="ts">
    import { fetchVersion } from './api';
    import SecurityDescriptorView from './SecurityDescriptorView.svelte';
    import ValueText from './ValueText.svelte';
    import type { SnapshotAttribute } from './types';
    import { getErrorMessage, isSecurityDescriptor, attributeLabel } from './utils';

    // Long multi-valued attributes are cut off until asked for.
    const VALUES_SHOWN = 20;

    interface Props {
        /** The attributes to show. When left out, they are loaded for versionId. */
        attributes?: SnapshotAttribute[];
        versionId?: number;
        /** A heading. Left out when whatever holds the table already has one. */
        title?: string;
    }

    let { attributes, versionId, title = '' }: Props = $props();

    let loaded: SnapshotAttribute[] | null = $state(null);
    let loading = $state(false);
    let error: string | null = $state(null);
    let filter = $state('');
    let expanded: Record<string, boolean> = $state({});

    $effect(() => {
        if (attributes || versionId === undefined) return;
        const id = versionId;
        loading = true;
        error = null;
        loaded = null;
        fetchVersion(id)
            .then((detail) => {
                if (id === versionId) loaded = detail.attributes;
            })
            .catch((e) => {
                if (id === versionId) error = getErrorMessage(e);
            })
            .finally(() => {
                if (id === versionId) loading = false;
            });
    });

    let all = $derived(attributes ?? loaded ?? []);

    let shown = $derived.by(() => {
        const needle = filter.trim().toLowerCase();
        if (!needle) return all;
        return all.filter(
            (attr) =>
                attr.name.toLowerCase().includes(needle) ||
                attributeLabel(attr.name).toLowerCase().includes(needle) ||
                attr.values.some((value) => value.toLowerCase().includes(needle))
        );
    });
</script>

<div class="snapshot">
    <div class="tools">
        {#if title}
            <h3>{title}</h3>
        {/if}
        <span class="small muted count" role="status">
            {#if !loading && !error}
                {filter.trim() ? `${shown.length} of ${all.length}` : all.length} {all.length === 1 ? 'attribute' : 'attributes'}
            {/if}
        </span>
        <label class="search">
            <svg width="15" height="15" viewBox="0 0 24 24" stroke="currentColor" fill="none" stroke-width="1.7" aria-hidden="true">
                <circle cx="10" cy="10" r="6" /><path d="m15 15 5 5" />
            </svg>
            <span class="sr-only">Filter attributes</span>
            <input type="search" placeholder="Filter by name or value" bind:value={filter} />
        </label>
    </div>

    {#if loading}
        <div class="empty">Loading attributes...</div>
    {:else if error}
        <div class="empty error">{error}</div>
    {:else if shown.length === 0}
        <div class="empty">{all.length === 0 ? 'No attributes were recorded.' : `No attribute matches "${filter}".`}</div>
    {:else}
        <div class="rows">
            {#each shown as attr (attr.name)}
                {@const label = attributeLabel(attr.name)}
                <div class="row">
                    <div class="attr">
                        {#if label}
                            <strong>{label}</strong>
                            <code>{attr.name}</code>
                        {:else}
                            <strong class="mono">{attr.name}</strong>
                        {/if}
                    </div>
                    <div class="values">
                        {#if isSecurityDescriptor(attr.name) && attr.values.length > 0}
                            {#if expanded[attr.name]}
                                <SecurityDescriptorView value={attr.values[0]} />
                            {:else}
                                <button class="link-btn" onclick={() => (expanded[attr.name] = true)}>
                                    Show owner and access entries
                                </button>
                            {/if}
                        {:else}
                            {#each expanded[attr.name] ? attr.values : attr.values.slice(0, VALUES_SHOWN) as value, i}
                                <div class="value">
                                    <ValueText {value} />
                                    {#if attr.decoded?.[i]}
                                        <span class="decoded">{attr.decoded[i]}</span>
                                    {/if}
                                </div>
                            {/each}
                            {#if attr.values.length > VALUES_SHOWN && !expanded[attr.name]}
                                <button class="link-btn" onclick={() => (expanded[attr.name] = true)}>
                                    Show all {attr.values.length.toLocaleString()} values
                                </button>
                            {/if}
                        {/if}
                    </div>
                </div>
            {/each}
        </div>
    {/if}
</div>

<style>
    .snapshot {
        padding: 16px 20px 18px;
    }

    .tools {
        display: flex;
        align-items: center;
        gap: 10px 14px;
        flex-wrap: wrap;
        margin-bottom: 12px;
    }

    .count {
        margin-right: auto;
        font-variant-numeric: tabular-nums;
    }

    .row {
        display: grid;
        grid-template-columns: minmax(170px, 0.42fr) minmax(0, 1fr);
        gap: 14px;
        border-top: 1px solid var(--line);
        padding: 8px 0;
    }

    .attr strong {
        display: block;
        font-size: 13px;
        font-weight: 550;
        overflow-wrap: anywhere;
    }

    .attr code {
        display: block;
        font-size: 11px;
    }

    .values {
        min-width: 0;
        font-family: var(--mono);
        font-size: 12.5px;
        overflow-wrap: anywhere;
    }

    .value + .value {
        margin-top: 2px;
    }

    .decoded {
        font-family: var(--sans);
        font-size: 12px;
        color: var(--muted);
        margin-left: 8px;
    }

    .values .link-btn {
        font-family: var(--sans);
    }

    @media (max-width: 720px) {
        .snapshot {
            padding: 14px;
        }

        .row {
            grid-template-columns: 1fr;
            gap: 3px;
        }
    }
</style>
