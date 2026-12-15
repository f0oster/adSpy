<script lang="ts">
    import { isDN, attributeLabel } from './utils';
    import ValueText from './ValueText.svelte';

    interface Props {
        /** The attribute's LDAP name. */
        name: string;
        // The server records only what changed, so there is no list of
        // unchanged values to show.
        added: string[];
        removed: string[];
    }

    let { name, added, removed }: Props = $props();

    // A large group can gain or lose thousands of members at once.
    const SHOWN = 60;
    let showAll = $state({ added: false, removed: false });
    let showFullValues = $state(false);

    let label = $derived(attributeLabel(name));
    let hasDNValues = $derived([...added, ...removed].some(isDN));
    // Short values sit side by side in columns; long ones get a line each.
    let wide = $derived(showFullValues || [...added, ...removed].some((v) => !isDN(v) && v.length > 40));
</script>

{#snippet group(kind: 'added' | 'removed', items: string[])}
    {#if items.length > 0}
        <div class="group">
            <div class="label {kind === 'added' ? 'green' : 'red'}">
                {kind === 'added' ? 'Added' : 'Removed'} · {items.length.toLocaleString()}
            </div>
            <ul class="values {kind}" class:wide>
                {#each showAll[kind] ? items : items.slice(0, SHOWN) as item}
                    <li title={item}>
                        <span class="mark" aria-hidden="true">{kind === 'added' ? '+' : '−'}</span>
                        <span class="value"><ValueText value={item} shortDN={!showFullValues} /></span>
                    </li>
                {/each}
            </ul>
            {#if items.length > SHOWN}
                <button class="link-btn" onclick={() => (showAll[kind] = !showAll[kind])}>
                    {showAll[kind] ? 'Show fewer' : `Show all ${items.length.toLocaleString()}`}
                </button>
            {/if}
        </div>
    {/if}
{/snippet}

<section class="panel">
    <div class="panel-head">
        <div>
            <h3>{label || name}</h3>
            {#if label}<p><code>{name}</code></p>{/if}
        </div>
        <div class="panel-tools">
            {#if added.length > 0}<span class="tag green">+{added.length.toLocaleString()} added</span>{/if}
            {#if removed.length > 0}<span class="tag red">−{removed.length.toLocaleString()} removed</span>{/if}
            {#if hasDNValues}
                <button class="small-btn" onclick={() => (showFullValues = !showFullValues)} aria-pressed={showFullValues}>
                    {showFullValues ? 'Show names only' : 'Show full names'}
                </button>
            {/if}
        </div>
    </div>
    <div class="panel-body">
        {#if added.length === 0 && removed.length === 0}
            <div class="empty">No value was added or removed.</div>
        {:else}
            {@render group('added', added)}
            {@render group('removed', removed)}
        {/if}
    </div>
</section>

<style>
    .group + .group {
        margin-top: 16px;
    }

    .values {
        list-style: none;
        margin: 8px 0 6px;
        padding: 6px 4px;
        border: 1px solid var(--line);
        border-radius: 8px;
        columns: 230px;
        column-gap: 8px;
        font-family: var(--mono);
        font-size: 12.5px;
    }

    .values.wide {
        columns: auto;
    }

    .values.added {
        background: var(--green-bg);
        border-color: var(--green-line);
    }

    .values.removed {
        background: var(--red-bg);
        border-color: var(--red-line);
    }

    li {
        display: flex;
        gap: 8px;
        padding: 2px 8px;
        break-inside: avoid;
        overflow-wrap: anywhere;
    }

    .added .mark {
        color: var(--green);
    }

    .removed .mark {
        color: var(--red);
    }

    .value {
        min-width: 0;
    }
</style>
