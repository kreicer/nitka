<script lang="ts">
	import { post } from './api';
	import { loadSession, session } from './session.svelte';
	import TwoFactor from './TwoFactor.svelte';
	import { goto } from '$app/navigation';

	// On, with the backup codes still on screen until the member goes on.
	let on = $state(false);

	async function logout() {
		await post('/auth/logout');
		session.user = null;
		goto('/login');
	}
</script>

<div class="gate">
	<h1>Nitka</h1>
	<p class="muted">This wiki requires two-factor sign-in. Turn it on to continue.</p>
	<div class="form">
		<TwoFactor onchange={() => (on = !on)} />
	</div>
	{#if on}
		<button type="button" class="primary" onclick={loadSession}>Continue</button>
	{:else}
		<button type="button" class="link" onclick={logout}>Log out</button>
	{/if}
</div>

<style>
	.gate {
		display: flex;
		flex-direction: column;
		gap: 1rem;
		max-width: 26rem;
		margin: 3rem auto;
	}

	h1,
	p {
		margin: 0;
	}

	.primary {
		align-self: flex-start;
	}

	.link {
		align-self: flex-start;
		padding: 0;
		border: none;
		background: none;
		color: var(--muted);
		text-decoration: underline;
	}
</style>
