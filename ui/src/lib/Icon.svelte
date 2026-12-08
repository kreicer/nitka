<script lang="ts">
	let { name, size = '1em', color }: { name: string; size?: string; color?: string } = $props();

	const file = $derived(/^ph:([a-z0-9-]+)$/.exec(name)?.[1]);
</script>

{#if file}
	<span class="icon" style:--src="url(/icons/ph/{file}.svg)" style:width={size} style:height={size} style:color={color} aria-hidden="true"></span>
{/if}

<style>
	.icon {
		display: inline-block;
		flex: none;
		vertical-align: middle;
		background: currentColor;
		-webkit-mask: var(--src) center / contain no-repeat;
		mask: var(--src) center / contain no-repeat;
	}
</style>
