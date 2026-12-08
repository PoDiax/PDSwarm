<script lang="ts">
  import { onMount } from 'svelte';
  import Layout from './lib/components/Layout.svelte';
  import Setup from './routes/Setup.svelte';
  import Login from './routes/Login.svelte';
  import Dashboard from './routes/Dashboard.svelte';
  import Containers from './routes/Containers.svelte';
  import ContainerDetail from './routes/ContainerDetail.svelte';
  import Stacks from './routes/Stacks.svelte';
  import StackEditor from './routes/StackEditor.svelte';
  import Images from './routes/Images.svelte';
  import Volumes from './routes/Volumes.svelte';
  import Networks from './routes/Networks.svelte';
  import Templates from './routes/Templates.svelte';
  import SettingsView from './routes/Settings.svelte';
  import { auth } from './lib/stores/auth.svelte';
  import { environmentStore } from './lib/stores/environment.svelte';
  import { resourceStore } from './lib/stores/resources.svelte';
  import { tasksStore } from './lib/stores/tasks.svelte';
  import {
    Box,
    Layers,
    Disc,
    HardDrive,
    Network,
    Settings,
    Cpu,
  } from '@lucide/svelte';
  import { systemApi } from './lib/api';
  import {
    parseLocation,
    tabToPath,
    containerPath,
    stackPath,
    shouldHandleSpaClick,
  } from './lib/navigation';

  const initialRoute =
    typeof window !== 'undefined'
      ? parseLocation(window.location.pathname)
      : {
          activeTab: 'dashboard',
          selectedContainerId: null,
          isStackEditorOpen: false,
          selectedStackName: null,
        };

  let activeTab = $state(initialRoute.activeTab);
  let selectedContainerId = $state<string | null>(initialRoute.selectedContainerId);
  let isStackEditorOpen = $state(initialRoute.isStackEditorOpen);
  let selectedStackName = $state<string | null>(initialRoute.selectedStackName);
  let hostStatus = $state<'connected' | 'disconnected' | 'connecting'>('connected');
  let pingVersion = $state<string | null>(null);
  let telemetryTimer: ReturnType<typeof setInterval> | null = null;

  const defaultVersion = typeof __APP_VERSION__ !== 'undefined' ? __APP_VERSION__ : '0.2.6';
  const appVersion = $derived(
    resourceStore.systemInfo?.version ||
      resourceStore.systemInfo?.app_version ||
      resourceStore.systemInfo?.pdswarm_version ||
      pingVersion ||
      defaultVersion
  );
  const hostVersion = $derived(
    resourceStore.systemInfo?.server_version ||
      resourceStore.systemInfo?.ServerVersion ||
      'Engine Ready'
  );

  async function loadTelemetry(force = false, silent = false) {
    try {
      const [pingRes] = await Promise.allSettled([
        systemApi.ping(),
        resourceStore.fetchSystemInfo({ force, silent }),
      ]);
      if (pingRes.status === 'fulfilled' && pingRes.value) {
        const ping = pingRes.value;
        if (ping.status === 'OK' || ping.status === 'ok') {
          hostStatus = 'connected';
          if (ping.version) {
            pingVersion = ping.version;
          }
        }
      }
    } catch {
      // Offline or mock mode in development
    }
  }

  function startAuthenticatedSession(force = false) {
    tasksStore.startPolling();
    void loadTelemetry(force);
    if (telemetryTimer) {
      clearInterval(telemetryTimer);
    }
    telemetryTimer = setInterval(() => {
      if (typeof document !== 'undefined' && document.hidden) return;
      void loadTelemetry(true, true);
    }, 1000);
  }

  function stopAuthenticatedSession() {
    tasksStore.stopPolling();
    if (telemetryTimer) {
      clearInterval(telemetryTimer);
      telemetryTimer = null;
    }
  }

  onMount(() => {
    if (typeof window !== 'undefined') {
      const savedTheme = localStorage.getItem('pdswarm_theme') || 'obsidian-violet';
      document.documentElement.setAttribute('data-theme', savedTheme);
    }

    (async () => {
      await auth.checkAuth();
      if (!auth.needsSetup && (!auth.authEnabled || auth.isAuthenticated)) {
        startAuthenticatedSession();
      }
    })();

    const handleEnvChange = () => {
      selectedContainerId = null;
      selectedStackName = null;
      isStackEditorOpen = false;
      resourceStore.reset();
      void loadTelemetry(true);
    };
    window.addEventListener('pdswarm:environment-changed', handleEnvChange);

    const handlePopState = () => {
      const route = parseLocation(window.location.pathname);
      activeTab = route.activeTab;
      selectedContainerId = route.selectedContainerId;
      isStackEditorOpen = route.isStackEditorOpen;
      selectedStackName = route.selectedStackName;
    };
    window.addEventListener('popstate', handlePopState);

    return () => {
      stopAuthenticatedSession();
      window.removeEventListener('pdswarm:environment-changed', handleEnvChange);
      window.removeEventListener('popstate', handlePopState);
    };
  });

  function pushPath(path: string) {
    if (typeof window !== 'undefined' && window.location.pathname !== path) {
      window.history.pushState(null, '', path);
    }
  }

  function handleNavigate(tab: string) {
    activeTab = tab;
    if (tab === 'containers') {
      selectedContainerId = null;
    }
    if (tab === 'stacks') {
      isStackEditorOpen = false;
      selectedStackName = null;
    }
    pushPath(tabToPath(tab));
  }

  function handleSelectContainer(id: string) {
    selectedContainerId = id;
    activeTab = 'containers';
    pushPath(containerPath(id));
  }

  function handleBackToContainers() {
    selectedContainerId = null;
    pushPath(tabToPath('containers'));
  }

  function handleOpenNewStack() {
    selectedStackName = null;
    isStackEditorOpen = true;
    pushPath(stackPath(null));
  }

  function handleOpenEditStack(name: string) {
    selectedStackName = name;
    isStackEditorOpen = true;
    pushPath(stackPath(name));
  }

  function handleNavigateToStack(name: string) {
    selectedContainerId = null;
    activeTab = 'stacks';
    handleOpenEditStack(name);
  }

  function handleCloseStackEditor() {
    isStackEditorOpen = false;
    selectedStackName = null;
    pushPath(tabToPath('stacks'));
  }

  function handleStackDeployed() {
    isStackEditorOpen = false;
    selectedStackName = null;
    pushPath(tabToPath('stacks'));
  }

  async function handleLogout() {
    stopAuthenticatedSession();
    resourceStore.reset();
    await auth.logout();
  }
</script>

{#if auth.isLoading && !auth.initialized}
  <div class="min-h-screen flex items-center justify-center bg-[#0a0b10] text-white">
    <div class="flex flex-col items-center gap-3">
      <div class="w-12 h-12 rounded-2xl bg-gradient-to-br from-violet-600 to-indigo-700 text-white shadow-[0_0_25px_rgba(124,58,237,0.5)] flex items-center justify-center border border-violet-400/30">
        <Cpu class="w-6 h-6 animate-pulse" />
      </div>
      <span class="text-xs font-mono text-slate-400 animate-pulse">Initializing PDSwarm...</span>
    </div>
  </div>
{:else if auth.needsSetup}
  <Setup onComplete={() => startAuthenticatedSession(true)} />
{:else if auth.authEnabled && !auth.isAuthenticated}
  <Login onSuccess={() => startAuthenticatedSession(true)} />
{:else}
  <Layout
    {activeTab}
    {appVersion}
    user={auth.user}
    {hostStatus}
    {hostVersion}
    onNavigate={handleNavigate}
    onLogout={handleLogout}
  >
  {#key environmentStore.activeId}
    {#if activeTab === 'dashboard'}
      <Dashboard onNavigate={handleNavigate} />
    {:else if activeTab === 'containers'}
      {#if selectedContainerId}
        <ContainerDetail
          containerId={selectedContainerId}
          onBack={handleBackToContainers}
          onDeleted={handleBackToContainers}
          onReplaced={(newId) => selectedContainerId = newId}
          onNavigateToStack={handleNavigateToStack}
        />
      {:else}
        <Containers
          onSelectContainer={handleSelectContainer}
          onNavigate={handleNavigate}
          onNavigateToStack={handleNavigateToStack}
        />
      {/if}
    {:else if activeTab === 'stacks'}
      {#if isStackEditorOpen}
        <StackEditor
          stackName={selectedStackName}
          onClose={handleCloseStackEditor}
          onDeployed={handleStackDeployed}
        />
      {:else}
        <Stacks
          onNewStack={handleOpenNewStack}
          onEditStack={handleOpenEditStack}
          onNavigate={handleNavigate}
          onSelectContainer={handleSelectContainer}
        />
      {/if}
    {:else if activeTab === 'templates'}
      <Templates
        onNavigate={handleNavigate}
        onDeploySuccess={() => {
          handleNavigate('dashboard');
        }}
      />
    {:else if activeTab === 'images'}
      <Images onNavigate={handleNavigate} />
    {:else if activeTab === 'volumes'}
      <Volumes
        onNavigate={handleNavigate}
        onSelectContainer={handleSelectContainer}
      />
    {:else if activeTab === 'networks'}
      <Networks
        onNavigate={handleNavigate}
        onSelectContainer={handleSelectContainer}
      />
    {:else if activeTab === 'settings'}
      <SettingsView onNavigate={handleNavigate} />
    {:else}
      <!-- Secondary View Placeholder -->
      <div class="p-8 rounded-2xl bg-[#12131c] border border-white/[0.08] text-center space-y-4 animate-in fade-in duration-150">
        <div class="w-12 h-12 mx-auto rounded-2xl bg-violet-600/20 border border-violet-500/30 flex items-center justify-center text-violet-400 shadow-[0_0_20px_rgba(124,58,237,0.3)]">
          {#if activeTab === 'containers'}<Box class="w-6 h-6" />
          {:else if activeTab === 'stacks'}<Layers class="w-6 h-6" />
          {:else if activeTab === 'images'}<Disc class="w-6 h-6" />
          {:else if activeTab === 'volumes'}<HardDrive class="w-6 h-6" />
          {:else if activeTab === 'networks'}<Network class="w-6 h-6" />
          {:else}<Settings class="w-6 h-6" />
          {/if}
        </div>

        <div>
          <h2 class="text-xl font-bold text-white capitalize">{activeTab} Management</h2>
          <p class="text-xs text-slate-400 max-w-md mx-auto mt-1">
            Connected to PDSwarm API. The full {activeTab} view will be wired in Task 10-15.
          </p>
        </div>

        <div class="pt-2">
          <a
            href="/"
            onclick={(e) => {
              if (shouldHandleSpaClick(e)) {
                e.preventDefault();
                handleNavigate('dashboard');
              }
            }}
            class="inline-block px-4 py-2 rounded-xl bg-violet-600 hover:bg-violet-500 text-white text-xs font-semibold shadow-[0_0_15px_rgba(124,58,237,0.35)] transition"
          >
            &larr; Back to Dashboard
          </a>
        </div>
      </div>
    {/if}
  {/key}
</Layout>
{/if}
