<script lang="ts">
    // One access entry that was added, removed or modified.
    import { formatSID, friendlyRights, rightLabel, formatAceType, formatInheritance, accessMaskHex } from './sdformat';
    import type { ACE } from './types';

    interface Props {
        kind: 'added' | 'removed' | 'modified';
        /** The entry as it is now; for a removed one, as it was. */
        ace: ACE;
        /** For a modified entry, how it was before. */
        before?: ACE;
        oldPosition?: number;
        newPosition?: number;
        addedRights?: string[];
        removedRights?: string[];
        unchangedRights?: string[];
    }

    let { kind, ace, before, oldPosition, newPosition, addedRights = [], removedRights = [], unchangedRights = [] }: Props = $props();

    const marks = { added: '+', removed: '−', modified: '~' };
    const words = { added: 'Added', removed: 'Removed', modified: 'Modified' };

    let rightsChanged = $derived(kind === 'modified' && (addedRights.length > 0 || removedRights.length > 0));
    let inheritance = $derived(formatInheritance(ace.flags));
    let inheritanceBefore = $derived(before ? formatInheritance(before.flags) : '');
    let typeBefore = $derived(before ? formatAceType(before.type_name) : '');

    let position = $derived(
        kind === 'added' ? `Position ${newPosition}`
        : kind === 'removed' ? `Was at position ${oldPosition}`
        : oldPosition === newPosition ? `Position ${newPosition}`
        : `Position ${oldPosition} → ${newPosition}`
    );
</script>

<article class="ace-card {kind}">
    <div class="ace-head">
        <span class="change-icon" aria-hidden="true">{marks[kind]}</span>
        <div class="ace-identity">
            <strong>{formatSID(ace.sid)}</strong>
            {#if ace.sid?.resolved_name}
                <code>{ace.sid.raw}</code>
            {:else if ace.sid}
                <span class="small muted">This identifier could not be matched to a name</span>
            {/if}
        </div>
        <span class="state small">{words[kind]} · <span class="muted">{position}</span></span>
    </div>
    <dl class="ace-fields">
        <div>
            <dt>Access</dt>
            <dd>
                {formatAceType(ace.type_name)}
                {#if typeBefore && typeBefore !== formatAceType(ace.type_name)}
                    <span class="was">was {typeBefore}</span>
                {/if}
            </dd>
        </div>
        <div>
            <dt>Rights</dt>
            <dd>
                {#if rightsChanged}
                    {#each addedRights as right}<span class="right gain">+ {rightLabel(right)}</span>{/each}
                    {#each removedRights as right}<span class="right loss">− {rightLabel(right)}</span>{/each}
                    {#each unchangedRights as right}<span class="right">{rightLabel(right)}</span>{/each}
                {:else}
                    {friendlyRights(ace.mask_flags)}
                {/if}
            </dd>
        </div>
        <div>
            <dt>Applies to</dt>
            <dd>
                {ace.object_type_guid || 'Whole object'}
                {#if ace.inherited_object_type_guid}
                    <span class="was">on {ace.inherited_object_type_guid} objects</span>
                {/if}
            </dd>
        </div>
        <div>
            <dt>Inheritance</dt>
            <dd>
                {inheritance}
                {#if inheritanceBefore && inheritanceBefore !== inheritance}
                    <span class="was">was: {inheritanceBefore}</span>
                {/if}
            </dd>
        </div>
    </dl>
    <details class="disclosure">
        <summary>Technical entry details</summary>
        <div class="details-body">
            <code>
                Trustee SID: {ace.sid?.raw ?? '(none)'}<br />
                Entry type: {ace.type_name} ({ace.type_code})<br />
                Access mask: {accessMaskHex(ace.mask)} {ace.mask_flags?.join(' | ') ?? ''}<br />
                {#if before && before.mask !== ace.mask}
                    Access mask before: {accessMaskHex(before.mask)} {before.mask_flags?.join(' | ') ?? ''}<br />
                {/if}
                Object type: {ace.object_type_guid || '(none)'}<br />
                Inherited object type: {ace.inherited_object_type_guid || '(none)'}<br />
                Flags: {ace.flags?.join(' | ') || '(none)'}
                {#if before && (before.flags ?? []).join() !== (ace.flags ?? []).join()}
                    <br />Flags before: {before.flags?.join(' | ') || '(none)'}
                {/if}
            </code>
        </div>
    </details>
</article>

<style>
    .ace-card {
        border: 1px solid var(--line);
        border-radius: 9px;
        overflow: hidden;
        background: var(--inset);
    }

    .ace-card + :global(.ace-card) {
        margin-top: 10px;
    }

    .ace-card.added {
        border-color: var(--green-line);
        background: var(--green-bg);
    }

    .ace-card.removed {
        border-color: var(--red-line);
        background: var(--red-bg);
    }

    .ace-card.modified {
        border-color: var(--amber-line);
        background: var(--amber-bg);
    }

    .ace-head {
        padding: 12px 16px 10px;
        display: flex;
        gap: 10px;
        align-items: flex-start;
    }

    .change-icon {
        width: 23px;
        height: 23px;
        display: grid;
        place-items: center;
        border-radius: 6px;
        flex: none;
        font-size: 17px;
        line-height: 1;
        background: var(--surface2);
        color: var(--muted);
    }

    .added .change-icon {
        background: #2c4637;
        color: var(--green);
    }

    .removed .change-icon {
        background: #4a2c31;
        color: var(--red);
    }

    .modified .change-icon {
        background: #4a3f26;
        color: var(--amber);
    }

    .ace-identity {
        flex: 1;
        min-width: 0;
    }

    .ace-identity strong {
        display: block;
        font-size: 15px;
        font-weight: 600;
        overflow-wrap: anywhere;
    }

    .ace-identity code {
        font-size: 11px;
    }

    .state {
        white-space: nowrap;
    }

    .added .state {
        color: var(--green);
    }

    .removed .state {
        color: var(--red);
    }

    .modified .state {
        color: var(--amber);
    }

    .ace-fields {
        display: grid;
        grid-template-columns: 0.8fr 1.4fr 1fr 1.2fr;
        gap: 12px 16px;
        margin: 0;
        padding: 0 16px 12px 49px;
    }

    dt {
        color: var(--muted);
        font-size: 11px;
        margin-bottom: 2px;
    }

    dd {
        margin: 0;
        overflow-wrap: anywhere;
        font-size: 13px;
    }

    .was {
        display: block;
        color: var(--muted);
        font-size: 12px;
    }

    .right {
        display: block;
    }

    .right.gain {
        color: var(--green);
    }

    .right.loss {
        color: var(--red);
        text-decoration: line-through;
    }

    details {
        border-top: 1px solid color-mix(in srgb, currentColor 12%, transparent);
    }

    summary {
        padding: 8px 16px;
        color: var(--muted);
        font-size: 12px;
    }

    .details-body {
        padding: 0 16px 12px 41px;
    }

    @media (max-width: 950px) {
        .ace-fields {
            grid-template-columns: 1fr 1fr;
            padding-left: 16px;
        }

        .details-body {
            padding-left: 16px;
        }
    }

    @media (max-width: 400px) {
        .ace-fields {
            grid-template-columns: 1fr;
        }

        .ace-head {
            flex-wrap: wrap;
        }
    }
</style>
