<script lang="ts">
	import { canEdit, type PageRef } from '#lib/api.ts';
	import Icon from '#lib/Icon.svelte';
	import { session } from '#lib/session.svelte.ts';
	import { colorOf, wiki } from '#lib/wiki.svelte.ts';

	const pages = $derived(wiki.loaded ? wiki.pages : null);
	const outdated = $derived(
		canEdit(session.user) ? (pages ?? []).filter((p) => p.freshness === 'possibly_outdated') : []
	);
	const byDomain = $derived.by(() => {
		const groups = new Map<string, PageRef[]>();
		for (const p of pages ?? []) {
			if (!groups.has(p.domain)) groups.set(p.domain, []);
			groups.get(p.domain)!.push(p);
		}
		for (const list of groups.values()) list.sort((a, b) => a.title.localeCompare(b.title));
		return [...groups.entries()].sort(([a], [b]) => a.localeCompare(b));
	});
</script>

<div class="home">
	{#if pages === null}
		<p class="muted">Loading…</p>
	{:else if pages.length === 0}
		<h1>Nothing here yet</h1>
		<p class="muted">No pages yet.</p>
		{#if canEdit(session.user)}
			<button class="primary" onclick={() => (session.newPageOpen = true)}>Create the first page</button>
		{/if}
	{:else}
		{#if outdated.length}
			<section class="outdated">
				<h2>May be outdated <span class="muted">{outdated.length}</span></h2>
				<ul>
					{#each outdated as p (p.id)}
						<li><a href="/p/{p.id}">{#if p.icon}<Icon name={p.icon} color={colorOf(p.domain)} /> {/if}{p.title}</a> <span class="muted">{p.domain}</span></li>
					{/each}
				</ul>
			</section>
		{/if}
		{#each byDomain as [domain, list] (domain)}
			<section>
				<h2>{domain || 'No domain'}</h2>
				<ul>
					{#each list as p (p.id)}
						<li>
							<a href="/p/{p.id}">{#if p.icon}<Icon name={p.icon} color={colorOf(p.domain)} /> {/if}{p.title}</a>
							{#if p.draft}<span class="badge draft">draft</span>{:else if p.is_stub}<span class="badge">empty</span>{/if}
							{#if p.freshness === 'possibly_outdated'}<span class="badge warn">outdated?</span>{/if}
						</li>
					{/each}
				</ul>
			</section>
		{/each}
	{/if}
</div>

<style>
	.home {
		max-width: 720px;
		margin: 0 auto;
	}

	h2 {
		font-size: 0.85rem;
		text-transform: uppercase;
		letter-spacing: 0.06em;
		color: var(--muted);
		font-weight: 600;
		margin: 2rem 0 0.5rem;
	}

	ul {
		list-style: none;
		padding: 0;
		margin: 0;
	}

	li {
		padding: 0.25rem 0;
		display: flex;
		gap: 0.5rem;
		align-items: center;
	}

	li a {
		display: inline-flex;
		align-items: center;
		gap: 0.4rem;
	}

	.outdated {
		background: var(--warn-bg);
		border: 1px solid var(--warn-line);
		border-radius: var(--radius);
		padding: 0.25rem 1rem 0.75rem;
	}

	.outdated h2 {
		color: var(--fg);
		margin-top: 0.75rem;
	}
</style>
