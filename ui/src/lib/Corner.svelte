<script lang="ts">
	import { canEdit, post, type PageRef } from './api';
	import Icon from './Icon.svelte';
	import Popover from './Popover.svelte';
	import QuickCreate from './QuickCreate.svelte';
	import Search from './Search.svelte';
	import { session } from './session.svelte';
	import { colorOf, wiki } from './wiki.svelte';
	import ArrowsInLineVertical from 'phosphor-svelte/lib/ArrowsInLineVerticalIcon';
	import ArrowsOutLineVertical from 'phosphor-svelte/lib/ArrowsOutLineVerticalIcon';
	import CaretRight from 'phosphor-svelte/lib/CaretRightIcon';
	import House from 'phosphor-svelte/lib/HouseIcon';
	import Graph from 'phosphor-svelte/lib/GraphIcon';
	import File from 'phosphor-svelte/lib/FileIcon';
	import MagnifyingGlass from 'phosphor-svelte/lib/MagnifyingGlassIcon';
	import Plus from 'phosphor-svelte/lib/PlusIcon';
	import { afterNavigate, goto } from '$app/navigation';
	import { page } from '$app/state';
	import { fly } from 'svelte/transition';

	let menuOpen = $state(false);
	let expanded = $state<Record<string, boolean>>({});
	let corner = $state<HTMLElement>();
	let panel = $state<HTMLElement>();
	let handle = $state<HTMLElement>();
	let pinned = $state(false);
	let closeTimer: ReturnType<typeof setTimeout> | undefined;

	// null for a guest of a wiki open to everyone.
	const user = $derived(session.user);
	const outdated = $derived(canEdit(user) ? wiki.pages.filter((p) => p.freshness === 'possibly_outdated') : []);
	const domains = $derived([...new Set(wiki.pages.map((p) => p.domain))].sort());
	const byDomain = $derived.by(() => {
		const groups = new Map<string, PageRef[]>();
		for (const p of wiki.pages) {
			if (!groups.has(p.domain)) groups.set(p.domain, []);
			groups.get(p.domain)!.push(p);
		}
		for (const list of groups.values()) list.sort((a, b) => a.title.localeCompare(b.title));
		return [...groups.entries()].sort(([a], [b]) => (a === '') !== (b === '') ? (a === '' ? 1 : -1) : a.localeCompare(b));
	});
	const current = $derived(page.url.pathname.match(/^\/p\/([^/]+)/)?.[1]);
	const currentDomain = $derived(wiki.pages.find((p) => p.id === current)?.domain);

	const isOpen = (d: string) => expanded[d] ?? (wiki.pages.length <= 40 || d === currentDomain);

	const domainHref = (d: string) => '/d/' + (d ? encodeURIComponent(d) : '-');

	function setAll(open: boolean) {
		expanded = Object.fromEntries(byDomain.map(([d]) => [d, open]));
	}

	afterNavigate(() => {
		if (window.innerWidth < 1280) close();
	});

	function onpointerdown(e: PointerEvent) {
		const t = e.target as Node;
		if (session.panelOpen && !panel?.contains(t) && !corner?.contains(t) && !handle?.contains(t)) close();
	}

	function onkeydown(e: KeyboardEvent) {
		if (e.key === 'Escape' && session.panelOpen && !document.querySelector('.popover .panel, .backdrop')) {
			close();
		}
	}

	function close() {
		clearTimeout(closeTimer);
		session.panelOpen = false;
		pinned = false;
	}

	function hoverIn(e: PointerEvent) {
		if (e.pointerType !== 'mouse') return;
		clearTimeout(closeTimer);
		session.panelOpen = true;
	}

	function hoverOut(e: PointerEvent) {
		if (e.pointerType !== 'mouse' || pinned) return;
		clearTimeout(closeTimer);
		closeTimer = setTimeout(close, 300);
	}

	function togglePin() {
		clearTimeout(closeTimer);
		if (pinned) close();
		else {
			session.panelOpen = true;
			pinned = true;
		}
	}

	async function logout() {
		menuOpen = false;
		await post('/auth/logout');
		session.user = null;
		goto('/login');
	}
	const isMac = typeof navigator !== 'undefined' && /Mac/.test(navigator.platform);
</script>

<svelte:window {onpointerdown} {onkeydown} />

<div class="corner" bind:this={corner}>
	<span class="brand">
	<a class="logo" href="/" title="Home" aria-label="Home">
		<svg viewBox="0 0 24 24" width="24" height="24" aria-hidden="true">
			<rect x="4" y="2" width="12" height="2.5" rx="1" />
			<rect x="4" y="17.5" width="12" height="2.5" rx="1" />
			<path d="M6.5 4.5v13M13.5 4.5v13" />
			<path class="wound" d="M6.5 7.5h7M6.5 10h7M6.5 12.5h7M6.5 15h7" />
			<path d="M13.5 15c5 0 4.5 8.25 10.5 8.25" />
		</svg>
	</a>
	{#if user}
		<Popover bind:open={menuOpen} width="12rem">
			{#snippet trigger()}
				<button class="me" class:on={menuOpen} onclick={() => (menuOpen = !menuOpen)} title={user.login}>{user.login}</button>
			{/snippet}
			<ul>
				<li><button onclick={() => ((menuOpen = false), goto('/settings/account'))}>Settings</button></li>
				{#if user.role === 'admin'}<li><button onclick={() => ((menuOpen = false), goto('/manage/users'))}>Manage</button></li>{/if}
				<li><button onclick={logout}>Log out</button></li>
			</ul>
		</Popover>
	{:else if page.url.pathname !== '/login'}
		<a class="me" href="/login">Sign in</a>
	{/if}
	</span>
	{#if canEdit(user)}
		<span class="slot">
			<button class="tool" title="New page" aria-label="New page" onclick={() => ((session.searchOpen = false), (session.newPageOpen = true))}>
				<Plus size={18} />
			</button>
			{#if session.newPageOpen}
				<div class="field">
					<Plus size={18} />
					<QuickCreate domain={currentDomain ?? ''} {domains} onclose={() => (session.newPageOpen = false)} />
				</div>
			{/if}
		</span>
	{/if}
	{#if session.searchOpen}
		<Search {domains} />
	{:else}
		<button class="tool" title="Search ({isMac ? '⌘' : 'Ctrl'} K)" aria-label="Search" onclick={() => ((session.newPageOpen = false), (session.searchOpen = true))}>
			<MagnifyingGlass size={18} />
		</button>
	{/if}
</div>

<button
	class="handle"
	class:alert={outdated.length > 0}
	class:open={session.panelOpen}
	class:pinned
	bind:this={handle}
	title={(pinned ? 'Hide pages and domains' : 'Pages and domains') + (outdated.length ? ' · some pages may be outdated' : '')}
	aria-label="Pages and domains"
	aria-expanded={session.panelOpen}
	onpointerenter={hoverIn}
	onpointerleave={hoverOut}
	onclick={togglePin}
>
	<span class="grip"></span>
</button>

{#if session.panelOpen}
	<aside class="side" bind:this={panel} onpointerenter={hoverIn} onpointerleave={hoverOut} transition:fly={{ x: -320, duration: 160 }} aria-label="Pages and domains">
		<nav class="top">
			<a class="home" href="/" class:current={page.url.pathname === '/'}><House size={16} /> Home</a>
			<a class="home" href="/map" class:current={page.url.pathname === '/map' && !page.url.searchParams.has('d')}><Graph size={16} /> Map</a>
		</nav>

		{#if outdated.length}
			<section class="outdated">
				<header>
					<h2>May be outdated <span class="muted">{outdated.length}</span></h2>
				</header>
				<ul>
					{#each outdated as p (p.id)}
						<li>{@render item(p)}</li>
					{/each}
				</ul>
			</section>
		{/if}

		<section>
			<header class="domains-head">
				<h2>Domains</h2>
				<span class="head-tools">
					<button title="Collapse all" aria-label="Collapse all" onclick={() => setAll(false)}><ArrowsInLineVertical size={15} /></button>
					<button title="Expand all" aria-label="Expand all" onclick={() => setAll(true)}><ArrowsOutLineVertical size={15} /></button>
				</span>
			</header>
			{#each byDomain as [d, list] (d)}
				<div class="domain">
					<div class="domain-head" class:open={isOpen(d)} class:current={page.url.pathname === domainHref(d)}>
						<button class="caret" aria-label={isOpen(d) ? 'Collapse' : 'Expand'} aria-expanded={isOpen(d)} onclick={() => (expanded[d] = !isOpen(d))}>
							<CaretRight size={12} weight="bold" />
						</button>
						{#if wiki.domains[d]?.icon}<span class="dicon" style:color={colorOf(d)}><Icon name={wiki.domains[d].icon} size="0.95rem" /></span>{/if}
						<a class="dname" href={domainHref(d)}><span class="dtitle">{d || 'No domain'}</span></a>
						<a class="count" href="/map?d={d ? encodeURIComponent(d) : '-'}" title="Map of the domain">{list.length}</a>
					</div>
					{#if isOpen(d)}
						<ul>
							{#each list as p (p.id)}
								<li>{@render item(p)}</li>
							{/each}
						</ul>
					{/if}
				</div>
			{:else}
				<p class="muted none">{wiki.loaded ? 'No pages yet' : 'Loading…'}</p>
			{/each}
		</section>
	</aside>
{/if}

{#snippet item(p: PageRef)}
	<a href="/p/{p.id}" class:current={p.id === current} class:stub={p.is_stub}>
		<span class="picon" style:color={colorOf(p.domain)}>{#if p.icon}<Icon name={p.icon} size="1rem" />{:else}<File size={15} />{/if}</span>
		<span class="ptitle">{p.title}</span>
		{#if p.draft}<span class="badge draft">draft</span>{:else if p.is_stub}<span class="badge">empty</span>{/if}
		{#if p.freshness === 'possibly_outdated'}<span class="warn-dot" title="May be outdated"></span>{/if}
	</a>
{/snippet}

<style>
	.corner {
		position: fixed;
		z-index: 12;
		top: 0.6rem;
		left: 0.6rem;
		display: flex;
		align-items: center;
		gap: 0.15rem;
		padding: 0.2rem;
		background: color-mix(in srgb, var(--bg) 88%, transparent);
		backdrop-filter: blur(8px);
		border-radius: 10px;
	}

	.tool {
		position: relative;
		display: inline-flex;
		align-items: center;
		border: none;
		padding: 0.4rem;
		color: var(--muted);
	}

	.tool:hover {
		color: var(--fg);
		background: var(--soft);
	}

	.slot {
		position: relative;
		display: inline-flex;
	}

	.field {
		position: absolute;
		z-index: 1;
		top: 0;
		left: 0;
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

	.field :global(input) {
		color: var(--fg);
	}

	@keyframes grow {
		from {
			width: 2.2rem;
		}
	}

	.brand {
		display: inline-flex;
		align-items: flex-end;
		margin: 0 0.3rem 0 0.25rem;
	}

	.logo {
		display: inline-flex;
		color: var(--fg);
	}

	.logo svg {
		fill: none;
		stroke: currentColor;
		stroke-width: 1.5;
		stroke-linecap: round;
		overflow: visible;
	}

	.logo .wound {
		stroke-width: 1;
		opacity: 0.5;
	}

	.me {
		display: inline-flex;
		align-items: center;
		box-sizing: border-box;
		height: 24px;
		max-width: 12rem;
		padding: 0 0.5rem 1px 0.2rem;
		border: none;
		border-bottom: 1.5px solid currentColor;
		border-radius: 0;
		background: none;
		color: var(--fg);
		font-size: 0.9rem;
		text-decoration: none;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.handle {
		position: fixed;
		z-index: 12;
		top: 50%;
		left: 0;
		transform: translateY(-50%);
		display: flex;
		width: 14px;
		height: 33vh;
		padding: 0 0 0 4px;
		border: none;
		border-radius: 0;
		background: none;
		transition: left 0.16s;
	}

	.handle.open {
		left: 300px;
		padding-left: 3px;
	}

	.grip {
		width: 4px;
		border-radius: 2px;
		background: var(--line);
		transition: background 0.12s;
	}

	.handle:hover .grip,
	.handle.pinned .grip {
		background: var(--muted);
	}

	.handle.alert .grip {
		background: var(--c-orange);
	}


	.side {
		position: fixed;
		z-index: 11;
		top: 0;
		left: 0;
		bottom: 0;
		width: 300px;
		overflow: auto;
		padding: 3.6rem 0.6rem 2rem;
		background: var(--bg);
		border-right: 1px solid var(--line);
		box-shadow: 8px 0 30px rgb(0 0 0 / 0.12);
		font-size: 0.92rem;
	}

	h2 {
		font-size: 0.75rem;
		text-transform: uppercase;
		letter-spacing: 0.06em;
		color: var(--muted);
		font-weight: 600;
		margin: 0.4rem 0.4rem 0.4rem;
	}

	.domains-head {
		display: flex;
		align-items: center;
		justify-content: space-between;
	}

	.head-tools button {
		display: inline-flex;
		border: none;
		padding: 0.25rem;
		color: var(--muted);
	}

	.head-tools button:hover {
		color: var(--fg);
	}

	section + section {
		margin-top: 1.2rem;
	}

	.outdated {
		background: var(--warn-bg);
		border: 1px solid var(--warn-line);
		border-radius: var(--radius);
		padding: 0.2rem 0.2rem 0.4rem;
	}

	.outdated header {
		display: flex;
		align-items: center;
		justify-content: space-between;
		padding-right: 0.4rem;
	}

	.outdated h2 {
		color: var(--fg);
	}

	ul {
		list-style: none;
		margin: 0;
		padding: 0;
	}

	.domain ul {
		margin-left: 0.9rem;
	}

	.domain-head {
		display: flex;
		align-items: center;
		gap: 0.1rem;
		border-radius: 6px;
		font-weight: 600;
	}

	.domain-head:hover,
	.domain-head.current {
		background: var(--soft);
	}

	.dicon {
		display: inline-flex;
		margin-left: 0.15rem;
	}

	.caret {
		display: inline-flex;
		border: none;
		padding: 0.35rem;
	}

	.home {
		border-radius: 6px;
		padding: 0.25rem 0.4rem;
		text-decoration: none;
	}

	.home:hover,
	.home.current {
		background: var(--soft);
	}

	.home {
		display: flex;
		align-items: center;
		gap: 0.45rem;
		font-weight: 600;
	}

	.top {
		display: flex;
		flex-direction: column;
		margin-bottom: 1rem;
	}

	.domain-head :global(svg) {
		transition: transform 0.12s;
		color: var(--muted);
	}

	.domain-head.open :global(svg) {
		transform: rotate(90deg);
	}

	.dname {
		flex: 1;
		min-width: 0;
		display: flex;
		align-items: center;
		gap: 0.45rem;
		padding: 0.25rem 0.4rem;
		text-decoration: none;
	}

	.dtitle {
		flex: 1;
		min-width: 0;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.count {
		flex: none;
		min-width: 1.2em;
		padding: 0.25rem 0.4rem;
		border-radius: 6px;
		text-align: right;
		text-decoration: none;
		color: var(--muted);
		font-weight: 400;
		font-size: 0.8rem;
		font-variant-numeric: tabular-nums;
	}

	.count:hover {
		color: var(--fg);
		background: var(--line);
	}

	li .badge {
		flex: none;
	}

	li a {
		display: flex;
		align-items: center;
		gap: 0.45rem;
		padding: 0.25rem 0.4rem;
		border-radius: 6px;
		text-decoration: none;
	}

	li a:hover {
		background: var(--soft);
	}

	li a.current {
		background: var(--soft);
		font-weight: 600;
	}

	li a.stub .ptitle {
		color: var(--muted);
	}

	.picon {
		display: inline-flex;
		color: var(--muted);
	}

	.ptitle {
		flex: 1;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.warn-dot {
		flex: none;
		width: 0.45rem;
		height: 0.45rem;
		border-radius: 50%;
		background: var(--warn-line);
	}

	.none {
		padding: 0.25rem 0.4rem;
		margin: 0;
	}
</style>
