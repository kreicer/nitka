<script lang="ts">
	import Folder from 'phosphor-svelte/lib/FolderIcon';
	import Icon from './Icon.svelte';
	import Popover from './Popover.svelte';
	import { colorOf, wiki } from './wiki.svelte';
	import { focus } from './focus';

	let { value = $bindable(), domains }: { value: string; domains: string[] } = $props();

	let open = $state(false);
	let q = $state('');
	let active = $state(0);

	const sorted = $derived([...new Set(domains.filter(Boolean))].sort((a, b) => a.localeCompare(b)));
	const options = $derived(sorted.filter((d) => d.toLowerCase().includes(q.trim().toLowerCase())));
	const canCreate = $derived(q.trim() !== '' && !sorted.some((d) => d.toLowerCase() === q.trim().toLowerCase()));
	const total = $derived(options.length + (canCreate ? 1 : 0));

	function choose(i: number) {
		value = i < options.length ? options[i] : q.trim();
		open = false;
	}

	function show() {
		q = '';
		active = Math.max(0, sorted.indexOf(value));
		open = true;
	}

	function onkeydown(e: KeyboardEvent) {
		if (e.key === 'ArrowDown') active = Math.min(active + 1, total - 1);
		else if (e.key === 'ArrowUp') active = Math.max(active - 1, 0);
		else if (e.key === 'Enter' && total) choose(active);
		else return;
		e.preventDefault();
	}
</script>

<Popover bind:open>
	{#snippet trigger()}
		<button type="button" class="pill" class:empty={!value} onclick={show} title="Domain">
			{#if wiki.domains[value]?.icon}<Icon name={wiki.domains[value].icon} size="15px" color={colorOf(value)} />{:else}<Folder size={15} />{/if}
			{value || 'No domain'}
		</button>
	{/snippet}
	<input bind:value={q} oninput={() => (active = 0)} {onkeydown} placeholder="Find or create a domain" {@attach focus} aria-label="Domain" />
	<ul>
		{#each options as d, i (d)}
			<li>
				<button type="button" class:active={i === active} class:current={d === value} onclick={() => choose(i)}>{d}</button>
			</li>
		{/each}
		{#if canCreate}
			<li>
				<button type="button" class:active={active === options.length} onclick={() => choose(options.length)}>
					Create domain “{q.trim()}”
				</button>
			</li>
		{/if}
		{#if !total}<li class="muted none">No domains yet — type a name</li>{/if}
	</ul>
</Popover>
