<script lang="ts">
    import { isDN, formatDNValue, isTaggedBase64 } from './utils';
    import { links } from './router.svelte';

    interface Props {
        value: string;
        /** Show only the name of a distinguished name, not all of it. */
        shortDN?: boolean;
    }

    let { value, shortDN = false }: Props = $props();
</script>

{#if isDN(value)}
    <a class="dn-link" href={links.dn(value)} title={value}>{shortDN ? formatDNValue(value) : value}</a>
{:else if isTaggedBase64(value)}
    <span class="binary" title="This value is not text. It is shown base64-encoded.">{value}</span>
{:else}
    {value}
{/if}

<style>
    .dn-link {
        color: var(--accent-primary);
        text-decoration: none;
    }

    .dn-link:hover {
        text-decoration: underline;
    }

    .binary {
        color: var(--text-muted);
        word-break: break-all;
    }
</style>
