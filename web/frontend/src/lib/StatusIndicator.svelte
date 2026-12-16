<script lang="ts">
    import { onMount } from 'svelte';
    import { healthMonitor } from './health.svelte';
    import { formatCount, formatFullDate, formatRelative } from './utils';

    onMount(() => healthMonitor.watch());

    type Level = 'ok' | 'busy' | 'problem' | 'none';

    let status: { level: Level; text: string; detail: string } = $derived.by(() => {
        const health = healthMonitor.health;
        if (healthMonitor.unreachable) {
            return { level: 'problem', text: 'Server unreachable', detail: '' };
        }
        if (!health) {
            return { level: 'none', text: 'Checking poller...', detail: '' };
        }
        const polled = formatRelative(health.last_poll_at, healthMonitor.now);
        const detail = [
            health.domain_controller ? `Domain controller: ${health.domain_controller}` : '',
            health.last_poll_at ? `Last polled: ${formatFullDate(health.last_poll_at)}` : '',
            `Processed USN ${health.processed_usn} of ${health.highest_usn}`,
        ]
            .filter(Boolean)
            .join('\n');

        if (health.status === 'unknown') {
            return { level: 'none', text: 'Poller has not run yet', detail };
        }
        if (health.status === 'stale') {
            return { level: 'problem', text: `Poller silent, last seen ${polled}`, detail };
        }
        if (health.status === 'stalled') {
            return { level: 'problem', text: 'Poller stalled', detail };
        }
        if (health.status === 'syncing') {
            const name = health.first_sync ? 'Initial sync' : 'Full sync';
            return { level: 'busy', text: `${name} running, ${formatCount(health.synced_objects, 'object')} so far`, detail };
        }
        if (health.lag > 0) {
            return { level: 'busy', text: `Catching up, polled ${polled}`, detail };
        }
        return { level: 'ok', text: `Up to date, polled ${polled}`, detail };
    });
</script>

<div class="status-indicator" title={status.detail}>
    <span class="dot {status.level}"></span>
    <span>{status.text}</span>
</div>

<style>
    .status-indicator {
        display: flex;
        align-items: center;
        gap: 8px;
        color: var(--muted);
        font-size: 12px;
        font-variant-numeric: tabular-nums;
    }

    .dot {
        width: 7px;
        height: 7px;
        border-radius: 50%;
        background: #878c9e;
        flex: none;
    }

    .dot.ok {
        background: var(--green);
    }

    .dot.busy {
        background: var(--amber);
    }

    .dot.problem {
        background: var(--red);
    }
</style>
