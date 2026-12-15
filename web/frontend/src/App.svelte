<script lang="ts">
    import ObjectList from './lib/ObjectList.svelte';
    import ObjectTimeline from './lib/ObjectTimeline.svelte';
    import AttributeDiff from './lib/AttributeDiff.svelte';
    import ChangeFeed from './lib/ChangeFeed.svelte';
    import VersionView from './lib/VersionView.svelte';
    import HealthBanner from './lib/HealthBanner.svelte';
    import { fetchObject, fetchObjectByDN, ApiError } from './lib/api';
    import { router, links } from './lib/router.svelte';
    import type { ADObject, TimelineEntry } from './lib/types';
    import { extractType, getErrorMessage } from './lib/utils';

    let route = $derived(router.current);

    // The object the current URL points at, if any.
    let routeObjectId = $derived(
        route.name === 'object' || route.name === 'version' ? route.objectId : null
    );

    let selectedObject: ADObject | null = $state(null);
    let objectError: string | null = $state(null);
    let expandedVersion: number | null = $state(null);
    let sidebarCollapsed = $state(false);

    // Load the object named in the URL, unless it is the one already shown.
    $effect(() => {
        const id = routeObjectId;
        if (!id) {
            selectedObject = null;
            objectError = null;
            return;
        }
        if (selectedObject?.id === id) return;

        selectedObject = null;
        objectError = null;
        expandedVersion = null;
        fetchObject(id)
            .then((object) => {
                if (routeObjectId === id) selectedObject = object;
            })
            .catch((e) => {
                if (routeObjectId !== id) return;
                objectError = e instanceof ApiError && (e.status === 404 || e.status === 400)
                    ? 'This object has not been recorded. The link may be wrong, or the data may have been reset.'
                    : getErrorMessage(e);
            });
    });

    // A #/dn/... link names an object by distinguished name. Look it up and
    // go to its timeline.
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

    function handleObjectSelect(event: CustomEvent<ADObject>) {
        selectedObject = event.detail;
        expandedVersion = null;
        router.go(links.object(event.detail.id));
    }

    function handleVersionExpand(event: CustomEvent<number>) {
        expandedVersion = event.detail;
    }

    function toggleSidebar() {
        sidebarCollapsed = !sidebarCollapsed;
    }
</script>

<div class="app">
    <aside class="sidebar" class:collapsed={sidebarCollapsed}>
        <div class="sidebar-header">
            <h1 class="logo"><a href={links.changes()}>adSpy</a></h1>
            <button class="collapse-btn" onclick={toggleSidebar} title={sidebarCollapsed ? 'Expand' : 'Collapse'}>
                {sidebarCollapsed ? '→' : '←'}
            </button>
        </div>
        {#if !sidebarCollapsed}
            <nav class="sidebar-nav">
                <a href={links.changes()} class:active={route.name === 'changes'}>Recent changes</a>
            </nav>
            <ObjectList onselect={handleObjectSelect} selectedId={routeObjectId ?? undefined} />
        {/if}
    </aside>

    <main class="main-content">
        <HealthBanner />

        {#if route.name === 'changes'}
            <ChangeFeed />
        {:else if route.name === 'dn'}
            <div class="welcome">
                <div class="welcome-content">
                    {#if dnError}
                        <h2>Object not found</h2>
                        <p>{dnError}</p>
                    {:else}
                        <p>Looking up {route.dn}...</p>
                    {/if}
                </div>
            </div>
        {:else if route.name === 'not-found'}
            <div class="welcome">
                <div class="welcome-content">
                    <h2>Page not found</h2>
                    <p><a href={links.changes()}>Go to recent changes</a></p>
                </div>
            </div>
        {:else if objectError}
            <div class="welcome">
                <div class="welcome-content">
                    <h2>Object not found</h2>
                    <p>{objectError}</p>
                </div>
            </div>
        {:else if !selectedObject}
            <div class="welcome">
                <div class="welcome-content">
                    <p>Loading object...</p>
                </div>
            </div>
        {:else}
            <header class="object-header">
                <div class="object-info">
                    <span class="object-type-badge" title={selectedObject.type}>{extractType(selectedObject.type)}</span>
                    <h2 class="object-dn" title={selectedObject.dn}>
                        <a href={links.object(selectedObject.id)}>{selectedObject.dn}</a>
                    </h2>
                </div>
            </header>

            <div class="timeline-area">
                {#if route.name === 'version'}
                    <VersionView objectId={route.objectId} versionId={route.versionId} />
                {:else}
                    <ObjectTimeline
                        object={selectedObject}
                        onexpand={handleVersionExpand}
                    >
                        {#snippet changes(entry: TimelineEntry)}
                            {#if expandedVersion === entry.version_id}
                                <AttributeDiff versionId={entry.version_id} />
                            {/if}
                        {/snippet}
                    </ObjectTimeline>
                {/if}
            </div>
        {/if}
    </main>
</div>

<style>
    :global(*) {
        box-sizing: border-box;
    }

    .app {
        display: flex;
        height: 100vh;
        overflow: hidden;
        background: var(--bg-base);
    }

    /* Sidebar */
    .sidebar {
        width: 360px;
        min-width: 360px;
        background: var(--bg-surface);
        display: flex;
        flex-direction: column;
        transition: width 0.2s ease, min-width 0.2s ease;
        box-shadow: var(--shadow-soft);
        z-index: 10;
    }

    .sidebar.collapsed {
        width: 56px;
        min-width: 56px;
    }

    .sidebar-header {
        display: flex;
        align-items: center;
        justify-content: space-between;
        padding: 1rem 1.25rem;
        background: var(--bg-elevated);
    }

    .logo {
        margin: 0;
        font-size: 1.2rem;
        font-weight: 600;
        color: var(--accent-primary);
        letter-spacing: -0.02em;
    }

    .collapsed .logo {
        display: none;
    }

    .collapsed .sidebar-header {
        justify-content: center;
        padding: 1rem;
    }

    .collapse-btn {
        background: var(--bg-hover);
        border: none;
        color: var(--text-muted);
        font-size: 0.9rem;
        padding: 0.5rem 0.75rem;
        border-radius: 6px;
    }

    .collapse-btn:hover {
        background: var(--border-medium);
        color: var(--text-secondary);
    }

    .logo a,
    .object-dn a {
        color: inherit;
        text-decoration: none;
    }

    .welcome-content a {
        color: var(--accent-primary);
    }

    .sidebar-nav {
        padding: 0.75rem 1rem 0;
    }

    .sidebar-nav a {
        display: block;
        padding: 0.5rem 0.75rem;
        border-radius: 6px;
        color: var(--text-secondary);
        font-size: 0.9rem;
        text-decoration: none;
    }

    .sidebar-nav a:hover {
        background: var(--bg-hover);
        color: var(--text-primary);
    }

    .sidebar-nav a.active {
        background: var(--accent-primary-dim);
        color: var(--accent-primary);
    }

    /* Main Content */
    .main-content {
        flex: 1;
        display: flex;
        flex-direction: column;
        overflow: hidden;
        background: var(--bg-base);
        padding: 1.5rem 2rem;
    }

    .welcome {
        flex: 1;
        display: flex;
        align-items: center;
        justify-content: center;
    }

    .welcome-content {
        text-align: center;
        color: var(--text-muted);
    }

    .welcome-content h2 {
        margin: 0 0 0.75rem;
        font-size: 1.75rem;
        font-weight: 500;
        color: var(--text-secondary);
    }

    .welcome-content p {
        margin: 0;
        font-size: 1rem;
    }

    /* Object Header */
    .object-header {
        padding: 1.25rem 0;
        margin-bottom: 1.5rem;
        border-bottom: 1px solid var(--border-subtle);
    }

    .object-info {
        display: flex;
        align-items: center;
        gap: 1rem;
    }

    .object-type-badge {
        padding: 0.35rem 0.75rem;
        background: var(--accent-primary-dim);
        color: var(--accent-primary);
        border-radius: 6px;
        font-size: 0.7rem;
        font-weight: 600;
        text-transform: uppercase;
        letter-spacing: 0.05em;
    }

    .object-dn {
        margin: 0;
        font-size: 1rem;
        font-weight: 500;
        font-family: 'JetBrains Mono', 'Consolas', monospace;
        color: var(--text-primary);
        overflow: hidden;
        text-overflow: ellipsis;
        white-space: nowrap;
    }

    /* Timeline Area */
    .timeline-area {
        flex: 1;
        overflow: hidden;
        display: flex;
        flex-direction: column;
        width: 100%;
    }
</style>
