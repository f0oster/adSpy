<script lang="ts">
    import { fetchVersion } from './api';
    import AttributeDiff from './AttributeDiff.svelte';
    import SecurityDescriptorDiff from './SecurityDescriptorDiff.svelte';
    import ValueText from './ValueText.svelte';
    import type { VersionDetail } from './types';
    import { formatFullDate, getErrorMessage, isSecurityDescriptor } from './utils';
    import { links } from './router.svelte';

    // Long multi-valued attributes are cut off until asked for.
    const VALUES_SHOWN = 20;

    interface Props {
        objectId: string;
        versionId: number;
    }

    let { objectId, versionId }: Props = $props();

    let detail: VersionDetail | null = $state(null);
    let loading = $state(true);
    let error: string | null = $state(null);
    let filter = $state('');
    let expanded: Record<string, boolean> = $state({});

    $effect(() => {
        load(versionId);
    });

    async function load(id: number) {
        loading = true;
        error = null;
        expanded = {};
        try {
            const result = await fetchVersion(id);
            if (id !== versionId) return;
            detail = result;
        } catch (e) {
            if (id !== versionId) return;
            error = getErrorMessage(e);
            detail = null;
        } finally {
            if (id === versionId) loading = false;
        }
    }

    let attributes = $derived.by(() => {
        if (!detail) return [];
        const needle = filter.trim().toLowerCase();
        if (!needle) return detail.attributes;
        return detail.attributes.filter(
            (attr) =>
                attr.name.toLowerCase().includes(needle) ||
                attr.values.some((value) => value.toLowerCase().includes(needle))
        );
    });

    const changeDescriptions: Record<string, string> = {
        baseline: 'First seen during the initial sync. The object already existed.',
        created: 'The object was created.',
        modified: 'The object was modified.',
        moved: 'The object was moved or renamed.',
    };
</script>

<div class="version-view">
    {#if loading}
        <div class="status">Loading version...</div>
    {:else if error || !detail}
        <div class="status error">{error ?? 'Version not found'}</div>
    {:else}
        <header class="version-header">
            <div class="meta">
                <span class="change-type">{detail.version.change_type}</span>
                <span>{formatFullDate(detail.version.when_changed ?? detail.version.observed_at)}</span>
                <span class="muted">USN {detail.version.usn_changed}</span>
            </div>
            <nav class="neighbours">
                {#if detail.previous_version_id}
                    <a href={links.version(objectId, detail.previous_version_id)}>← Older version</a>
                {/if}
                {#if detail.next_version_id}
                    <a href={links.version(objectId, detail.next_version_id)}>Newer version →</a>
                {/if}
                <a href={links.object(objectId)}>Full timeline</a>
            </nav>
        </header>

        <div class="scroll">
            <section>
                <h3>What changed</h3>
                <p class="description">
                    {changeDescriptions[detail.version.change_type] ?? ''}
                    {#if detail.version.when_changed}
                        The poller recorded it at {formatFullDate(detail.version.observed_at)}.
                    {/if}
                </p>
                {#if detail.previous_version_id}
                    <AttributeDiff versionId={detail.version.version_id} />
                {:else}
                    <p class="muted">This is the first recorded version, so there is nothing to compare it with.</p>
                {/if}
            </section>

            <section>
                <div class="section-header">
                    <h3>All attributes at this version ({detail.attributes.length})</h3>
                    <input type="text" placeholder="Filter by name or value" bind:value={filter} />
                </div>
                {#if attributes.length === 0}
                    <p class="muted">No attribute matches "{filter}".</p>
                {:else}
                    <table>
                        <tbody>
                            {#each attributes as attr (attr.name)}
                                <tr>
                                    <th scope="row">{attr.name}</th>
                                    <td>
                                        {#if isSecurityDescriptor(attr.name) && attr.values.length > 0}
                                            {#if expanded[attr.name]}
                                                <SecurityDescriptorDiff oldValue={attr.values[0]} newValue={attr.values[0]} />
                                            {:else}
                                                <button class="show-all" onclick={() => (expanded[attr.name] = true)}>
                                                    Show owner and access control entries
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
                                                <button class="show-all" onclick={() => (expanded[attr.name] = true)}>
                                                    Show all {attr.values.length} values
                                                </button>
                                            {/if}
                                        {/if}
                                    </td>
                                </tr>
                            {/each}
                        </tbody>
                    </table>
                {/if}
            </section>
        </div>
    {/if}
</div>

<style>
    .version-view {
        display: flex;
        flex-direction: column;
        height: 100%;
        overflow: hidden;
    }

    .version-header {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: 0.75rem 1.5rem;
        padding-bottom: 1rem;
    }

    .meta {
        display: flex;
        align-items: baseline;
        gap: 1rem;
        color: var(--text-primary);
    }

    .change-type {
        padding: 0.2rem 0.6rem;
        border-radius: 6px;
        background: var(--accent-primary-dim);
        color: var(--accent-primary);
        font-size: 0.75rem;
        font-weight: 500;
        text-transform: uppercase;
        letter-spacing: 0.04em;
    }

    .muted {
        color: var(--text-muted);
        font-size: 0.85rem;
    }

    .neighbours {
        display: flex;
        gap: 1.25rem;
        font-size: 0.85rem;
    }

    a {
        color: var(--accent-primary);
        text-decoration: none;
    }

    a:hover {
        text-decoration: underline;
    }

    .scroll {
        flex: 1;
        overflow-y: auto;
    }

    section {
        margin-bottom: 2rem;
        padding: 1.25rem;
        border-radius: 8px;
        background: var(--bg-elevated);
    }

    h3 {
        margin: 0;
        font-size: 0.95rem;
        font-weight: 600;
        color: var(--text-primary);
    }

    .description {
        margin: 0.5rem 0 1rem;
        color: var(--text-secondary);
        font-size: 0.85rem;
    }

    .section-header {
        display: flex;
        flex-wrap: wrap;
        align-items: center;
        justify-content: space-between;
        gap: 0.75rem;
        margin-bottom: 1rem;
    }

    input {
        padding: 0.45rem 0.6rem;
        min-width: 16rem;
        background: var(--bg-surface);
        border: 1px solid var(--border-medium);
        border-radius: 6px;
        color: var(--text-primary);
        font: inherit;
        font-size: 0.85rem;
    }

    input:focus {
        outline: none;
        border-color: var(--accent-primary);
    }

    table {
        width: 100%;
        border-collapse: collapse;
        table-layout: fixed;
    }

    tr {
        border-top: 1px solid var(--border-subtle);
    }

    th {
        width: 16rem;
        padding: 0.5rem 1rem 0.5rem 0;
        color: var(--text-secondary);
        font-family: 'JetBrains Mono', 'Consolas', 'Monaco', monospace;
        font-size: 0.8rem;
        font-weight: 400;
        text-align: left;
        vertical-align: top;
        word-break: break-word;
    }

    td {
        padding: 0.5rem 0;
        color: var(--text-primary);
        font-family: 'JetBrains Mono', 'Consolas', 'Monaco', monospace;
        font-size: 0.8rem;
        vertical-align: top;
    }

    .value {
        word-break: break-word;
        white-space: pre-wrap;
    }

    .decoded {
        margin-left: 0.75rem;
        color: var(--text-secondary);
        font-family: 'Inter', sans-serif;
    }

    .show-all {
        margin-top: 0.35rem;
        padding: 0;
        background: none;
        border: none;
        color: var(--accent-primary);
        font-size: 0.8rem;
        cursor: pointer;
    }

    .status {
        display: flex;
        align-items: center;
        justify-content: center;
        height: 100%;
        color: var(--text-muted);
    }

    .status.error {
        color: var(--diff-remove);
    }
</style>
