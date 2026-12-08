<script lang="ts" module>
	type Entry = { n: string; c: string[]; t: string[] };
	let catalog: Promise<Entry[]> | undefined;
	const loadCatalog = () =>
		(catalog ??= fetch('/icons/ph/catalog.json').then((r) => {
			if (!r.ok) throw new Error('Could not load icons');
			return r.json();
		}));
</script>

<script lang="ts">
	import type { Snippet } from 'svelte';
	import Icon from './Icon.svelte';
	import Popover from './Popover.svelte';
	import { focus } from './focus';

	let {
		value = $bindable(),
		button,
		align = 'left'
	}: { value: string; button: Snippet<[() => void]>; align?: 'left' | 'right' } = $props();

	const categories: [string, string][] = [
		['technology & development', 'Tech'],
		['office', 'Office'],
		['communications', 'Communication'],
		['people', 'People'],
		['objects', 'Objects'],
		['system', 'System'],
		['editor', 'Text'],
		['design', 'Design'],
		['media', 'Media'],
		['finances', 'Finance'],
		['commerce', 'Commerce'],
		['maps & travel', 'Maps'],
		['health & wellness', 'Health'],
		['nature', 'Nature'],
		['weather', 'Weather'],
		['games', 'Games'],
		['arrows', 'Arrows'],
		['brands', 'Brands']
	];

	let open = $state(false);
	let q = $state('');
	let category = $state(categories[0][0]);
	let icons = $state<Entry[]>([]);
	let error = $state('');

	const shown = $derived.by(() => {
		const needle = q.trim().toLowerCase();
		if (!needle) return icons.filter((i) => i.c.includes(category));
		return icons.filter((i) => i.n.includes(needle) || i.t.some((t) => t.startsWith(needle))).slice(0, 160);
	});

	function show() {
		q = '';
		open = true;
		loadCatalog().then((c) => (icons = c), (e) => (error = e.message));
	}

	function choose(name: string) {
		value = name;
		open = false;
	}
</script>

<Popover bind:open width="22.5rem" {align}>
	{#snippet trigger()}{@render button(show)}{/snippet}
	<div class="head">
		<input bind:value={q} placeholder="Search: rocket, server, book" {@attach focus} aria-label="Search icons" />
		{#if value}<button type="button" class="remove" onclick={() => choose('')}>Remove</button>{/if}
	</div>
	{#if !q.trim()}
		<div class="cats">
			{#each categories as [id, label] (id)}
				<button type="button" class:on={category === id} onclick={() => (category = id)}>{label}</button>
			{/each}
		</div>
	{/if}
	<div class="grid">
		{#each shown as i (i.n)}
			<button type="button" class:current={value === 'ph:' + i.n} title={i.n} onclick={() => choose('ph:' + i.n)}>
				<Icon name={'ph:' + i.n} size="1.4rem" />
			</button>
		{/each}
	</div>
	{#if error}<p class="none">{error}</p>{:else if icons.length && !shown.length}<p class="none muted">Nothing found</p>{/if}
</Popover>

<style>
	.head {
		display: flex;
		gap: 0.3rem;
	}

	.head input {
		flex: 1;
	}

	.remove {
		align-self: flex-start;
		border: none;
		color: var(--muted);
		font-size: 0.85rem;
		padding: 0.5rem;
	}

	.cats {
		display: flex;
		flex-wrap: wrap;
		gap: 0.15rem;
		margin-bottom: 0.3rem;
	}

	.cats button {
		border: none;
		padding: 0.1rem 0.45rem;
		font-size: 0.78rem;
		color: var(--muted);
		border-radius: 999px;
	}

	.cats button.on {
		background: var(--soft);
		color: var(--fg);
	}

	.grid {
		display: grid;
		grid-template-columns: repeat(9, 1fr);
		max-height: 15rem;
		overflow: auto;
	}

	.grid button {
		display: flex;
		align-items: center;
		justify-content: center;
		aspect-ratio: 1;
		border: none;
		padding: 0;
	}

	.grid button.current {
		background: var(--soft);
		color: var(--accent);
	}
</style>
