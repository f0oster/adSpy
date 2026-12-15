<script lang="ts">
    import { onMount } from 'svelte';
    import { healthMonitor } from './health.svelte';
    import { formatFullDate } from './utils';
    import { links } from './router.svelte';

    onMount(() => healthMonitor.watch());

    // Only problems are shown here. The top bar shows the normal status.
    let problem: { text: string; serious: boolean } | null = $derived.by(() => {
        const health = healthMonitor.health;
        if (healthMonitor.unreachable) {
            return { text: 'The adSpy server cannot be reached. What you see may be out of date.', serious: true };
        }
        if (!health) return null;
        if (health.status === 'unknown') {
            return {
                text: 'The poller has not run yet, so there is nothing to show. Start the poller to begin recording changes.',
                serious: false,
            };
        }
        if (health.status === 'stale') {
            const last = health.last_poll_at ? formatFullDate(health.last_poll_at) : 'unknown';
            return {
                text: `The poller last reached ${health.domain_controller} at ${last}. Changes made since then are not shown.`,
                serious: true,
            };
        }
        if (health.recent_failures > 0) {
            const n = health.recent_failures;
            return { text: `${n} object${n === 1 ? '' : 's'} could not be recorded in the last 24 hours.`, serious: false };
        }
        return null;
    });
</script>

{#if problem}
    <div class="notice {problem.serious ? 'bad' : 'warn'}" role="status">
        {problem.text}
        {#if healthMonitor.health?.status === 'ok' && (healthMonitor.health?.recent_failures ?? 0) > 0}
            <a href={links.failures()}>See which</a>
        {/if}
    </div>
{/if}

<style>
    .notice {
        margin-bottom: 20px;
    }
</style>
