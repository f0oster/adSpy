<script lang="ts">
    import { onMount, onDestroy } from 'svelte';
    import { fetchHealth } from './api';
    import type { Health } from './types';
    import { formatFullDate } from './utils';

    const REFRESH_MS = 30_000;

    let health: Health | null = $state(null);
    let unreachable = $state(false);
    let timer: ReturnType<typeof setInterval> | undefined;

    async function refresh() {
        try {
            health = await fetchHealth();
            unreachable = false;
        } catch {
            unreachable = true;
        }
    }

    onMount(() => {
        refresh();
        timer = setInterval(refresh, REFRESH_MS);
    });

    onDestroy(() => {
        if (timer) clearInterval(timer);
    });

    let message = $derived.by(() => {
        if (unreachable) {
            return 'The adSpy server cannot be reached. What you see may be out of date.';
        }
        if (!health) return '';
        if (health.status === 'unknown') {
            return 'The poller has not run yet, so there is nothing to show. Start the poller to begin recording changes.';
        }
        if (health.status === 'stale') {
            const last = health.last_poll_at ? formatFullDate(health.last_poll_at) : 'unknown';
            return `The poller last reached ${health.domain_controller} at ${last}. Changes made since then are not shown.`;
        }
        if (health.recent_failures > 0) {
            const n = health.recent_failures;
            return `${n} object${n === 1 ? '' : 's'} could not be processed in the last 24 hours. See the PollFailures table for details.`;
        }
        return '';
    });
</script>

{#if message}
    <div class="health-banner" role="status">{message}</div>
{/if}

<style>
    .health-banner {
        padding: 0.6rem 1.25rem;
        background: var(--diff-remove-bg);
        border-bottom: 1px solid var(--diff-remove);
        color: var(--text-primary);
        font-size: 0.85rem;
    }
</style>
