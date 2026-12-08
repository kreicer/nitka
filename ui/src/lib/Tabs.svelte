<script lang="ts">
	import { page } from '$app/state';
	import type { Snippet } from 'svelte';

	let { title, tabs, children }: { title: string; tabs: [href: string, label: string, accent?: boolean][]; children: Snippet } = $props();
</script>

<div class="tabbed">
	<h1>{title}</h1>
	<nav aria-label={title}>
		{#each tabs as [href, label, accent] (href)}
			<a {href} class:accent class:on={page.url.pathname === href} aria-current={page.url.pathname === href ? 'page' : undefined}>{label}</a>
		{/each}
	</nav>
	{@render children()}
</div>

<style>
	.tabbed {
		max-width: 720px;
		margin: 0 auto;
		padding-bottom: 4rem;
	}

	h1 {
		margin: 2rem 0 1rem;
	}

	nav {
		display: flex;
		gap: 1.2rem;
		margin-bottom: 1.6rem;
		border-bottom: 1px solid var(--line);
	}

	a {
		padding: 0.4rem 0 0.5rem;
		margin-bottom: -1px;
		border-bottom: 2px solid transparent;
		color: var(--muted);
		text-decoration: none;
	}

	a:hover {
		color: var(--fg);
	}

	a.on {
		color: var(--fg);
		border-bottom-color: var(--accent);
	}

	a.accent {
		color: var(--accent);
	}
</style>
