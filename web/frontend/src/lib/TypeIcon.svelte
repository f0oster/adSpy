<script lang="ts">
    // A picture for a kind of object. Decoration only: the type is always
    // written out beside it.
    interface Props {
        /** The object's type as the server sends it, or its short name. */
        type: string;
        size?: number;
    }

    let { type, size = 24 }: Props = $props();

    let kind = $derived.by(() => {
        const name = (type.match(/^CN=([^,]+)/i)?.[1] ?? type).toLowerCase();
        if (name === 'person' || name === 'user' || name.includes('inetorgperson') || name === 'contact') return 'person';
        if (name === 'group') return 'group';
        if (name === 'computer' || name.includes('managed-service-account')) return 'computer';
        if (name.includes('organizational-unit') || name === 'container' || name.includes('domain')) return 'folder';
        if (name.includes('group-policy')) return 'policy';
        return 'object';
    });
</script>

<svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true">
    {#if kind === 'person'}
        <circle cx="12" cy="8" r="4" /><path d="M4 21v-2a6 6 0 0 1 6-6h4a6 6 0 0 1 6 6v2" />
    {:else if kind === 'group'}
        <circle cx="9" cy="8" r="3.5" /><path d="M2.5 20v-1.5A5.5 5.5 0 0 1 8 13h2a5.5 5.5 0 0 1 5.5 5.5V20" />
        <path d="M16 4.8a3.5 3.5 0 0 1 0 6.4M18.5 13.6a5.5 5.5 0 0 1 3 4.9V20" />
    {:else if kind === 'computer'}
        <rect x="3" y="4" width="18" height="12" rx="2" /><path d="M8 20h8M12 16v4" />
    {:else if kind === 'folder'}
        <path d="M3 7a2 2 0 0 1 2-2h4l2 2.5h8a2 2 0 0 1 2 2V17a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z" />
    {:else if kind === 'policy'}
        <path d="M7 3h7l4 4v14H7z" /><path d="M14 3v4h4M10 12h5M10 16h5" />
    {:else}
        <path d="M12 3 20 7.5v9L12 21l-8-4.5v-9z" /><path d="M4 7.5 12 12l8-4.5M12 12v9" />
    {/if}
</svg>
