<script lang="ts">
    // A whole access control list, in the order the directory evaluates it.
    import { formatSID, friendlyRights, formatAceType } from './sdformat';
    import type { ACE, ACEStatusType } from './types';

    interface Row {
        position: number;
        ace: ACE | null;
        status?: ACEStatusType;
        moved_to?: number;
        moved_from?: number;
    }

    interface Props {
        rows: Row[];
        /** Which side of a change this list is. "plain" is a list on its own. */
        view?: 'before' | 'after' | 'plain';
    }

    let { rows, view = 'plain' }: Props = $props();

    let filter = $state('');
    let changedOnly = $state(false);

    function haystack(row: Row): string {
        const ace = row.ace;
        if (!ace) return '';
        return [
            ace.sid?.resolved_name, ace.sid?.raw, formatAceType(ace.type_name), ace.type_name,
            friendlyRights(ace.mask_flags), ...(ace.mask_flags ?? []), ace.object_type_guid,
            ace.inherited_object_type_guid, row.status, String(row.position),
        ].filter(Boolean).join(' ').toLowerCase();
    }

    // An entry whose number moved only because others were added or removed
    // has not itself changed.
    function isChanged(row: Row): boolean {
        return row.status !== undefined && row.status !== 'unchanged' && row.status !== 'shifted';
    }

    let hasChanged = $derived(view !== 'plain' && rows.some(isChanged));

    let shown = $derived.by(() => {
        const needle = filter.trim().toLowerCase();
        return rows.filter((row) => (!changedOnly || isChanged(row)) && (!needle || haystack(row).includes(needle)));
    });
</script>

<div class="tools">
    <span class="small muted" role="status">
        {shown.length === rows.length ? rows.length : `${shown.length} of ${rows.length}`}
        {rows.length === 1 ? 'entry' : 'entries'}, in the order they are evaluated
    </span>
    {#if hasChanged}
        <label class="only small muted">
            <input type="checkbox" bind:checked={changedOnly} />
            Changed only
        </label>
    {/if}
    <label class="search">
        <svg width="15" height="15" viewBox="0 0 24 24" stroke="currentColor" fill="none" stroke-width="1.7" aria-hidden="true">
            <circle cx="10" cy="10" r="6" /><path d="m15 15 5 5" />
        </svg>
        <span class="sr-only">Filter entries</span>
        <input type="search" placeholder="Filter by principal, rights, SID…" bind:value={filter} />
    </label>
</div>

{#if rows.length === 0}
    <div class="empty">The list has no entries.</div>
{:else if shown.length === 0}
    <div class="empty">No entry matches.</div>
{:else}
    <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
    <div class="table-scroll" tabindex="0" role="region" aria-label="Access entries">
        <table>
            <thead>
                <tr>
                    <th scope="col" class="pos">#</th>
                    {#if view !== 'plain'}<th scope="col">Change</th>{/if}
                    <th scope="col">Principal</th>
                    <th scope="col">Access</th>
                    <th scope="col">Rights</th>
                    <th scope="col">Applies to</th>
                </tr>
            </thead>
            <tbody>
                {#each shown as row (row.position)}
                    {@const ace = row.ace}
                    <tr class={row.status ?? ''}>
                        <td class="pos">{row.position}</td>
                        {#if view !== 'plain'}
                            <td class="change">
                                {#if row.status === 'added'}
                                    <span class="tag green">Added</span>
                                {:else if row.status === 'removed'}
                                    <span class="tag red">Removed</span>
                                {:else if row.status === 'modified'}
                                    <span class="tag amber">Modified</span>
                                {:else if row.status === 'moved'}
                                    <span class="tag blue">
                                        {view === 'before' ? `Moved to #${row.moved_to}` : `Moved from #${row.moved_from}`}
                                    </span>
                                {:else if row.status === 'shifted'}
                                    <span class="small muted" title="Same place in the order. The number changed because entries before it were added or removed.">
                                        {view === 'before' ? `now #${row.moved_to}` : `was #${row.moved_from}`}
                                    </span>
                                {/if}
                            </td>
                        {/if}
                        <td>
                            <strong>{formatSID(ace?.sid)}</strong>
                            {#if ace?.sid?.resolved_name}
                                <code>{ace.sid.raw}</code>
                            {/if}
                        </td>
                        <td title={ace?.type_name}>{formatAceType(ace?.type_name)}</td>
                        <td title={ace?.mask_flags?.join(', ')}>{friendlyRights(ace?.mask_flags)}</td>
                        <td>
                            {ace?.object_type_guid || 'Whole object'}
                            {#if ace?.inherited_object_type_guid}
                                <span class="small muted">on {ace.inherited_object_type_guid} objects</span>
                            {/if}
                        </td>
                    </tr>
                {/each}
            </tbody>
        </table>
    </div>
{/if}

<style>
    .tools {
        display: flex;
        align-items: center;
        justify-content: space-between;
        gap: 10px 16px;
        flex-wrap: wrap;
        margin-bottom: 10px;
    }

    .tools > span {
        margin-right: auto;
        font-variant-numeric: tabular-nums;
    }

    .only {
        display: flex;
        align-items: center;
        gap: 6px;
        cursor: pointer;
    }

    .only input {
        accent-color: var(--accent);
    }

    .table-scroll {
        max-height: 560px;
    }

    table {
        min-width: 780px;
    }

    th:nth-child(1) {
        width: 44px;
    }

    .pos {
        width: 44px;
        color: var(--muted);
        font-family: var(--mono);
        font-size: 12px;
    }

    .change {
        white-space: nowrap;
    }

    td strong {
        font-weight: 550;
        display: block;
    }

    td code {
        display: block;
        font-size: 11px;
    }

    td .small {
        display: block;
    }

    tr.added td {
        background: var(--green-bg);
    }

    tr.removed td {
        background: var(--red-bg);
    }
</style>
