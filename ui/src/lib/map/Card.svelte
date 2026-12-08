<script lang="ts">
	import Icon from '../Icon.svelte';
	import type { MapPage } from './layout';
	import File from 'phosphor-svelte/lib/FileIcon';

	let { page }: { page: MapPage } = $props();
</script>

<span class="card" class:foreign={!!page.foreign} class:draft={page.draft} title={page.draft ? 'Draft: not published yet' : undefined} style:--c={page.color ?? 'var(--muted)'}>
	<span class="icon">{#if page.icon}<Icon name={page.icon} size="1rem" />{:else}<File size={15} />{/if}</span>
	<span class="title">{page.title}</span>
	{#if page.foreign}<span class="badge">{page.foreign}</span>{/if}
	{#if page.outdated}<span class="warn" title="May be outdated"></span>{/if}
</span>

<style>
	.card {
		box-sizing: border-box;
		display: flex;
		align-items: center;
		gap: 0.45rem;
		width: 100%;
		height: 100%;
		padding: 0 0.6rem;
		border: 1px solid color-mix(in srgb, var(--c) 60%, var(--bg));
		border-radius: 8px;
		background: color-mix(in srgb, var(--c) 12%, var(--bg));
		color: var(--fg);
		font-size: 0.85rem;
		text-align: left;
	}

	.card.foreign {
		border-style: dashed;
	}

	.icon {
		display: inline-flex;
		flex: none;
		color: var(--c);
	}

	.title {
		flex: 1;
		min-width: 0;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.card.draft {
		border-style: dashed;
	}

	.badge {
		flex: none;
	}

	.warn {
		flex: none;
		width: 0.5rem;
		height: 0.5rem;
		border-radius: 50%;
		background: var(--c-orange);
	}
</style>
