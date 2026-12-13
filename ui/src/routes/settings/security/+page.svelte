<script lang="ts">
	import { post, type User } from '#lib/api.ts';
	import Rules from '#lib/Rules.svelte';
	import SaveButton from '#lib/SaveButton.svelte';
	import TwoFactor from '#lib/TwoFactor.svelte';
	import { loginRules, passwordRules, valid } from '#lib/rules.ts';
	import { loadSession, session } from '#lib/session.svelte.ts';

	let login = $state(session.user!.login);
	let loginError = $state('');
	let current = $state('');
	let password = $state('');
	let confirm = $state('');
	let done = $state<'login' | 'password' | ''>('');
	let passwordError = $state('');

	const lr = $derived(loginRules(login));
	const loginChanged = $derived(login.trim() !== session.user?.login);
	const pr = $derived(passwordRules(password, confirm));

	const cap = (s: string) => s[0].toUpperCase() + s.slice(1);

	let timer: ReturnType<typeof setTimeout>;
	function flash(what: 'login' | 'password') {
		done = what;
		clearTimeout(timer);
		timer = setTimeout(() => (done = ''), 2000);
	}

	async function rename(e: SubmitEvent) {
		e.preventDefault();
		if (!window.confirm(`Change your login to “${login.trim()}”? Your pages and edits will show the new login.`)) return;
		loginError = '';
		try {
			const r = await post<{ user: User }>('/account/login', { login });
			session.user = r.user;
			login = r.user.login;
			session.changes++;
			flash('login');
		} catch (err) {
			loginError = cap((err as Error).message);
		}
	}

	async function change(e: SubmitEvent) {
		e.preventDefault();
		if (!window.confirm('Change your password? You will be signed out on other devices.')) return;
		passwordError = '';
		try {
			await post('/account/password', { current, password });
			current = password = confirm = '';
			flash('password');
		} catch (err) {
			passwordError = cap((err as Error).message);
		}
	}
</script>

<svelte:head><title>Security — Nitka</title></svelte:head>

<div class="form">
	<form onsubmit={rename}>
		<div class="label">
			Login
			<Rules
				rules={lr}
				touched={loginChanged}
				note="You sign in with it, and it is shown as the author of your pages and edits. Earlier edits in the history keep the old login."
			>
				<span class="inline">
					<input bind:value={login} autocomplete="username" required aria-label="Login" aria-invalid={loginChanged && !valid(lr)} />
					<SaveButton show={loginChanged} disabled={!valid(lr)} done={done === 'login'} label="Change login" />
				</span>
			</Rules>
		</div>
		{#if loginError}<p class="error">{loginError}</p>{/if}
	</form>

	<form onsubmit={change}>
		<div class="label">
			Password
			<input type="hidden" autocomplete="username" value={session.user?.login} />
			<input type="password" bind:value={current} autocomplete="current-password" required placeholder="Current password" aria-label="Current password" />
			<Rules rules={pr} touched={password !== '' || confirm !== ''}>
				<div class="pair">
					<input
						type="password"
						bind:value={password}
						autocomplete="new-password"
						required
						placeholder="New password"
						aria-label="New password"
						aria-invalid={password !== '' && !valid(pr.slice(0, 2))}
					/>
					<span class="inline">
						<input
							type="password"
							bind:value={confirm}
							autocomplete="new-password"
							required
							placeholder="Repeat the new password"
							aria-label="Repeat the new password"
							aria-invalid={confirm !== '' && confirm !== password}
						/>
						<SaveButton show={!!(current && password && confirm) || done === 'password'} disabled={!valid(pr)} done={done === 'password'} label="Change password" />
					</span>
				</div>
			</Rules>
		</div>
		{#if passwordError}<p class="error">{passwordError}</p>{/if}
	</form>

	<TwoFactor onchange={loadSession} />
</div>

<style>
	form {
		display: flex;
		flex-direction: column;
		gap: 0.3rem;
	}

	.pair {
		display: flex;
		flex-direction: column;
		gap: 0.3rem;
	}
</style>
