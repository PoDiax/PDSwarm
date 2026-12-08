export interface ParsedRoute {
  activeTab: string;
  selectedContainerId: string | null;
  isStackEditorOpen: boolean;
  selectedStackName: string | null;
}

const VALID_TABS = new Set([
  'dashboard',
  'containers',
  'stacks',
  'templates',
  'images',
  'volumes',
  'networks',
  'settings',
]);

export function tabToPath(tab: string): string {
  if (!tab || tab === 'dashboard') return '/';
  if (VALID_TABS.has(tab)) return `/${tab}`;
  return '/';
}

export function containerPath(id: string): string {
  return `/containers/${encodeURIComponent(id)}`;
}

export function stackPath(name?: string | null): string {
  return name ? `/stacks/${encodeURIComponent(name)}` : '/stacks/new';
}

export function parseLocation(pathname: string): ParsedRoute {
  const clean = pathname.replace(/\/+$/, '') || '/';
  if (clean === '/' || clean === '/dashboard') {
    return {
      activeTab: 'dashboard',
      selectedContainerId: null,
      isStackEditorOpen: false,
      selectedStackName: null,
    };
  }

  const parts = clean.slice(1).split('/');
  const section = parts[0];

  if (section === 'containers') {
    const id = parts[1] ? decodeURIComponent(parts[1]) : null;
    return {
      activeTab: 'containers',
      selectedContainerId: id,
      isStackEditorOpen: false,
      selectedStackName: null,
    };
  }

  if (section === 'stacks') {
    if (parts[1] === 'new') {
      return {
        activeTab: 'stacks',
        selectedContainerId: null,
        isStackEditorOpen: true,
        selectedStackName: null,
      };
    }
    if (parts[1]) {
      return {
        activeTab: 'stacks',
        selectedContainerId: null,
        isStackEditorOpen: true,
        selectedStackName: decodeURIComponent(parts[1]),
      };
    }
    return {
      activeTab: 'stacks',
      selectedContainerId: null,
      isStackEditorOpen: false,
      selectedStackName: null,
    };
  }

  if (VALID_TABS.has(section)) {
    return {
      activeTab: section,
      selectedContainerId: null,
      isStackEditorOpen: false,
      selectedStackName: null,
    };
  }

  return {
    activeTab: 'dashboard',
    selectedContainerId: null,
    isStackEditorOpen: false,
    selectedStackName: null,
  };
}

/**
 * Returns true only for plain left-clicks (no modifier keys) so that
 * middle-click, Ctrl/Cmd+click, Shift+click, and context menu "Open in new tab"
 * fall through to the browser's native anchor navigation.
 */
export function shouldHandleSpaClick(event: MouseEvent): boolean {
  return (
    event.button === 0 &&
    !event.metaKey &&
    !event.ctrlKey &&
    !event.shiftKey &&
    !event.altKey &&
    !event.defaultPrevented
  );
}
