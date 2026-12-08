<script lang="ts">
  import { onMount } from 'svelte';
  import type { Component } from 'svelte';

  export interface ContextMenuItem {
    label?: string;
    icon?: Component<any>;
    href?: string;
    target?: string;
    onclick?: () => void;
    danger?: boolean;
    disabled?: boolean;
    divider?: boolean;
  }

  interface Props {
    open: boolean;
    x: number;
    y: number;
    title?: string;
    items: ContextMenuItem[];
    onClose: () => void;
  }

  let {
    open = false,
    x = 0,
    y = 0,
    title,
    items = [],
    onClose,
  }: Props = $props();

  let menuEl = $state<HTMLDivElement | null>(null);
  let clampedX = $state(0);
  let clampedY = $state(0);

  $effect(() => {
    if (!open) return;
    clampedX = x;
    clampedY = y;
    if (typeof window === 'undefined') return;

    requestAnimationFrame(() => {
      if (!menuEl) return;
      const rect = menuEl.getBoundingClientRect();
      const pad = 8;
      const maxX = Math.max(pad, window.innerWidth - rect.width - pad);
      const maxY = Math.max(pad, window.innerHeight - rect.height - pad);
      clampedX = Math.min(Math.max(pad, x), maxX);
      clampedY = Math.min(Math.max(pad, y), maxY);
    });
  });

  onMount(() => {
    const handlePointerDown = (e: PointerEvent) => {
      if (!open) return;
      if (menuEl && e.target instanceof Node && menuEl.contains(e.target)) {
        return;
      }
      onClose();
    };
    const handleKeyDown = (e: KeyboardEvent) => {
      if (open && e.key === 'Escape') {
        onClose();
      }
    };
    const handleScrollOrResize = () => {
      if (open) onClose();
    };

    window.addEventListener('pointerdown', handlePointerDown, true);
    window.addEventListener('keydown', handleKeyDown);
    window.addEventListener('scroll', handleScrollOrResize, true);
    window.addEventListener('resize', handleScrollOrResize);

    return () => {
      window.removeEventListener('pointerdown', handlePointerDown, true);
      window.removeEventListener('keydown', handleKeyDown);
      window.removeEventListener('scroll', handleScrollOrResize, true);
      window.removeEventListener('resize', handleScrollOrResize);
    };
  });
</script>

{#if open}
  <div
    bind:this={menuEl}
    role="menu"
    tabindex="-1"
    style="left: {clampedX}px; top: {clampedY}px;"
    class="fixed z-[120] min-w-[196px] max-w-[260px] py-1.5 rounded-xl bg-[#12131c]/95 backdrop-blur-xl border border-white/15 shadow-[0_14px_40px_rgba(0,0,0,0.7)] text-xs text-slate-200 select-none animate-in fade-in zoom-in-95 duration-100"
    oncontextmenu={(e) => e.preventDefault()}
  >
    {#if title}
      <div class="px-3 py-1.5 mb-1 border-b border-white/[0.08] text-[10px] font-mono text-slate-400 truncate" {title}>
        {title}
      </div>
    {/if}

    {#each items as item}
      {#if item.divider}
        <div class="my-1 border-t border-white/[0.08]"></div>
      {:else if item.href && !item.disabled}
        {@const Icon = item.icon}
        <a
          href={item.href}
          target={item.target}
          rel={item.target === '_blank' ? 'noopener noreferrer' : undefined}
          role="menuitem"
          onclick={() => onClose()}
          class="w-full px-3 py-2 flex items-center gap-2.5 text-left transition cursor-pointer {item.danger
            ? 'text-rose-400 hover:bg-rose-500/15 hover:text-rose-300'
            : 'text-slate-200 hover:bg-white/[0.08] hover:text-white'}"
        >
          {#if Icon}
            <Icon class="w-3.5 h-3.5 shrink-0 opacity-85" />
          {/if}
          <span class="truncate">{item.label}</span>
        </a>
      {:else}
        {@const Icon = item.icon}
        <button
          type="button"
          role="menuitem"
          disabled={item.disabled}
          onclick={() => {
            if (item.disabled) return;
            item.onclick?.();
            onClose();
          }}
          class="w-full px-3 py-2 flex items-center gap-2.5 text-left transition {item.disabled
            ? 'opacity-40 cursor-not-allowed text-slate-500'
            : item.danger
              ? 'text-rose-400 hover:bg-rose-500/15 hover:text-rose-300 cursor-pointer'
              : 'text-slate-200 hover:bg-white/[0.08] hover:text-white cursor-pointer'}"
        >
          {#if Icon}
            <Icon class="w-3.5 h-3.5 shrink-0 opacity-85" />
          {/if}
          <span class="truncate">{item.label}</span>
        </button>
      {/if}
    {/each}
  </div>
{/if}
