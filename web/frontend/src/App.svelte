<script lang="ts">
    import ObjectsPage from './lib/ObjectsPage.svelte';
    import ObjectPage from './lib/ObjectPage.svelte';
    import ChangeFeed from './lib/ChangeFeed.svelte';
    import HealthBanner from './lib/HealthBanner.svelte';
    import StatusIndicator from './lib/StatusIndicator.svelte';
    import FailureList from './lib/FailureList.svelte';
    import { fetchObjectByDN, ApiError } from './lib/api';
    import { router, links } from './lib/router.svelte';
    import { getErrorMessage } from './lib/utils';

    let route = $derived(router.current);

    let onObjects = $derived(route.name === 'objects' || route.name === 'object' || route.name === 'version');

    // Each page has its own title, so tabs and bookmarks can be told apart.
    // An object's page sets its own once the object is known.
    $effect(() => {
        const page =
            route.name === 'changes' ? 'Recent changes'
            : route.name === 'objects' ? 'Objects'
            : route.name === 'failures' ? 'Failures'
            : route.name === 'object' || route.name === 'version' ? null
            : '';
        if (page !== null) document.title = page ? `${page} - adSpy` : 'adSpy';
    });

    // A #/dn/... link names an object by distinguished name. Look it up and
    // go to its history.
    let dnError: string | null = $state(null);
    $effect(() => {
        if (route.name !== 'dn') {
            dnError = null;
            return;
        }
        const dn = route.dn;
        dnError = null;
        fetchObjectByDN(dn)
            .then((object) => {
                if (router.current.name === 'dn' && router.current.dn === dn) {
                    router.replace(links.object(object.id));
                }
            })
            .catch((e) => {
                dnError = e instanceof ApiError && e.status === 404
                    ? `adSpy has not recorded an object named ${dn}. It may be outside the part of the directory being monitored.`
                    : getErrorMessage(e);
            });
    });
</script>

<header class="topbar">
    <a class="brand" href={links.changes()}>
        <span class="brandmark" aria-hidden="true">
            <svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7">
                <rect x="9" y="3" width="6" height="6" rx="1" /><rect x="3" y="15" width="6" height="6" rx="1" />
                <rect x="15" y="15" width="6" height="6" rx="1" /><path d="M12 9v3M6 15v-3h12v3" />
            </svg>
        </span>
        adSpy
    </a>
    <nav aria-label="Pages">
        <a href={links.changes()} aria-current={route.name === 'changes' ? 'page' : undefined}>Changes</a>
        <a href={links.objects()} aria-current={onObjects ? 'page' : undefined}>Objects</a>
    </nav>
    <StatusIndicator />
</header>

<main class="shell">
    <HealthBanner />

    {#if route.name === 'changes'}
        <ChangeFeed />
    {:else if route.name === 'objects'}
        <ObjectsPage />
    {:else if route.name === 'failures'}
        <FailureList />
    {:else if route.name === 'object' || route.name === 'version'}
        <ObjectPage objectId={route.objectId} versionId={route.name === 'version' ? route.versionId : null} />
    {:else if route.name === 'dn'}
        <div class="empty message">
            {#if dnError}
                <strong>Object not found</strong>
                {dnError}
            {:else}
                Looking up {route.dn}...
            {/if}
        </div>
    {:else}
        <div class="empty message">
            <strong>Page not found</strong>
            <a href={links.changes()}>Go to recent changes</a>
        </div>
    {/if}
</main>

<style>
    .topbar {
        min-height: 58px;
        border-bottom: 1px solid var(--line);
        display: flex;
        align-items: center;
        padding: 0 clamp(16px, 4vw, 56px);
        gap: 8px 28px;
        flex-wrap: wrap;
    }

    .brand {
        display: flex;
        gap: 10px;
        align-items: center;
        font-weight: 650;
        font-size: 15px;
        color: var(--text);
    }

    .brand:hover {
        text-decoration: none;
    }

    .brandmark {
        width: 26px;
        height: 26px;
        display: grid;
        place-items: center;
        border: 1px solid var(--accent-line);
        border-radius: 7px;
        background: var(--accent-bg);
        color: var(--accent);
    }

    nav {
        display: flex;
        gap: 4px;
        margin-right: auto;
    }

    nav a {
        padding: 6px 12px;
        border-radius: 7px;
        color: var(--muted);
        font-weight: 550;
        border: 1px solid transparent;
    }

    nav a:hover {
        color: var(--text);
        text-decoration: none;
    }

    nav a[aria-current='page'] {
        color: var(--accent);
        background: var(--accent-bg);
        border-color: var(--accent-line);
    }

    .shell {
        max-width: 1440px;
        margin: auto;
        padding: 28px clamp(16px, 4vw, 56px) 48px;
    }

    .message {
        margin-top: 40px;
        overflow-wrap: anywhere;
    }

    @media (max-width: 720px) {
        .topbar {
            padding: 8px 12px;
        }

        .shell {
            padding: 20px 12px 40px;
        }
    }
</style>
