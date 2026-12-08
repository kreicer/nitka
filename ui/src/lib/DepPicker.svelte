<script lang="ts">
	import FileText from 'phosphor-svelte/lib/FileTextIcon';
	import Plus from 'phosphor-svelte/lib/PlusIcon';
	import X from 'phosphor-svelte/lib/XIcon';
	import { post, type PageRef } from './api';
	import Popover from './Popover.svelte';
	import { focus } from './focus';

	let {
		pages,
		selected = $bindable(),
		self,
		domain,
		oncreated,
		readonly = false
	}: {
		pages: PageRef[];
		selected: string[];
		self: string;
		domain: string;
		oncreated: (p: PageRef) => void;
		readonly?: boolean;
	} = $props();

	let open = $state(false);
	let q = $state('');
	let active = $state(0);
	let error = $state('');
	let moreOpen = $state(false);

	const byId = $derived(new Map(pages.map((p) => [p.id, p])));
	const options = $derived.by(() => {
		const needle = q.trim().toLowerCase();
		return pages
			.filter((p) => p.id !== self && !selected.includes(p.id))
			.filter((p) => !needle || p.title.toLowerCase().includes(needle))
			.sort((a, b) => a.title.localeCompare(b.title))
			.slice(0, 30);
	});
	const canCreate = $derived(
		q.trim() !== '' && !pages.some((p) => p.title.toLowerCase() === q.trim().toLowerCase())
	);
	const total = $derived(options.length + (canCreate ? 1 : 0));

	function add(id: string) {
		selected = [...selected, id];
		q = '';
		active = 0;
	}

	async function createStub() {
		error = '';
		const title = q.trim();
		try {
			const { id } = await post<{ id: string }>('/pages', { title, domain });
			oncreated({ id, title, icon: '', author: '', domain, freshness: 'current', is_stub: true });
			add(id);
		} catch (e) {
			error = (e as Error).message;
		}
	}

	function choose(i: number) {
		if (i < options.length) add(options[i].id);
		else if (canCreate) createStub();
	}

	function onkeydown(e: KeyboardEvent) {
		if (e.key === 'ArrowDown') active = Math.min(active + 1, total - 1);
		else if (e.key === 'ArrowUp') active = Math.max(active - 1, 0);
		else if (e.key === 'Enter' && total) choose(active);
		else return;
		e.preventDefault();
	}
</script>

{#snippet remove(id: string)}
	<button type="button" class="x" aria-label="Remove related page" onclick={() => (selected = selected.filter((x) => x !== id))}>
		<X size={12} />
	</button>
{/snippet}

{#if !readonly || selected.length}
<span class="deps">
	<span class="label muted" title="Related pages"><FileText size={15} /></span>
	{#if selected.length}
		<span class="chip">
			<a href="/p/{selected[0]}">{byId.get(selected[0])?.title ?? selected[0]}</a>
			{#if !readonly}{@render remove(selected[0])}{/if}
		</span>
	{/if}
	{#if selected.length > 1}
		<Popover bind:open={moreOpen}>
			{#snippet trigger()}
				<button type="button" class="more" class:on={moreOpen} onclick={() => (moreOpen = !moreOpen)}>+{selected.length - 1} more</button>
			{/snippet}
			<ul class="rest">
				{#each selected.slice(1) as id (id)}
					<li>
						<a href="/p/{id}" onclick={() => (moreOpen = false)}>{byId.get(id)?.title ?? id}</a>
						{#if !readonly}{@render remove(id)}{/if}
					</li>
				{/each}
			</ul>
		</Popover>
	{/if}
	{#if !readonly}
	<Popover bind:open>
		{#snippet trigger()}
			<button type="button" class="add" title="Add a related page" onclick={() => ((q = ''), (open = true))}>
				<Plus size={14} />
			</button>
		{/snippet}
			<input bind:value={q} oninput={() => (active = 0)} {onkeydown} placeholder="Find a page or create an empty one" {@attach focus} aria-label="Related page" />
		<ul>
			{#each options as p, i (p.id)}
				<li>
					<button type="button" class:active={i === active} onclick={() => choose(i)}>
						{p.title} <span class="muted">{p.domain}</span>
					</button>
				</li>
			{/each}
			{#if canCreate}
				<li>
					<button type="button" class:active={active === options.length} onclick={() => choose(options.length)}>
						Create empty page “{q.trim()}”
					</button>
				</li>
			{/if}
			{#if !total}<li class="muted none">Start typing a title</li>{/if}
		</ul>
		{#if error}<p class="error">{error}</p>{/if}
	</Popover>
	{/if}
</span>
{/if}

<style>
	.deps {
		display: inline-flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.35rem;
	}

	.label {
		display: inline-flex;
	}

	.more {
		border: none;
		padding: 0.1rem 0.4rem;
		font-size: 0.82rem;
		color: var(--muted);
		border-radius: 999px;
	}

	.more:hover,
	.more.on {
		color: var(--fg);
	}

	.rest li {
		display: flex;
		align-items: center;
		gap: 0.3rem;
		padding: 0.3rem 0.3rem 0.3rem 0.6rem;
		border-radius: 6px;
	}

	.rest li:hover {
		background: var(--soft);
	}

	.rest .x {
		flex: none;
		width: auto;
		padding: 0.15rem;
	}

	.rest a {
		flex: 1;
		min-width: 0;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		text-decoration: none;
	}

	.chip {
		display: inline-flex;
		align-items: center;
		gap: 0.15rem;
		background: var(--soft);
		border-radius: 999px;
		padding: 0.1rem 0.2rem 0.1rem 0.6rem;
		font-size: 0.85rem;
	}

	.chip a {
		max-width: 14rem;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		text-decoration: none;
	}

	.chip a:hover {
		text-decoration: underline;
		text-decoration-color: var(--accent);
	}

	.x {
		display: inline-flex;
		border: none;
		padding: 0.15rem;
		border-radius: 999px;
		color: var(--muted);
	}

	.add {
		display: inline-flex;
		align-items: center;
		gap: 0.2rem;
		padding: 0.2rem;
		border-radius: 999px;
		border-style: dashed;
		color: var(--muted);
	}

	.error {
		color: var(--accent);
		margin: 0.3rem 0 0;
		font-size: 0.85rem;
	}
</style>
