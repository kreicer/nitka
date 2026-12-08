<script lang="ts">
	import { page } from '$app/state';
	import { canEdit, post, type DomainStyle } from '#lib/api.ts';
	import Icon from '#lib/Icon.svelte';
	import IconPicker from '#lib/IconPicker.svelte';
	import { session } from '#lib/session.svelte.ts';
	import QuickCreate from '#lib/QuickCreate.svelte';
	import { colorName, colorOf, loadPages, wiki } from '#lib/wiki.svelte.ts';
	import { goto } from '$app/navigation';
	import { slide } from 'svelte/transition';
	import File from 'phosphor-svelte/lib/FileIcon';
	import Folder from 'phosphor-svelte/lib/FolderIcon';
	import Graph from 'phosphor-svelte/lib/GraphIcon';
	import Plus from 'phosphor-svelte/lib/PlusIcon';
	import Prohibit from 'phosphor-svelte/lib/ProhibitIcon';

	// "-" stands for pages without a domain.
	const domain = $derived(page.params.name === '-' ? '' : (page.params.name ?? ''));
	const list = $derived(
		wiki.pages.filter((p) => p.domain === domain).sort((a, b) => a.title.localeCompare(b.title))
	);
	const style = $derived(wiki.domains[domain] ?? { icon: '', color: '' });
	const editable = $derived(canEdit(session.user));
	const styled = $derived(editable && domain !== '');
	let error = $state('');
	let colorOpen = $state(false);
	let colorLine: HTMLElement | undefined = $state();
	let nameEl: HTMLElement | undefined = $state();
	let creating = $state(false);

	async function setStyle(patch: Partial<DomainStyle>) {
		const old = wiki.domains[domain];
		const next = { ...style, ...patch };
		wiki.domains[domain] = next;
		error = '';
		try {
			await post('/domains', { name: domain, ...next });
		} catch (e) {
			if (old) wiki.domains[domain] = old;
			else delete wiki.domains[domain];
			error = (e as Error).message;
		}
	}

	function pickColor(c: string) {
		colorOpen = false;
		if (c !== colorName(domain) && !(c === 'none' && !colorName(domain))) setStyle({ color: c });
	}

	async function rename() {
		const name = nameEl?.textContent?.trim() ?? '';
		if (!name || name === domain) {
			if (nameEl) nameEl.textContent = domain;
			return;
		}
		error = '';
		try {
			await post('/domains/rename', { from: domain, to: name });
			await loadPages();
			goto('/d/' + encodeURIComponent(name), { replaceState: true });
		} catch (e) {
			if (nameEl) nameEl.textContent = domain;
			error = (e as Error).message;
		}
	}

	function onnamekey(e: KeyboardEvent) {
		if (e.key === 'Enter') {
			e.preventDefault();
			nameEl?.blur();
		} else if (e.key === 'Escape' && nameEl) {
			nameEl.textContent = domain;
			nameEl.blur();
		}
	}

	function onpointerdown(e: PointerEvent) {
		if (colorOpen && colorLine && !colorLine.contains(e.target as Node)) colorOpen = false;
	}
</script>

<svelte:window {onpointerdown} onkeydown={(e) => e.key === 'Escape' && (colorOpen = false)} />

<svelte:head><title>{domain || 'No domain'} — Nitka</title></svelte:head>

<div class="domain-page">
	<header>
		{#if styled}
			<IconPicker bind:value={() => style.icon, (icon) => setStyle({ icon })}>
				{#snippet button(show)}
					<button class="dicon" class:empty={!style.icon} style:color={colorOf(domain)} title={style.icon ? 'Change icon' : 'Add icon'} onclick={show}>
						{#if style.icon}<Icon name={style.icon} size="1.8rem" />{:else}<Folder size={22} />{/if}
					</button>
				{/snippet}
			</IconPicker>
		{:else}
			<span class="dicon" style:color={colorOf(domain)}>
				{#if style.icon}<Icon name={style.icon} size="1.8rem" />{:else}<Folder size={22} />{/if}
			</span>
		{/if}
		{#if styled}
			{#key domain}
				<h1 bind:this={nameEl} contenteditable="plaintext-only" spellcheck="false" onkeydown={onnamekey} onblur={rename} title="Rename the domain">{domain}</h1>
			{/key}
			<span class="colorline" bind:this={colorLine} role="radiogroup" aria-label="Icon color">
				<button class="swatch current" class:none={!colorName(domain)} style:background={colorOf(domain)} aria-expanded={colorOpen} title="Icon color for every page in the domain" onclick={() => (colorOpen = !colorOpen)}></button>
				{#if colorOpen}
					<span class="rest" transition:slide={{ axis: 'x', duration: 160 }}>
						{#each wiki.colors as c (c)}
							<button class="swatch" class:on={colorName(domain) === c} role="radio" aria-checked={colorName(domain) === c} title={c} style:background="var(--c-{c})" onclick={() => pickColor(c)}></button>
						{/each}
						<button class="swatch none" class:on={!colorName(domain)} role="radio" aria-checked={!colorName(domain)} title="No color" onclick={() => pickColor('none')}>
							<Prohibit size={12} />
						</button>
					</span>
				{/if}
			</span>
		{:else}
			<h1>{domain || 'No domain'}</h1>
		{/if}
		{#if list.length}
			<a class="tomap" href="/map?d={domain ? encodeURIComponent(domain) : '-'}" title="Map of the domain"><Graph size={18} /> Map</a>
		{/if}
	</header>

	{#if error}<p class="error">{error}</p>{/if}

	<ul>
		{#if editable}
			<li>
				{#if creating}
					<div class="row creating">
						<span class="picon"><Plus size={16} /></span>
						<QuickCreate {domain} onclose={() => (creating = false)} />
					</div>
				{:else}
					<button class="row add" onclick={() => (creating = true)}>
						<span class="picon"><Plus size={16} /></span>
						New page
					</button>
				{/if}
			</li>
		{/if}
		{#each list as p (p.id)}
			<li>
				<a class="row" href="/p/{p.id}">
					<span class="picon" style:color={colorOf(domain)}>{#if p.icon}<Icon name={p.icon} size="1.1rem" />{:else}<File size={16} />{/if}</span>
					<span class="ptitle">{p.title}</span>
					{#if p.draft}<span class="badge draft">draft</span>{:else if p.is_stub}<span class="badge">empty</span>{/if}
					{#if p.freshness === 'possibly_outdated'}<span class="badge warn">may be outdated</span>{/if}
				</a>
			</li>
		{/each}
	</ul>
	{#if wiki.loaded && !list.length && !editable}
		<p class="muted">No pages in this domain.</p>
	{/if}
</div>

<style>
	.domain-page {
		max-width: 720px;
		margin: 0 auto;
	}

	header {
		display: flex;
		align-items: center;
		gap: 0.6rem;
		margin: 2rem 0 1.2rem;
	}

	h1 {
		margin: 0;
	}

	.dicon {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		width: 2.6rem;
		height: 2.6rem;
		border-radius: var(--radius);
		border: 1px solid transparent;
		padding: 0;
		color: var(--muted);
	}

	button.dicon:hover {
		background: var(--soft);
	}

	.dicon.empty {
		border: 1px dashed var(--line);
	}

	.colorline {
		display: inline-flex;
		align-items: center;
		margin-left: 0.3rem;
	}

	.rest {
		display: inline-flex;
		align-items: center;
		gap: 0.3rem;
		padding-left: 0.3rem;
		white-space: nowrap;
	}

	.swatch {
		flex: none;
		box-sizing: border-box;
		width: 1rem;
		height: 1rem;
		min-width: 0;
		padding: 0;
		border: none;
		border-radius: 50%;
		display: inline-flex;
		align-items: center;
		justify-content: center;
	}

	.swatch.on {
		outline: 2px solid var(--fg);
		outline-offset: 2px;
	}

	.swatch.none {
		background: none;
		border: 1px dashed var(--muted);
		color: var(--muted);
	}

	h1[contenteditable] {
		outline: none;
		border-radius: 6px;
		padding: 0 0.2rem;
		margin-left: -0.2rem;
	}

	h1[contenteditable]:hover,
	h1[contenteditable]:focus {
		background: var(--soft);
	}

	.tomap {
		display: inline-flex;
		align-items: center;
		gap: 0.35rem;
		margin-left: auto;
		padding: 0.3rem 0.6rem;
		border-radius: 6px;
		color: var(--muted);
		text-decoration: none;
	}

	.tomap:hover {
		color: var(--fg);
		background: var(--soft);
	}

	.creating {
		color: var(--muted);
	}

	.error {
		color: var(--accent);
	}

	ul {
		list-style: none;
		padding: 0;
		margin: 0;
	}

	li {
		border-bottom: 1px solid var(--line);
	}

	.row {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		width: 100%;
		padding: 0.6rem 0.2rem;
		text-decoration: none;
		text-align: left;
		border: none;
		border-radius: 0;
		font: inherit;
	}

	.row:hover .ptitle,
	.add:hover {
		color: var(--accent);
	}

	.add {
		color: var(--muted);
	}

	.ptitle {
		flex: 1;
	}

	.picon {
		display: inline-flex;
		color: var(--muted);
	}
</style>
