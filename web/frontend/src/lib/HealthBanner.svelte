<script lang="ts">
    import { onMount } from 'svelte';
    import { healthMonitor } from './health.svelte';
    import { formatCount, formatFullDate } from './utils';
    import { links } from './router.svelte';

    onMount(() => healthMonitor.watch());

    // Only what the reader has to know about is shown here. The top bar shows
    // the normal status.
    let notice: { text: string; tone: 'bad' | 'warn' | '' } | null = $derived.by(() => {
        const health = healthMonitor.health;
        if (healthMonitor.unreachable) {
            return { text: 'The adSpy server cannot be reached. What you see may be out of date.', tone: 'bad' };
        }
        if (!health) return null;
        if (health.status === 'unknown') {
            return {
                text: 'The poller has not run yet, so there is nothing to show. Start the poller to begin recording changes.',
                tone: 'warn',
            };
        }
        if (health.status === 'stale') {
            const last = health.last_poll_at ? formatFullDate(health.last_poll_at) : 'unknown';
            return {
                text: `The poller last reached ${health.domain_controller} at ${last}. Changes made since then are not shown.`,
                tone: 'bad',
            };
        }
        if (health.status === 'stalled' && health.stalled_reason === 'usn_behind') {
            return {
                text:
                    `Changes are not being recorded. ${health.domain_controller} reports a newest change number (${health.highest_usn}) ` +
                    `lower than one adSpy has already processed (${health.processed_usn}). It may have been rolled back to an ` +
                    `earlier state in an unsupported way.`,
                tone: 'bad',
            };
        }
        if (health.status === 'stalled') {
            return {
                text:
                    `The poller reaches ${health.domain_controller} but has not been able to store anything recently. ` +
                    `The newest changes are not shown. The poller's log has the reason.`,
                tone: 'bad',
            };
        }
        if (health.status === 'syncing') {
            const count = formatCount(health.synced_objects, 'object');
            return {
                text: health.first_sync
                    ? `The initial sync is running: ${count} received so far. Changes are recorded once it has finished.`
                    : `A full sync is running, because the domain controller was changed or restored: ${count} checked so far.`,
                tone: '',
            };
        }
        if (health.recent_failures > 0) {
            const n = health.recent_failures;
            return { text: `${n} object${n === 1 ? '' : 's'} could not be recorded in the last 24 hours.`, tone: 'warn' };
        }
        return null;
    });
</script>

{#if notice}
    <div class="notice {notice.tone}" role="status">
        {notice.text}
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
