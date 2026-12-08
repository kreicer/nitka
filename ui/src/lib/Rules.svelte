<script lang="ts">
	import type { Snippet } from 'svelte';
	import Check from 'phosphor-svelte/lib/CheckIcon';
	import X from 'phosphor-svelte/lib/XIcon';
	import type { Rule } from './rules';

	// Rules show on hover and while typing. Until something is typed they are
	// plain hints; after that each one is marked as met or broken.
	let {
		rules,
		note = '',
		touched,
		below = false,
		children
	}: { rules: Rule[]; note?: string; touched: boolean; below?: boolean; children: Snippet } = $props();
</script>

<div class="field" class:below>
	{@render children()}
	<div class="rules" role="tooltip">
		{#if note}<p>{note}</p>{/if}
		<ul>
			{#each rules as r (r.text)}
				<li class:ok={touched && r.ok} class:bad={touched && !r.ok}>
					<span class="mark">{#if touched && !r.ok}<X size={12} weight="bold" />{:else}<Check size={12} weight="bold" />{/if}</span>
					{r.text}
				</li>
			{/each}
		</ul>
	</div>
</div>

<style>
	.field {
		position: relative;
		display: flex;
		flex-direction: column;
	}

	.rules {
		display: none;
		position: absolute;
		z-index: 5;
		top: 0;
		left: calc(100% + 0.7rem);
		width: 17rem;
		padding: 0.6rem 0.8rem;
		background: var(--bg);
		border: 1px solid var(--line);
		border-radius: var(--radius);
		box-shadow: 0 8px 28px rgb(0 0 0 / 0.14);
		font-size: 0.85rem;
		line-height: 1.4;
	}

	.below .rules {
		top: calc(100% + 0.4rem);
		left: 0;
		width: min(24rem, 100%);
	}

	@media (max-width: 900px) {
		.rules {
			top: calc(100% + 0.4rem);
			left: 0;
			width: min(17rem, 100%);
		}
	}

	.field:hover .rules,
	.field:focus-within .rules {
		display: block;
	}

	p {
		margin: 0 0 0.4rem;
		color: var(--muted);
	}

	ul {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: 0.2rem;
	}

	li {
		display: flex;
		gap: 0.4rem;
		align-items: baseline;
		color: var(--muted);
	}

	.mark {
		flex: none;
		display: inline-flex;
		opacity: 0.5;
	}

	li.ok {
		color: var(--fg);
	}

	li.ok .mark {
		opacity: 1;
		color: var(--c-green);
	}

	li.bad {
		color: var(--accent);
	}

	li.bad .mark {
		opacity: 1;
	}
</style>
