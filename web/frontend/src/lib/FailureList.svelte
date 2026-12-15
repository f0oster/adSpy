<script lang="ts">
    import { onMount } from 'svelte';
    import { fetchFailures } from './api';
    import type { PollFailure } from './types';
    import { formatDate, formatFullDate, getErrorMessage } from './utils';
    import { links } from './router.svelte';

    let failures: PollFailure[] = $state([]);
    let loading = $state(true);
    let error: string | null = $state(null);

    onMount(async () => {
        try {
            failures = await fetchFailures();
        } catch (e) {
            error = getErrorMessage(e);
        } finally {
            loading = false;
        }
    });
</script>

<div class="page-head">
    <div>
        <h1>Objects that could not be recorded</h1>
        <p>
            The poller read these objects from the directory but could not store a version of them. Each is tried
            again the next time the object changes. The most recent 200 are listed.
        </p>
    </div>
</div>

{#if loading}
    <div class="empty">Loading...</div>
{:else if error}
    <div class="empty error">{error}</div>
{:else if failures.length === 0}
    <div class="empty"><strong>Nothing has failed</strong>Every object the poller read was recorded.</div>
{:else}
    <div class="table-scroll">
        <table>
            <thead>
                <tr><th>When</th><th>Object</th><th>USN</th><th>What went wrong</th></tr>
            </thead>
            <tbody>
                {#each failures as failure (failure.id)}
                    <tr>
                        <td class="when" title={formatFullDate(failure.occurred_at)}>{formatDate(failure.occurred_at)}</td>
                        <td>
                            {#if failure.object_id}
                                <a href={links.object(failure.object_id)}><code>{failure.dn}</code></a>
                            {:else}
                                <code>{failure.dn}</code>
                            {/if}
                        </td>
                        <td class="mono muted">{failure.usn_changed || ''}</td>
                        <td>{failure.error}</td>
                    </tr>
                {/each}
            </tbody>
        </table>
    </div>
{/if}

<style>
    .page-head p {
        max-width: 760px;
    }

    .table-scroll {
        background: var(--surface);
    }

    table {
        min-width: 640px;
    }

    .when {
        white-space: nowrap;
        color: var(--muted);
        font-variant-numeric: tabular-nums;
    }

    a code {
        color: var(--accent);
    }
</style>
