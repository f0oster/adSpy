<script lang="ts">
    import { isDN, formatDNValue, isTaggedBase64, isTimestamp, isUnsetTimestamp, formatFullDate } from './utils';
    import { links } from './router.svelte';

    // Longer values are cut off until asked for.
    const MAX_LENGTH = 160;

    interface Props {
        value: string;
        /** Show only the name of a distinguished name, not all of it. */
        shortDN?: boolean;
    }

    let { value, shortDN = false }: Props = $props();

    let showAll = $state(false);
    let long = $derived(value.length > MAX_LENGTH);
    let text = $derived(long && !showAll ? value.slice(0, MAX_LENGTH) + '…' : value);
</script>

{#if isDN(value)}
    <a class="dn-link" href={links.dn(value)} title={value}>{shortDN ? formatDNValue(value) : value}</a>
{:else if isTimestamp(value) && isUnsetTimestamp(value)}
    <span class="special" title="The directory stores an unset time as {value}">(not set)</span>
{:else if isTimestamp(value)}
    <span title={value}>{formatFullDate(value)}</span>
{:else}
    <span class="text" class:special={isTaggedBase64(value)} title={isTaggedBase64(value) ? 'This value is not text. It is shown base64-encoded.' : undefined}>{text}</span>{#if long}
        <button class="link-btn" onclick={() => (showAll = !showAll)}>
            {showAll ? 'Show less' : `Show all ${value.length.toLocaleString()} characters`}
        </button>
    {/if}
{/if}

<style>
    .dn-link {
        color: inherit;
        text-decoration: underline;
        text-decoration-color: color-mix(in srgb, currentColor 35%, transparent);
        text-underline-offset: 3px;
    }

    .dn-link:hover {
        color: var(--accent);
        text-decoration-color: currentColor;
    }

    .text {
        white-space: pre-wrap;
        overflow-wrap: anywhere;
    }

    .special {
        color: var(--muted);
        font-style: italic;
    }

    .link-btn {
        display: block;
        font-family: var(--sans);
        margin-top: 2px;
    }
</style>
