<script lang="ts">
	import Field from '#lib/map/Field.svelte';
	import PageOverlay from '#lib/map/PageOverlay.svelte';
	import { radial, type Link, type MapPage } from '#lib/map/layout.ts';
	import Icon from '#lib/Icon.svelte';
	import { colorOf, wiki } from '#lib/wiki.svelte.ts';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import Popover from '#lib/Popover.svelte';
	import CaretDown from 'phosphor-svelte/lib/CaretDownIcon';
	import Graph from 'phosphor-svelte/lib/GraphIcon';
	import DownloadSimple from 'phosphor-svelte/lib/DownloadSimpleIcon';

	// ?d= picks a domain ("-" for pages without one), ?p= the page in the
	// center; without d the map shows the whole wiki.
	const d = $derived(page.url.searchParams.get('d'));
	const domain = $derived(d === '-' ? '' : d);
	const center = $derived(page.url.searchParams.get('p') ?? undefined);
	const name = $derived(domain === null ? 'All domains' : domain || 'No domain');

	// Pages of other domains linked to this one, either way, come in as
	// foreign cards.
	const laid = $derived.by(() => {
		const byId = new Map(wiki.pages.map((p) => [p.id, p]));
		const mine = (p: { domain: string }) => domain === null || p.domain === domain;
		const card = (p: (typeof wiki.pages)[number]): MapPage => ({
			id: p.id,
			title: p.title,
			icon: p.icon,
			outdated: p.freshness === 'possibly_outdated',
			draft: p.draft,
			color: colorOf(p.domain),
			foreign: mine(p) ? undefined : p.domain || 'No domain'
		});
		const pages = wiki.pages.filter(mine).map(card);
		const seen = new Set(pages.map((p) => p.id));
		const links: Link[] = [];
		for (const p of wiki.pages) {
			for (const id of p.deps ?? []) {
				const dep = byId.get(id);
				if (!dep || (!mine(p) && !mine(dep))) continue;
				for (const x of [p, dep]) {
					if (seen.has(x.id)) continue;
					seen.add(x.id);
					pages.push(card(x));
				}
				links.push({ from: p.id, to: id });
			}
		}
		return radial(pages, links, center);
	});

	let pickOpen = $state(false);
	const domains = $derived(
		[...new Set(wiki.pages.map((p) => p.domain))].sort((a, b) => (a === '') !== (b === '') ? (a === '' ? 1 : -1) : a.localeCompare(b))
	);

	function show(x: string | null) {
		pickOpen = false;
		if (x !== domain) goto(x === null ? '/map' : `/map?d=${x ? encodeURIComponent(x) : '-'}`);
	}

	let saving = $state(false);

	async function saveImage() {
		saving = true;
		try {
			const { mapImage } = await import('#lib/map/image.ts');
			const a = document.createElement('a');
			a.href = URL.createObjectURL(await mapImage(laid));
			a.download = `${name} map.png`;
			a.click();
			setTimeout(() => URL.revokeObjectURL(a.href), 1000);
		} catch (e) {
			alert((e as Error).message);
		} finally {
			saving = false;
		}
	}

	function open(p: MapPage) {
		goto('', { shallow: true, state: { open: p.id } });
	}
</script>

{#snippet mark(x: string | null)}
	<span class="mark" style:color={x === null ? undefined : colorOf(x)}>
		{#if x !== null && wiki.domains[x]?.icon}<Icon name={wiki.domains[x].icon} size="1rem" />{:else}<Graph size={16} />{/if}
	</span>
{/snippet}

<svelte:head><title>{name} — map — Nitka</title></svelte:head>

<div class="map">
	{#if wiki.loaded}
		{#key `${d}|${center}`}<Field {laid} onopen={open} />{/key}
		{#if !laid.cards.length}<p class="empty muted">No pages here yet.</p>{/if}
	{/if}
	<div class="title">
		<Popover bind:open={pickOpen} width="16rem">
			{#snippet trigger()}
				<button class="pick" aria-expanded={pickOpen} onclick={() => (pickOpen = !pickOpen)}>
					{@render mark(domain)}
					{name}
					<span class="mark"><CaretDown size={12} /></span>
				</button>
			{/snippet}
			<ul>
				{#each [null, ...domains] as x (x ?? '*')}
					<li>
						<button class:current={x === domain} onclick={() => show(x)}>
							{@render mark(x)}
							{x === null ? 'All domains' : x || 'No domain'}
						</button>
					</li>
				{/each}
			</ul>
		</Popover>
		{#if laid.cards.length}
			<button class="save" title="Save the map as an image" aria-label="Save the map as an image" disabled={saving} onclick={saveImage}>
				<DownloadSimple size={16} />
			</button>
		{/if}
	</div>
</div>

{#if page.state.open}
	<PageOverlay id={page.state.open} onclose={() => history.back()} />
{/if}

<style>
	.map {
		position: fixed;
		inset: 0;
	}

	.title {
		position: absolute;
		top: 0.6rem;
		left: 50%;
		transform: translateX(-50%);
		display: flex;
		align-items: center;
		gap: 0.3rem;
	}

	.save {
		display: inline-flex;
		padding: 0.4rem;
		border: 1px solid transparent;
		border-radius: 8px;
		background: var(--soft);
		color: var(--muted);
	}

	.save:hover {
		color: var(--fg);
	}

	.pick {
		display: inline-flex;
		align-items: center;
		gap: 0.4rem;
		padding: 0.3rem 0.7rem;
		border: 1px solid transparent;
		border-radius: 8px;
		background: var(--soft);
		color: var(--fg);
		font-size: 0.9rem;
	}

	.title li button {
		display: flex;
		align-items: center;
		gap: 0.45rem;
	}

	.mark {
		display: inline-flex;
		color: var(--muted);
	}

	.empty {
		position: absolute;
		top: 45%;
		width: 100%;
		text-align: center;
	}
</style>
