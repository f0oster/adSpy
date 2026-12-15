<script lang="ts">
    import { fetchSDDiff } from './api';
    import { getErrorMessage } from './utils';
    import { formatSID, friendlyRights, formatControlFlags } from './sdformat';
    import AceCard from './AceCard.svelte';
    import AceTable from './AceTable.svelte';
    import type { SDDiffResponse } from './types';

    interface Props {
        oldValue?: string;
        newValue?: string;
    }

    let { oldValue = '', newValue = '' }: Props = $props();

    type Tab = 'changes' | 'before' | 'after';
    const tabOrder: Tab[] = ['changes', 'before', 'after'];
    const tabNames: Record<Tab, string> = { changes: 'Changes', before: 'Before', after: 'After' };
    // Unique ids, in case two descriptors are on the page.
    const uid = `sd-${Math.random().toString(36).slice(2, 8)}`;

    // Many entries can change at once, for example when inheritance is switched.
    const SHOWN = 6;

    let diff = $state<SDDiffResponse | null>(null);
    let loading = $state(true);
    let error: string | null = $state(null);
    let tab: Tab = $state('changes');
    let showAll = $state({ added: false, removed: false, modified: false });

    $effect(() => {
        loadDiff(oldValue, newValue);
    });

    async function loadDiff(oldVal: string, newVal: string) {
        if (!oldVal && !newVal) {
            diff = null;
            loading = false;
            return;
        }
        loading = true;
        error = null;
        try {
            diff = await fetchSDDiff(oldVal, newVal);
        } catch (e) {
            error = getErrorMessage(e);
            diff = null;
        } finally {
            loading = false;
        }
    }

    let entries = $derived(diff?.dacl_diff?.ace_diffs ?? []);
    let added = $derived(entries.filter((e) => e.type === 'added'));
    let removed = $derived(entries.filter((e) => e.type === 'removed'));
    let modified = $derived(entries.filter((e) => e.type === 'modified' || e.type === 'modified_reordered'));
    let reordered = $derived(entries.filter((e) => e.type === 'reordered'));
    // Same place in the order; only the position number is different.
    let shifted = $derived(entries.filter((e) => e.type === 'shifted'));

    let descriptorChanged = $derived(
        Boolean(diff && (diff.owner_changed || diff.group_changed || diff.control_flags_changed))
    );
    let entryChanges = $derived(added.length + removed.length + modified.length + reordered.length);

    function onTabKey(event: KeyboardEvent, index: number) {
        let next: number;
        if (event.key === 'ArrowRight') next = (index + 1) % tabOrder.length;
        else if (event.key === 'ArrowLeft') next = (index + tabOrder.length - 1) % tabOrder.length;
        else if (event.key === 'Home') next = 0;
        else if (event.key === 'End') next = tabOrder.length - 1;
        else return;
        event.preventDefault();
        tab = tabOrder[next];
        document.getElementById(`${uid}-tab-${tab}`)?.focus();
    }
</script>

{#snippet cards(kind: 'added' | 'removed' | 'modified', list: typeof entries)}
    {#if list.length > 0}
        <div class="group">
            <div class="section-label">
                <span class="label">
                    {kind === 'added' ? 'Added' : kind === 'removed' ? 'Removed' : 'Modified'}
                    access {list.length === 1 ? 'entry' : 'entries'} · {list.length}
                </span>
            </div>
            {#each showAll[kind] ? list : list.slice(0, SHOWN) as entry}
                {@const ace = kind === 'removed' ? entry.old_ace : entry.new_ace}
                {#if ace}
                    <AceCard
                        {kind}
                        {ace}
                        before={kind === 'modified' ? entry.old_ace : undefined}
                        oldPosition={entry.old_position}
                        newPosition={entry.new_position}
                        addedRights={entry.added_rights}
                        removedRights={entry.removed_rights}
                        unchangedRights={entry.unchanged_rights}
                    />
                {/if}
            {/each}
            {#if list.length > SHOWN}
                <button class="link-btn more" onclick={() => (showAll[kind] = !showAll[kind])}>
                    {showAll[kind] ? 'Show fewer' : `Show all ${list.length}`}
                </button>
            {/if}
        </div>
    {/if}
{/snippet}

{#snippet positions(list: typeof entries)}
    <div class="table-scroll positions">
        <table>
            <thead>
                <tr><th scope="col">Was</th><th scope="col">Now</th><th scope="col">Principal</th><th scope="col">Rights</th><th scope="col">Applies to</th></tr>
            </thead>
            <tbody>
                {#each list as entry}
                    {@const ace = entry.new_ace ?? entry.old_ace}
                    <tr>
                        <td class="mono muted">#{entry.old_position}</td>
                        <td class="mono">#{entry.new_position}</td>
                        <td>{formatSID(ace?.sid)}</td>
                        <td>{friendlyRights(ace?.mask_flags)}</td>
                        <td>{ace?.object_type_guid || 'Whole object'}</td>
                    </tr>
                {/each}
            </tbody>
        </table>
    </div>
{/snippet}

<section class="panel">
    <div class="panel-head">
        <div>
            <h3>Security permissions</h3>
            <p><code>nTSecurityDescriptor</code></p>
        </div>
        {#if diff?.has_changes}
            <span class="tag">
                {[
                    entryChanges > 0 ? `${entryChanges} ${entryChanges === 1 ? 'entry' : 'entries'} changed` : '',
                    descriptorChanged ? 'descriptor settings changed' : '',
                ].filter(Boolean).join(', ') || 'changed'}
            </span>
        {/if}
    </div>

    {#if loading}
        <div class="panel-body"><div class="empty">Reading the permissions...</div></div>
    {:else if error}
        <div class="panel-body"><div class="empty error">{error}</div></div>
    {:else if !diff}
        <div class="panel-body"><div class="empty">No security descriptor was recorded.</div></div>
    {:else if !diff.has_changes}
        <div class="panel-body">
            <div class="empty">
                <strong>No difference found</strong>
                The stored value changed, but owner, group, flags and access entries read the same.
            </div>
        </div>
    {:else}
        <div class="metrics">
            <div class="metric"><strong class:green={added.length > 0}>{added.length > 0 ? '+' : ''}{added.length}</strong><span>Added {added.length === 1 ? 'entry' : 'entries'}</span></div>
            <div class="metric"><strong class:red={removed.length > 0}>{removed.length > 0 ? '−' : ''}{removed.length}</strong><span>Removed</span></div>
            <div class="metric"><strong class:amber={modified.length > 0}>{modified.length}</strong><span>Modified</span></div>
            <div class="metric"><strong class:blue={reordered.length > 0}>{reordered.length}</strong><span>Reordered</span></div>
        </div>

        {#if descriptorChanged}
            <div class="panel-body descriptor">
                <div class="label">Descriptor settings</div>
                {#if diff.owner_changed}
                    <div class="diff-row">
                        <div class="attr"><strong>Owner</strong></div>
                        <div class="old" title={diff.old_owner?.raw}>{formatSID(diff.old_owner)}</div>
                        <div class="arrow" aria-hidden="true">→</div>
                        <div class="new" title={diff.new_owner?.raw}>{formatSID(diff.new_owner)}</div>
                    </div>
                {/if}
                {#if diff.group_changed}
                    <div class="diff-row">
                        <div class="attr"><strong>Primary group</strong></div>
                        <div class="old" title={diff.old_group?.raw}>{formatSID(diff.old_group)}</div>
                        <div class="arrow" aria-hidden="true">→</div>
                        <div class="new" title={diff.new_group?.raw}>{formatSID(diff.new_group)}</div>
                    </div>
                {/if}
                {#if diff.control_flags_changed}
                    <div class="diff-row">
                        <div class="attr"><strong>Control flags</strong></div>
                        <div class="old">{formatControlFlags(diff.old_control_flags)}</div>
                        <div class="arrow" aria-hidden="true">→</div>
                        <div class="new">{formatControlFlags(diff.new_control_flags)}</div>
                    </div>
                {/if}
            </div>
        {/if}

        {#if diff.dacl_diff}
            <div class="tabs" role="tablist" aria-label="Views of the access list">
                {#each tabOrder as name, i}
                    <button
                        class="tab"
                        role="tab"
                        id="{uid}-tab-{name}"
                        aria-selected={tab === name}
                        aria-controls="{uid}-pane-{name}"
                        tabindex={tab === name ? 0 : -1}
                        onclick={() => (tab = name)}
                        onkeydown={(e) => onTabKey(e, i)}
                    >
                        {tabNames[name]}
                        {#if name === 'changes'}
                            <span class="tab-count">{entryChanges}</span>
                        {:else}
                            <span class="tab-count">{(name === 'before' ? diff.dacl_diff.old_aces : diff.dacl_diff.new_aces)?.length ?? 0}</span>
                        {/if}
                    </button>
                {/each}
            </div>

            <div class="tabcontent" id="{uid}-pane-{tab}" role="tabpanel" aria-labelledby="{uid}-tab-{tab}">
                {#if tab === 'changes'}
                    {#if entryChanges === 0}
                        <div class="empty">
                            <strong>No access entry was added, removed or changed</strong>
                            {descriptorChanged ? 'Only the descriptor settings above are different.' : 'The entries are the same before and after.'}
                        </div>
                    {/if}
                    {@render cards('added', added)}
                    {@render cards('removed', removed)}
                    {@render cards('modified', modified)}

                    {#if reordered.length > 0}
                        <div class="group">
                            <div class="section-label">
                                <span class="label">Reordered {reordered.length === 1 ? 'entry' : 'entries'} · {reordered.length}</span>
                            </div>
                            <p class="notice">
                                <strong>The order of these entries changed relative to others.</strong>
                                Order can matter: the directory evaluates entries from the top.
                            </p>
                            {@render positions(reordered)}
                        </div>
                    {/if}

                    {#if shifted.length > 0}
                        <details class="disclosure shifted">
                            <summary>
                                <span>{shifted.length} {shifted.length === 1 ? 'entry has a new position number' : 'entries have new position numbers'}</span>
                                <span class="tag">Order unchanged</span>
                            </summary>
                            <div class="details-body">
                                <p>
                                    These entries are in the same order as before. Their numbers are different only
                                    because entries above them were added or removed.
                                </p>
                                {@render positions(shifted)}
                            </div>
                        </details>
                    {/if}
                {:else if tab === 'before'}
                    <AceTable rows={diff.dacl_diff.old_aces ?? []} view="before" />
                {:else}
                    <AceTable rows={diff.dacl_diff.new_aces ?? []} view="after" />
                {/if}
            </div>
        {/if}
    {/if}
</section>

<style>
    .descriptor {
        padding-bottom: 6px;
    }

    .descriptor .label {
        margin-bottom: 8px;
    }

    .group + .group {
        margin-top: 20px;
    }

    .section-label {
        margin-bottom: 10px;
    }

    .more {
        margin-top: 10px;
    }

    .positions {
        max-height: 420px;
    }

    .positions table {
        min-width: 560px;
    }

    .shifted {
        margin-top: 16px;
        border-top: 1px solid var(--line);
        padding-top: 12px;
    }

    .shifted:first-child {
        margin-top: 0;
        border-top: 0;
        padding-top: 0;
    }

    .shifted summary {
        font-weight: 600;
    }

    .shifted .details-body {
        padding: 10px 0 0 17px;
        color: var(--muted);
        font-size: 13px;
    }

    .shifted .details-body p {
        margin-bottom: 10px;
    }
</style>
