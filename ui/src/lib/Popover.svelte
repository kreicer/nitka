<script lang="ts">
	import type { Snippet } from 'svelte';

	let {
		open = $bindable(),
		trigger,
		children,
		width = '18rem',
		align = 'left'
	}: { open: boolean; trigger: Snippet; children: Snippet; width?: string; align?: 'left' | 'right' } = $props();

	let el: HTMLElement;

	function onpointerdown(e: PointerEvent) {
		if (open && !el.contains(e.target as Node)) open = false;
	}
</script>

<svelte:window {onpointerdown} onkeydown={(e) => open && e.key === 'Escape' && (open = false)} />

<span class="popover" bind:this={el}>
	{@render trigger()}
	{#if open}
		<div class="panel" class:right={align === 'right'} style:width>{@render children()}</div>
	{/if}
</span>

<style>
	.popover {
		position: relative;
		display: inline-flex;
	}

	.panel {
		position: absolute;
		z-index: 6;
		top: calc(100% + 4px);
		left: 0;
		padding: 0.35rem;
		background: var(--bg);
		border: 1px solid var(--line);
		border-radius: var(--radius);
		box-shadow: 0 10px 30px rgb(0 0 0 / 0.18);
	}

	.panel.right {
		left: auto;
		right: 0;
	}

	.panel :global(input) {
		width: 100%;
		margin-bottom: 0.3rem;
	}

	.panel :global(ul) {
		list-style: none;
		margin: 0;
		padding: 0;
		max-height: 16rem;
		overflow: auto;
	}

	.panel :global(li button) {
		width: 100%;
		text-align: left;
		border: none;
		padding: 0.35rem 0.6rem;
	}

	.panel :global(li button.active) {
		background: var(--soft);
	}

	.panel :global(li button.current) {
		font-weight: 600;
	}

	.panel :global(.none) {
		padding: 0.35rem 0.6rem;
		font-size: 0.9rem;
	}
</style>
