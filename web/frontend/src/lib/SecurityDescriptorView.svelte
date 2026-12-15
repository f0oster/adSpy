<script lang="ts">
    import { fetchSDView } from './api';
    import { getErrorMessage } from './utils';
    import { formatSID, formatControlFlags } from './sdformat';
    import AceTable from './AceTable.svelte';
    import type { SDView } from './types';

    interface Props {
        /** The security descriptor, base64-encoded. */
        value: string;
    }

    let { value }: Props = $props();

    let view: SDView | null = $state(null);
    let loading = $state(true);
    let error: string | null = $state(null);

    $effect(() => {
        const requested = value;
        loading = true;
        error = null;
        view = null;
        fetchSDView(requested)
            .then((result) => {
                if (requested === value) view = result;
            })
            .catch((e) => {
                if (requested === value) error = getErrorMessage(e);
            })
            .finally(() => {
                if (requested === value) loading = false;
            });
    });
</script>

<div class="sd-view">
    {#if loading}
        <div class="empty">Reading the permissions...</div>
    {:else if error || !view}
        <div class="empty error">{error ?? 'The security descriptor could not be read'}</div>
    {:else}
        <dl>
            <div>
                <dt>Owner</dt>
                <dd>{formatSID(view.owner)}{#if view.owner?.resolved_name}<code>{view.owner.raw}</code>{/if}</dd>
            </div>
            <div>
                <dt>Primary group</dt>
                <dd>{formatSID(view.group)}{#if view.group?.resolved_name}<code>{view.group.raw}</code>{/if}</dd>
            </div>
            <div>
                <dt>Control flags</dt>
                <dd class="mono flags">{formatControlFlags(view.control_flags)}</dd>
            </div>
        </dl>
        <AceTable rows={view.aces.map((ace, position) => ({ position, ace }))} />
    {/if}
</div>

<style>
    .sd-view {
        font-family: var(--sans);
        font-size: 13px;
    }

    dl {
        display: grid;
        grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
        gap: 10px 20px;
        margin: 0 0 14px;
    }

    dt {
        color: var(--muted);
        font-size: 11px;
        margin-bottom: 2px;
    }

    dd {
        margin: 0;
        overflow-wrap: anywhere;
    }

    dd code {
        display: block;
        font-size: 11px;
    }

    .flags {
        font-size: 12px;
    }
</style>
