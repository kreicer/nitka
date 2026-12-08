<script lang="ts">
	import { goto } from '$app/navigation';
	import { get, type SearchHit } from './api';
	import Icon from './Icon.svelte';
	import { session } from './session.svelte';
	import { colorOf } from './wiki.svelte';
	import MagnifyingGlass from 'phosphor-svelte/lib/MagnifyingGlassIcon';

	let { domains }: { domains: string[] } = $props();

	let q = $state('');
	let domain = $state('');
	let hits = $state<SearchHit[]>([]);
	let active = $state(0);
	let input: HTMLInputElement | undefined = $state();
	let root: HTMLElement | undefined = $state();
	let seq = 0;

	$effect(() => {
		input?.focus();
	});

	$effect(() => {
		const query = q.trim();
		const d = domain;
		const my = ++seq;
		if (!query) {
			hits = [];
			return;
		}
		const t = setTimeout(async () => {
			const params = new URLSearchParams({ q: query, domain: d });
			const res = await get<{ hits: SearchHit[] }>('/search?' + params).catch(() => ({ hits: [] }));
			if (my === seq) {
				hits = res.hits;
				active = 0;
			}
		}, 120);
		return () => clearTimeout(t);
	});

	function close() {
		session.searchOpen = false;
	}

	function onpointerdown(e: PointerEvent) {
		if (root && !root.contains(e.target as Node)) close();
	}

	function open(hit: SearchHit) {
		close();
		goto('/p/' + hit.id);
	}

	function onkeydown(e: KeyboardEvent) {
		if (e.key === 'Escape') close();
		else if (e.key === 'ArrowDown') {
			active = Math.min(active + 1, hits.length - 1);
			e.preventDefault();
		} else if (e.key === 'ArrowUp') {
			active = Math.max(active - 1, 0);
			e.preventDefault();
		} else if (e.key === 'Enter' && hits[active]) open(hits[active]);
	}

	// The server marks matches with \x02 ... \x03 in plain text.
	function parts(snippet: string) {
		return snippet.split(/(\x02[^\x03]*\x03)/).map((s) =>
			s.startsWith('\x02') ? { text: s.slice(1, -1), hit: true } : { text: s, hit: false }
		);
	}
</script>


<svelte:window {onpointerdown} />

<div class="search" bind:this={root} role="search">
	<div class="row">
		<MagnifyingGlass size={18} />
		<input bind:this={input} bind:value={q} {onkeydown} placeholder="Search the wiki" aria-label="Search" />
		{#if domains.length > 1}
			<select bind:value={domain} aria-label="Domain">
				<option value="">all domains</option>
				{#each domains as d (d)}
					<option value={d}>{d || 'no domain'}</option>
				{/each}
			</select>
		{/if}
	</div>
	{#if hits.length}
		<ul class="results">
			{#each hits as hit, i (hit.id)}
				<li>
					<button class:active={i === active} onmouseenter={() => (active = i)} onclick={() => open(hit)}>
						<span class="title">
							{#if hit.icon}<Icon name={hit.icon} color={colorOf(hit.domain)} /> {/if}{hit.title}
							{#if hit.freshness === 'possibly_outdated'}<span class="badge warn">may be outdated</span>{/if}
							{#if hit.draft}<span class="badge draft">draft</span>{:else if hit.is_stub}<span class="badge">empty</span>{/if}
						</span>
						<span class="domain muted">{hit.domain}</span>
						{#if hit.snippet}
							<span class="snippet muted">
								{#each parts(hit.snippet) as p, j (j)}{#if p.hit}<mark>{p.text}</mark>{:else}{p.text}{/if}{/each}
							</span>
						{/if}
					</button>
				</li>
			{/each}
		</ul>
	{:else if q.trim()}
		<p class="results empty muted">Nothing found</p>
	{/if}
</div>

<style>
	.search {
		position: relative;
	}

	.row {
		display: flex;
		align-items: center;
		gap: 0.4rem;
		box-sizing: border-box;
		height: calc(18px + 0.8rem);
		width: min(26rem, calc(100vw - 16rem));
		padding: 0 0.3rem 0 calc(0.4rem - 1px);
		border: 1px solid transparent;
		border-radius: var(--radius);
		background: var(--soft);
		color: var(--fg);
		animation: grow 0.15s ease-out;
	}

	@keyframes grow {
		from {
			width: 2.2rem;
		}
	}

	input {
		flex: 1;
		min-width: 0;
		border: none;
		padding: 0;
		background: none;
	}

	input:focus {
		outline: none;
	}

	select {
		border: none;
		padding: 0 1.4rem 0 0.2rem;
		font-size: 0.85rem;
		color: var(--muted);
		max-width: 8rem;
	}

	.results {
		position: absolute;
		top: calc(100% + 4px);
		left: 0;
		width: min(34rem, calc(100vw - 1.5rem));
		margin: 0;
		background: var(--bg);
		border: 1px solid var(--line);
		border-radius: 10px;
		box-shadow: 0 12px 36px rgb(0 0 0 / 0.18);
	}

	ul {
		list-style: none;
		padding: 0.35rem;
		max-height: 60vh;
		overflow-y: auto;
	}

	li button {
		display: grid;
		grid-template-columns: 1fr auto;
		gap: 0 1rem;
		width: 100%;
		text-align: left;
		border: none;
		padding: 0.5rem 0.7rem;
	}

	li button.active {
		background: var(--soft);
	}

	.title {
		font-weight: 550;
		display: flex;
		gap: 0.4rem;
		align-items: center;
	}

	.domain {
		font-size: 0.85rem;
	}

	.snippet {
		grid-column: 1 / -1;
		font-size: 0.88rem;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	mark {
		background: none;
		color: var(--accent);
		font-weight: 600;
	}

	.empty {
		padding: 1rem;
	}
</style>
