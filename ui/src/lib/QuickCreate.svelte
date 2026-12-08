<script lang="ts">
	import { goto } from '$app/navigation';
	import { untrack } from 'svelte';
	import { post } from './api';
	import DomainPicker from './DomainPicker.svelte';
	import { focus } from './focus';

	// Without domains the domain is fixed and not shown.
	let {
		domain: initial = '',
		domains,
		onclose
	}: { domain?: string; domains?: string[]; onclose: () => void } = $props();

	let title = $state('');
	// The picker starts at the given domain and then belongs to the user.
	let domain = $state(untrack(() => initial));
	let error = $state('');
	let busy = $state(false);
	let root: HTMLElement | undefined = $state();

	async function create() {
		if (!title.trim() || busy) return;
		busy = true;
		error = '';
		try {
			const { id } = await post<{ id: string }>('/pages', { title, domain: domains ? domain : initial });
			onclose();
			goto(`/p/${id}?edit`);
		} catch (e) {
			error = (e as Error).message;
		} finally {
			busy = false;
		}
	}

	function onkeydown(e: KeyboardEvent) {
		if (e.key === 'Enter') {
			e.preventDefault();
			create();
		} else if (e.key === 'Escape') onclose();
	}

	function onpointerdown(e: PointerEvent) {
		if (!root || root.contains(e.target as Node)) return;
		if (title.trim()) create();
		else onclose();
	}
</script>

<svelte:window {onpointerdown} />

<div class="quick" bind:this={root}>
	<input
		bind:value={title}
		{onkeydown}
		aria-label="New page title"
		disabled={busy}
		{@attach focus}
	/>
	{#if domains}<DomainPicker bind:value={domain} {domains} />{/if}
	{#if error}<p class="error">{error}</p>{/if}
</div>

<style>
	.quick {
		position: relative;
		display: flex;
		align-items: center;
		gap: 0.4rem;
		flex: 1;
		min-width: 0;
	}

	input {
		flex: 1;
		min-width: 0;
		border: none;
		background: none;
		padding: 0;
		font: inherit;
	}

	input:focus {
		outline: none;
	}

	.error {
		position: absolute;
		top: calc(100% + 0.4rem);
		left: 0;
		margin: 0;
		padding: 0.4rem 0.6rem;
		background: var(--bg);
		border: 1px solid var(--line);
		border-radius: 6px;
		color: var(--accent);
		font-size: 0.85rem;
		white-space: nowrap;
	}
</style>
