<script lang="ts">
	import { get, post } from './api';
	import Segmented from './Segmented.svelte';
	import { session } from './session.svelte';
	import ArrowsClockwise from 'phosphor-svelte/lib/ArrowsClockwiseIcon';
	import ArrowRight from 'phosphor-svelte/lib/ArrowRightIcon';
	import Check from 'phosphor-svelte/lib/CheckIcon';
	import Copy from 'phosphor-svelte/lib/CopyIcon';
	import DownloadSimple from 'phosphor-svelte/lib/DownloadSimpleIcon';
	import { renderSVG } from 'uqr';

	// onchange runs after two-factor sign-in is turned on or off.
	let { onchange }: { onchange?: () => void } = $props();

	type State = { on: boolean; codes_left: number; required: boolean };
	let st = $state<State | null>(null);
	let setup = $state<{ secret: string; uri: string } | null>(null);
	let codes = $state<string[]>([]);
	// Which change waits for the password and a code.
	let confirming = $state<'off' | 'codes' | ''>('');
	let code = $state('');
	let password = $state('');
	let error = $state('');
	let copied = $state('');

	async function load() {
		st = await get<State>('/account/2fa');
	}
	load();

	async function act(fn: () => Promise<void>) {
		error = '';
		try {
			await fn();
		} catch (err) {
			const m = (err as Error).message;
			error = m[0].toUpperCase() + m.slice(1);
		}
	}

	function toggle(v: 'on' | 'off') {
		error = '';
		code = password = '';
		if (v === 'on') {
			confirming = '';
			if (!st?.on && !setup) act(async () => void (setup = await post<{ secret: string; uri: string }>('/account/2fa/setup')));
		} else {
			setup = null;
			if (st?.on) confirming = 'off';
		}
	}

	const enable = (e: SubmitEvent) => {
		e.preventDefault();
		act(async () => {
			codes = (await post<{ codes: string[] }>('/account/2fa/enable', { code })).codes;
			setup = null;
			code = '';
			await load();
			onchange?.();
		});
	};

	const confirm = (e: SubmitEvent) => {
		e.preventDefault();
		act(async () => {
			if (confirming === 'off') await post('/account/2fa/disable', { password, code });
			else codes = (await post<{ codes: string[] }>('/account/2fa/codes', { password, code })).codes;
			const off = confirming === 'off';
			confirming = '';
			password = code = '';
			await load();
			if (off) onchange?.();
		});
	};

	async function copy(text: string) {
		await navigator.clipboard.writeText(text);
		copied = text;
		setTimeout(() => copied === text && (copied = ''), 1500);
	}

	function download() {
		const a = document.createElement('a');
		a.href = URL.createObjectURL(new Blob([`Nitka backup codes for ${session.user?.login}\n\n${codes.join('\n')}\n`], { type: 'text/plain' }));
		a.download = 'nitka-backup-codes.txt';
		a.click();
		URL.revokeObjectURL(a.href);
	}

	const choice = $derived<'on' | 'off'>(setup || (st?.on && confirming !== 'off') ? 'on' : 'off');
	const modes: { value: 'on' | 'off'; label: string }[] = [
		{ value: 'off', label: 'Off' },
		{ value: 'on', label: 'On' }
	];
</script>

{#snippet copyable(text: string, label: string)}
	<button type="button" class="icon" title="Copy" aria-label={label} onclick={() => copy(text)}>
		{#if copied === text}<Check size={16} />{:else}<Copy size={16} />{/if}
	</button>
{/snippet}

<div class="label">
	Two-factor sign-in
	{#if st}
		{#if st.on && st.required}
			<p class="muted small">On. Required in this wiki.</p>
		{:else}
			<Segmented options={modes} value={choice} label="Two-factor sign-in" onchange={toggle} />
		{/if}

		{#if setup}
			<p class="muted small">Scan the code with an authenticator app and enter the 6 digits it shows.</p>
			<div class="qr">{@html renderSVG(setup.uri, { border: 2 })}</div>
			<p class="muted small key"><code>{setup.secret}</code>{@render copyable(setup.secret, 'Copy the key')}</p>
			<form class="inline" onsubmit={enable}>
				<input bind:value={code} inputmode="numeric" autocomplete="one-time-code" placeholder="Code from the app" aria-label="Code from the app" required />
				{#if code.trim()}<button class="inline-action" title="Turn on" aria-label="Turn on"><ArrowRight size={16} /></button>{/if}
			</form>
		{:else if confirming}
			<form class="pair" onsubmit={confirm}>
				<input type="hidden" autocomplete="username" value={session.user?.login} />
				<input type="password" bind:value={password} autocomplete="current-password" placeholder="Password" aria-label="Password" required />
				<span class="inline">
					<input bind:value={code} autocomplete="one-time-code" placeholder="Code from the app or a backup code" aria-label="Code" required />
					{#if password && code.trim()}
						<button class="inline-action" title={confirming === 'off' ? 'Turn off' : 'New backup codes'} aria-label={confirming === 'off' ? 'Turn off' : 'New backup codes'}
							><ArrowRight size={16} /></button
						>
					{/if}
				</span>
			</form>
		{:else if st.on && !codes.length}
			<p class="muted small left">
				{st.codes_left} backup {st.codes_left === 1 ? 'code' : 'codes'} left
				<button type="button" class="icon" title="New backup codes" aria-label="New backup codes" onclick={() => (confirming = 'codes')}><ArrowsClockwise size={16} /></button>
			</p>
		{:else if !st.on}
			<p class="muted small">
				Sign in with a password and a code from an app on your phone.
			</p>
		{/if}

		{#if codes.length}
			<div class="new">
				<p><strong>Save the backup codes now.</strong> Each works once, if you lose your phone.</p>
				<div class="line">
					<ul class="codes">
						{#each codes as c (c)}<li><code>{c}</code></li>{/each}
					</ul>
					{@render copyable(codes.join('\n'), 'Copy the codes')}
					<button type="button" class="icon" title="Download" aria-label="Download the codes" onclick={download}><DownloadSimple size={16} /></button>
				</div>
			</div>
		{/if}
	{/if}
	{#if error}<p class="error">{error}</p>{/if}
</div>

<style>
	.small {
		font-size: 0.85rem;
	}

	.pair {
		display: flex;
		flex-direction: column;
		gap: 0.3rem;
	}

	.qr {
		width: 160px;
		line-height: 0;
		border-radius: var(--radius);
		overflow: hidden;
	}

	.qr :global(svg) {
		width: 100%;
		height: auto;
	}

	.key,
	.left {
		display: flex;
		align-items: center;
		gap: 0.3rem;
	}

	.key code {
		word-break: break-all;
	}

	.new {
		padding: 0.75rem 1rem;
		background: var(--warn-bg);
		border: 1px solid var(--warn-line);
		border-radius: var(--radius);
	}

	.new p {
		margin: 0 0 0.4rem;
	}

	.line {
		display: flex;
		align-items: flex-start;
		gap: 0.4rem;
	}

	.codes {
		flex: 1;
		display: grid;
		grid-template-columns: repeat(2, max-content);
		gap: 0 1.5rem;
		margin: 0;
		padding: 0;
		list-style: none;
	}

	.icon {
		display: inline-flex;
		border: none;
		padding: 0.3rem;
		color: var(--muted);
	}

	.icon:hover {
		color: var(--fg);
		background: var(--soft);
	}
</style>
