<script lang="ts">
	import PageScreen from '../PageScreen.svelte';
	import X from 'phosphor-svelte/lib/XIcon';

	let { id, onclose }: { id: string; onclose: () => void } = $props();

	function onkeydown(e: KeyboardEvent) {
		const t = document.activeElement as HTMLElement | null;
		if (e.key !== 'Escape' || t?.isContentEditable || t?.matches('input, textarea, select')) return;
		if (document.querySelector('.popover .panel')) return;
		onclose();
	}
</script>

<svelte:window {onkeydown} />

<div class="backdrop" role="presentation" onpointerdown={(e) => e.target === e.currentTarget && onclose()}>
	<div class="sheet" role="dialog" aria-modal="true">
		<button class="close" title="Back to the map (Esc)" aria-label="Back to the map" onclick={onclose}><X size={18} /></button>
		{#key id}<PageScreen {id} />{/key}
	</div>
</div>

<style>
	.backdrop {
		position: fixed;
		z-index: 20;
		inset: 0;
		display: flex;
		justify-content: center;
		padding: 3rem 1rem 1rem;
		background: rgb(0 0 0 / 0.35);
	}

	.sheet {
		position: relative;
		box-sizing: border-box;
		width: min(820px, 100%);
		max-height: 100%;
		overflow: auto;
		padding: 1rem 2rem 2rem;
		background: var(--bg);
		border: 1px solid var(--line);
		border-radius: 12px;
		box-shadow: 0 20px 60px rgb(0 0 0 / 0.3);
	}

	.close {
		position: sticky;
		z-index: 2;
		top: 0;
		float: right;
		display: inline-flex;
		margin: 0 -1.2rem 0 0.5rem;
		padding: 0.35rem;
		border: none;
		color: var(--muted);
	}

	.close:hover {
		color: var(--fg);
		background: var(--soft);
	}
</style>
