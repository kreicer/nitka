<script lang="ts" generics="T extends string">
	import type { Component } from 'svelte';

	let {
		options,
		value,
		label,
		onchange
	}: {
		options: { value: T; label: string; icon?: Component<{ size?: number }> }[];
		value: T;
		label: string;
		onchange: (v: T) => void;
	} = $props();
</script>

<div class="segmented" role="radiogroup" aria-label={label}>
	{#each options as o (o.value)}
		<button
			type="button"
			role="radio"
			aria-checked={value === o.value}
			class:on={value === o.value}
			class:icon={!!o.icon}
			title={o.icon ? o.label : undefined}
			aria-label={o.label}
			onclick={() => onchange(o.value)}
		>
			{#if o.icon}<o.icon size={16} />{:else}{o.label}{/if}
		</button>
	{/each}
</div>

<style>
	.segmented {
		display: inline-flex;
		align-self: flex-start;
		gap: 2px;
		padding: 2px;
		border: 1px solid var(--line);
		border-radius: var(--radius);
	}

	button {
		display: inline-flex;
		align-items: center;
		border: none;
		padding: 0.3rem 0.7rem;
		border-radius: calc(var(--radius) - 2px);
		font-size: 0.9rem;
		color: var(--muted);
		background: none;
	}

	button.icon {
		padding: 0.35rem 0.6rem;
	}

	button:hover {
		color: var(--fg);
	}

	button.on {
		background: var(--soft);
		color: var(--fg);
	}
</style>
