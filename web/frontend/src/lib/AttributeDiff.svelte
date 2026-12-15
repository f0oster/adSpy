<script lang="ts">
    import { fetchVersionChanges } from './api';
    import SecurityDescriptorDiff from './SecurityDescriptorDiff.svelte';
    import MultiValueDiff from './MultiValueDiff.svelte';
    import ValueText from './ValueText.svelte';
    import type { AttributeChange } from './types';
    import { isSecurityDescriptor, getBase64Value, getErrorMessage, isTechnicalAttribute, attributeLabel } from './utils';

    interface Props {
        versionId: number;
    }

    let { versionId }: Props = $props();

    let changes: AttributeChange[] = $state([]);
    let loading = $state(true);
    let error: string | null = $state(null);

    // Attributes the directory maintains itself change with nearly every
    // version. They are kept out of the way, below the ones a person changed.
    let technical = $derived(changes.filter((c) => isTechnicalAttribute(c.attribute)));
    let main = $derived(changes.filter((c) => !isTechnicalAttribute(c.attribute)));
    // Each kind of value is shown in the way that suits it.
    let descriptors = $derived(main.filter((c) => isSecurityDescriptor(c.attribute)));
    let lists = $derived(main.filter((c) => !isSecurityDescriptor(c.attribute) && !c.is_single_valued));
    let scalars = $derived(main.filter((c) => !isSecurityDescriptor(c.attribute) && c.is_single_valued));

    $effect(() => {
        loadChanges(versionId);
    });

    async function loadChanges(id: number) {
        loading = true;
        error = null;
        try {
            changes = await fetchVersionChanges(id);
        } catch (e) {
            error = getErrorMessage(e);
            changes = [];
        } finally {
            loading = false;
        }
    }
</script>

{#snippet values(list: string[] | undefined, decoded: string[] | undefined)}
    {#if !list || list.length === 0}
        <span class="none">(none)</span>
    {:else}
        {#each list as value, i}
            <div>
                <ValueText {value} />
                {#if decoded?.[i]}
                    <div class="decoded">{decoded[i]}</div>
                {/if}
            </div>
        {/each}
    {/if}
{/snippet}

{#snippet row(change: AttributeChange)}
    {@const label = attributeLabel(change.attribute)}
    <div class="diff-row">
        <div class="attr">
            {#if label}
                <strong>{label}</strong>
                <code>{change.attribute}</code>
            {:else}
                <strong class="mono">{change.attribute}</strong>
            {/if}
        </div>
        <div class="old">
            <span class="sr-only">Old value: </span>
            <!-- A list records what was removed and added, not all of it. -->
            {@render values(change.is_single_valued ? change.old_value : change.removed, change.is_single_valued ? change.old_decoded : undefined)}
        </div>
        <div class="arrow" aria-hidden="true">→</div>
        <div class="new">
            <span class="sr-only">New value: </span>
            {@render values(change.is_single_valued ? change.new_value : change.added, change.is_single_valued ? change.new_decoded : undefined)}
        </div>
    </div>
{/snippet}

{#if loading}
    <div class="empty">Loading changes...</div>
{:else if error}
    <div class="empty error">{error}</div>
{:else if changes.length === 0}
    <div class="empty"><strong>No attribute changes recorded</strong>Nothing was stored as changed in this version.</div>
{:else}
    {#each descriptors as change (change.attribute)}
        <SecurityDescriptorDiff oldValue={getBase64Value(change.old_value)} newValue={getBase64Value(change.new_value)} />
    {/each}

    {#if scalars.length > 0}
        <section class="panel">
            <div class="panel-head">
                <h3>Attribute changes</h3>
                <span class="tag">{scalars.length} {scalars.length === 1 ? 'attribute' : 'attributes'}</span>
            </div>
            <div class="panel-body">
                {#each scalars as change (change.attribute)}
                    {@render row(change)}
                {/each}
            </div>
        </section>
    {/if}

    {#each lists as change (change.attribute)}
        <MultiValueDiff name={change.attribute} added={change.added ?? []} removed={change.removed ?? []} />
    {/each}

    {#if main.length === 0}
        <p class="notice">
            <strong>Nothing a person would set changed.</strong> Only attributes the directory maintains itself
            are different in this version.
        </p>
    {/if}

    {#if technical.length > 0}
        <section class="panel">
            <details class="disclosure fold" open={main.length === 0}>
                <summary>
                    <div class="grow">
                        <h3>Technical metadata</h3>
                        <p class="small muted">Attributes the directory maintains itself</p>
                    </div>
                    <span class="tag">{technical.length} {technical.length === 1 ? 'attribute' : 'attributes'}</span>
                </summary>
                <div class="panel-body">
                    {#each technical as change (change.attribute)}
                        {@render row(change)}
                    {/each}
                </div>
            </details>
        </section>
    {/if}
{/if}
