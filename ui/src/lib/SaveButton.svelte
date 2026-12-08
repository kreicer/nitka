<script lang="ts">
	import Check from 'phosphor-svelte/lib/CheckIcon';
	import FloppyDisk from 'phosphor-svelte/lib/FloppyDiskIcon';

	// Sits inside a field wrapped in .inline: a save button while the value is
	// changed, a check mark for a moment after it is saved.
	let {
		show,
		done = false,
		disabled = false,
		label = 'Save'
	}: { show: boolean; done?: boolean; disabled?: boolean; label?: string } = $props();
</script>

{#if done}
	<span class="inline-action done" role="status" aria-label="Saved"><Check size={16} weight="bold" /></span>
{:else if show}
	<button type="submit" class="inline-action" title={label} aria-label={label} {disabled}><FloppyDisk size={16} /></button>
{/if}
