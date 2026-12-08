import {
  systemApi,
  containerApi,
  imageApi,
  volumeApi,
  networkApi,
  stackApi,
} from '../api';
import type {
  SystemInfo,
  Container,
  Image,
  Volume,
  Network,
  Stack,
} from '../types';

export type ResourceKey =
  | 'systemInfo'
  | 'containers'
  | 'images'
  | 'volumes'
  | 'networks'
  | 'stacks';

export interface FetchOptions {
  /** Bypass minAgeMs freshness check and force a network request. */
  force?: boolean;
  /** Skip network call if resource was loaded within this many milliseconds. */
  minAgeMs?: number;
  /** Suppress fetching indicator when data is already loaded (for background polls). */
  silent?: boolean;
}

const DEFAULT_STALE_MS = 2000;

function emptyFlags(): Record<ResourceKey, boolean> {
  return {
    systemInfo: false,
    containers: false,
    images: false,
    volumes: false,
    networks: false,
    stacks: false,
  };
}

function emptyErrors(): Record<ResourceKey, string | null> {
  return {
    systemInfo: null,
    containers: null,
    images: null,
    volumes: null,
    networks: null,
    stacks: null,
  };
}

function emptyTimestamps(): Record<ResourceKey, number> {
  return {
    systemInfo: 0,
    containers: 0,
    images: 0,
    volumes: 0,
    networks: 0,
    stacks: 0,
  };
}

/**
 * Shared stale-while-revalidate cache for Docker host resources.
 * Prevents redundant API calls across tabs and allows progressive rendering.
 */
class ResourceStore {
  systemInfo = $state<SystemInfo | null>(null);
  containers = $state<Container[]>([]);
  images = $state<Image[]>([]);
  volumes = $state<Volume[]>([]);
  networks = $state<Network[]>([]);
  stacks = $state<Stack[]>([]);

  loaded = $state<Record<ResourceKey, boolean>>(emptyFlags());
  fetching = $state<Record<ResourceKey, boolean>>(emptyFlags());
  errors = $state<Record<ResourceKey, string | null>>(emptyErrors());
  lastUpdatedAt = $state<Record<ResourceKey, number>>(emptyTimestamps());

  private inFlight: Partial<Record<ResourceKey, Promise<void>>> = {};
  private generation = 0;

  constructor() {
    if (typeof window !== 'undefined') {
      window.addEventListener('pdswarm:environment-changed', () => {
        this.reset();
      });
    }
  }

  /** Clear cached data (e.g. on environment switch or logout). */
  reset(): void {
    this.generation += 1;
    this.inFlight = {};
    this.systemInfo = null;
    this.containers = [];
    this.images = [];
    this.volumes = [];
    this.networks = [];
    this.stacks = [];
    this.loaded = emptyFlags();
    this.fetching = emptyFlags();
    this.errors = emptyErrors();
    this.lastUpdatedAt = emptyTimestamps();
  }

  private async runFetch(
    key: ResourceKey,
    fetcher: () => Promise<void>,
    options: FetchOptions = {}
  ): Promise<void> {
    const { force = false, minAgeMs = DEFAULT_STALE_MS, silent = false } = options;

    if (this.inFlight[key]) {
      return this.inFlight[key]!;
    }

    const age = Date.now() - this.lastUpdatedAt[key];
    if (!force && this.loaded[key] && age < minAgeMs) {
      return;
    }

    const gen = this.generation;
    if (!silent || !this.loaded[key]) {
      this.fetching = { ...this.fetching, [key]: true };
    }
    this.errors = { ...this.errors, [key]: null };

    const promise = (async () => {
      try {
        await fetcher();
        if (gen !== this.generation) return;
        this.loaded = { ...this.loaded, [key]: true };
        this.lastUpdatedAt = { ...this.lastUpdatedAt, [key]: Date.now() };
      } catch (err: unknown) {
        if (gen !== this.generation) return;
        const msg = err instanceof Error ? err.message : `Failed to load ${key}`;
        this.errors = { ...this.errors, [key]: msg };
      } finally {
        if (gen === this.generation) {
          if (this.fetching[key]) {
            this.fetching = { ...this.fetching, [key]: false };
          }
          delete this.inFlight[key];
        }
      }
    })();

    this.inFlight[key] = promise;
    return promise;
  }

  fetchSystemInfo(options?: FetchOptions): Promise<void> {
    const gen = this.generation;
    return this.runFetch(
      'systemInfo',
      async () => {
        const info = await systemApi.getInfo();
        if (gen === this.generation && info) {
          this.systemInfo = info;
        }
      },
      options
    );
  }

  fetchContainers(options?: FetchOptions): Promise<void> {
    const gen = this.generation;
    return this.runFetch(
      'containers',
      async () => {
        const data = await containerApi.list(true);
        if (gen === this.generation) {
          this.containers = data || [];
        }
      },
      options
    );
  }

  fetchImages(options?: FetchOptions): Promise<void> {
    const gen = this.generation;
    return this.runFetch(
      'images',
      async () => {
        const data = await imageApi.list();
        if (gen === this.generation) {
          this.images = data || [];
        }
      },
      options
    );
  }

  fetchVolumes(options?: FetchOptions): Promise<void> {
    const gen = this.generation;
    return this.runFetch(
      'volumes',
      async () => {
        const res = await volumeApi.list();
        if (gen === this.generation) {
          this.volumes = res?.Volumes || [];
        }
      },
      options
    );
  }

  fetchNetworks(options?: FetchOptions): Promise<void> {
    const gen = this.generation;
    return this.runFetch(
      'networks',
      async () => {
        const data = await networkApi.list();
        if (gen === this.generation) {
          this.networks = data || [];
        }
      },
      options
    );
  }

  fetchStacks(options?: FetchOptions): Promise<void> {
    const gen = this.generation;
    return this.runFetch(
      'stacks',
      async () => {
        const data = await stackApi.list();
        if (gen === this.generation) {
          this.stacks = data || [];
        }
      },
      options
    );
  }

  /**
   * Kick off all dashboard resource fetches independently so each card
   * renders as soon as its own endpoint resolves.
   */
  fetchDashboard(options?: FetchOptions): Promise<void[]> {
    return Promise.all([
      this.fetchSystemInfo(options),
      this.fetchContainers(options),
      this.fetchImages(options),
      this.fetchVolumes(options),
      this.fetchNetworks(options),
      this.fetchStacks(options),
    ]);
  }
}

export const resourceStore = new ResourceStore();
