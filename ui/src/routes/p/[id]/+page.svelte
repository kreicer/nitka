<script lang="ts">
	import PageScreen from '#lib/PageScreen.svelte';
	import { page } from '$app/state';

	const id = $derived(page.params.id!);
</script>

{#key id}
	<PageScreen {id} startEditing={page.url.searchParams.has('edit')} />
{/key}
