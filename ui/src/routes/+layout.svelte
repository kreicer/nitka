<script lang="ts">
	import '#lib/app.css';
	import favicon from '#lib/assets/favicon.svg';
	import Corner from '#lib/Corner.svelte';
	import TwoFactorGate from '#lib/TwoFactorGate.svelte';
	import { loadSession, session } from '#lib/session.svelte.ts';
	import { loadPages } from '#lib/wiki.svelte.ts';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import type { LayoutProps } from './$types';

	let { children }: LayoutProps = $props();

	const publicPaths = ['/login', '/setup'];
	// One-time links open for anyone: a signed-in admin may be checking one.
	const linkPath = /^\/(invite|reset|setup)\//;
	// What a guest of a wiki open to everyone may see.
	const guestPath = /^\/($|p\/|d\/|map$)/;
	const guestCorner = /^\/($|p\/|d\/|map$|login$)/;
	$effect(() => {
		loadSession();
	});

	$effect(() => {
		if (!session.loaded) return;
		const path = page.url.pathname;
		if (session.needsSetup && path !== '/setup' && !path.startsWith('/setup/')) goto('/setup');
		else if (!session.needsSetup && !session.user && !publicPaths.includes(path) && !linkPath.test(path) && !(session.public && guestPath.test(path)))
			goto('/login');
		else if (session.user && publicPaths.includes(path)) goto('/', { replaceState: true });
	});

	// A member without two-factor sign-in, when the wiki requires it, sees only its setup.
	const gated = $derived(!!session.user && session.twoFactorDue);

	$effect(() => {
		page.url.pathname;
		session.changes;
		if ((session.user || session.public) && !gated) loadPages();
	});

	function onkeydown(e: KeyboardEvent) {
		if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k' && session.user) {
			e.preventDefault();
			session.searchOpen = !session.searchOpen;
		}
	}
</script>

<svelte:head>
	<link rel="icon" href={favicon} />
	<title>Nitka</title>
</svelte:head>

<svelte:window {onkeydown} />

{#if session.loaded}
	{#if gated}
		<main><TwoFactorGate /></main>
	{:else}
		{@const reading = !!session.user || (session.public && guestCorner.test(page.url.pathname))}
		{#if reading}
			<Corner />
		{/if}
		<main class:signed-in={reading}>
			{@render children()}
		</main>
	{/if}
{/if}

<style>
	main {
		padding: 2rem 1.25rem 4rem;
	}

	main.signed-in {
		padding-top: 3.6rem;
	}

	/* Wide enough for the corner block to sit beside the page column, not above it. */
	@media (min-width: 1320px) {
		main.signed-in {
			padding-top: 0.6rem;
		}
	}
</style>
