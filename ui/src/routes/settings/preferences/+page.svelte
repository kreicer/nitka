<script lang="ts">
	import Segmented from '#lib/Segmented.svelte';
	import { setTheme, theme, type ThemeMode } from '#lib/theme.svelte.ts';
	import Monitor from 'phosphor-svelte/lib/MonitorIcon';
	import Moon from 'phosphor-svelte/lib/MoonIcon';
	import Sun from 'phosphor-svelte/lib/SunIcon';

	const modes: { value: ThemeMode; label: string; icon: typeof Sun }[] = [
		{ value: 'light', label: 'Light', icon: Sun },
		{ value: 'system', label: 'As in the system', icon: Monitor },
		{ value: 'dark', label: 'Dark', icon: Moon }
	];
</script>

<svelte:head><title>Preferences — Nitka</title></svelte:head>

<div class="form">
	<div class="label">
		Theme
		<Segmented options={modes} value={theme.mode} label="Theme" onchange={setTheme} />
	</div>
</div>
