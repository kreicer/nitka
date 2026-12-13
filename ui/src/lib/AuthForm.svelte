<script lang="ts">
	import { goto } from '$app/navigation';
	import { get, post, type User } from './api';
	import Rules from './Rules.svelte';
	import { loginRules, passwordRules, valid } from './rules';
	import { loadSession } from './session.svelte';

	let { mode, token = '' }: { mode: 'login' | 'setup' | 'invite' | 'reset'; token?: string } = $props();

	let login = $state('');
	let password = $state('');
	let error = $state('');
	let busy = $state(false);
	let link = $state<{ kind: string; role: string; login: string } | null>(null);
	let dead = $state('');
	// The password is right and the server waits for the second factor.
	let challenge = $state('');
	let code = $state('');

	let confirm = $state('');
	const newPassword = $derived(mode !== 'login');
	const lr = $derived(loginRules(login));
	const pr = $derived(passwordRules(password, confirm));
	const roleText: Record<string, string> = {
		reader: 'a reader: you can read every page',
		editor: 'an editor: you can read and write pages',
		admin: 'an admin: you can write pages and manage people'
	};

	$effect(() => {
		if (mode !== 'invite' && mode !== 'reset') return;
		get<{ kind: string; role: string; login: string }>(`/auth/link/${token}`)
			.then((l) => {
				if (l.kind !== mode) throw new Error('This link is not for this page.');
				link = l;
				login = l.login;
			})
			.catch((e) => (dead = (e as Error).message));
	});

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			const [path, body] = challenge
				? ['/auth/code', { challenge, code }]
				: ({
						login: ['/auth/login', { login, password }],
						setup: ['/auth/register', { token, login, password }],
						invite: ['/auth/invite', { token, login, password }],
						reset: ['/auth/reset', { token, password }]
					}[mode] as [string, object]);
			const res = await post<{ user?: User; challenge?: string }>(path, body);
			if (res.challenge) {
				challenge = res.challenge;
				return;
			}
			await loadSession();
			goto('/', { replaceState: true });
		} catch (err) {
			error = (err as Error).message;
		} finally {
			busy = false;
		}
	}
</script>

<form onsubmit={submit}>
	<h1>Nitka</h1>
	{#if dead}
		<p class="error">{dead[0].toUpperCase() + dead.slice(1)}</p>
		<a href="/login">Sign in</a>
	{:else if challenge}
		<p class="muted">Enter the code from your authenticator app, or a backup code.</p>
		<label>
			Code
			<!-- svelte-ignore a11y_autofocus -->
			<input bind:value={code} autocomplete="one-time-code" autocapitalize="off" spellcheck="false" required autofocus />
		</label>
		{#if error}<p class="error">{error}</p>{/if}
		<button class="primary" disabled={busy || !code.trim()}>Sign in</button>
	{:else if (mode === 'invite' || mode === 'reset') && !link}
		<p class="muted">Checking the link…</p>
	{:else}
		{#if mode === 'setup'}
			<p class="muted">You are the first one here. Create an account — it becomes the wiki admin. You can invite others later.</p>
		{:else if mode === 'invite'}
			<p class="muted">You are invited to the wiki as {roleText[link!.role]}. Choose a login and a password.</p>
		{:else if mode === 'reset'}
			<p class="muted">Set a new password. You will be signed out everywhere else.</p>
		{/if}
		{#if mode === 'setup' || mode === 'invite'}
			<label>
				Login
				<Rules rules={lr} touched={login !== ''}>
					<input bind:value={login} autocomplete="username" required aria-invalid={login !== '' && !valid(lr)} />
				</Rules>
			</label>
		{:else}
			<label>
				Login
				<input bind:value={login} autocomplete="username" required readonly={mode === 'reset'} />
			</label>
		{/if}
		{#if newPassword}
			<Rules rules={pr} touched={password !== '' || confirm !== ''}>
				<div class="pair">
					<label>
						{mode === 'reset' ? 'New password' : 'Password'}
						<input type="password" bind:value={password} autocomplete="new-password" required aria-invalid={password !== '' && !valid(pr.slice(0, 2))} />
					</label>
					<label>
						Repeat the password
						<input type="password" bind:value={confirm} autocomplete="new-password" required aria-invalid={confirm !== '' && confirm !== password} />
					</label>
				</div>
			</Rules>
		{:else}
			<label>
				Password
				<input type="password" bind:value={password} autocomplete="current-password" required />
			</label>
		{/if}
		{#if error}<p class="error">{error}</p>{/if}
		<button class="primary" disabled={busy || (newPassword && (!valid(pr) || (mode !== 'reset' && !valid(lr))))}>
			{{ login: 'Sign in', setup: 'Create wiki', invite: 'Join', reset: 'Set password' }[mode]}
		</button>
	{/if}
</form>

<style>
	form {
		max-width: 340px;
		margin: 12vh auto 0;
		display: flex;
		flex-direction: column;
		gap: 1rem;
	}

	h1 {
		margin: 0;
		font-size: 1.6rem;
	}

	p {
		margin: 0;
	}

	label,
	.pair {
		display: flex;
		flex-direction: column;
		gap: 0.3rem;
		font-size: 0.9rem;
	}

	.pair {
		gap: 1rem;
	}

	input[readonly] {
		color: var(--muted);
	}

	.error {
		color: var(--accent);
	}

	button {
		padding: 0.55rem;
	}
</style>
