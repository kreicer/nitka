<script lang="ts">
	import Tabs from '#lib/Tabs.svelte';
	import type { LayoutProps } from './$types';

	let { children }: LayoutProps = $props();
</script>

<Tabs
	title="Settings"
	tabs={[
		['/settings/account', 'Account'],
		['/settings/preferences', 'Preferences'],
		['/settings/ai', 'AI agents'],
		['/settings/security', 'Security', true]
	]}
>
	{@render children()}
</Tabs>
