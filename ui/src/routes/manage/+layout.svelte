<script lang="ts">
	import { session } from '#lib/session.svelte.ts';
	import Tabs from '#lib/Tabs.svelte';
	import type { LayoutProps } from './$types';

	let { children }: LayoutProps = $props();
</script>

<Tabs title="Manage" tabs={[
		['/manage/general', 'General'],
		['/manage/users', 'Users'],
		['/manage/files', 'Files'],
		['/manage/storage', 'Storage'],
		['/manage/git', 'Git'],
		['/manage/backups', 'Backups'],
		['/manage/log', 'Log']
	]}>
	{#if session.user?.role === 'admin'}
		{@render children()}
	{:else}
		<p class="muted">Only an admin can manage the wiki.</p>
	{/if}
</Tabs>
