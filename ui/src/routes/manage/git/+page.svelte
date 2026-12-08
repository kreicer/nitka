<script lang="ts">
	import { onDestroy } from 'svelte';
	import { get, post, put, type ApiError } from '#lib/api.ts';
	import Check from 'phosphor-svelte/lib/CheckIcon';
	import Copy from 'phosphor-svelte/lib/CopyIcon';

	type GitState = {
		url: string;
		auth: 'https' | 'ssh';
		username: string;
		has_token: boolean;
		public_key: string;
		up_to_date: boolean;
		synced_at: string | null;
		sync_error: string;
		failures: number;
		stopped: boolean;
		next_attempt: string | null;
		checked_at: string | null;
		check_error: string;
	};

	let st = $state<GitState | null>(null);
	let url = $state('');
	let username = $state('');
	let token = $state('');
	let error = $state('');
	let busy = $state('');
	let copied = $state(false);

	function show(s: GitState) {
		st = s;
		url = s.url;
		username = s.username;
		token = '';
	}

	async function load() {
		st = await get<GitState>('/git');
	}

	get<GitState>('/git')
		.then((s) => {
			show(s);
			if (s.url) run('check', () => post<GitState>('/git/check'));
		})
		.catch((e: ApiError) => (error = e.message));
	const poll = setInterval(() => !busy && load().catch(() => {}), 5000);
	onDestroy(() => clearInterval(poll));

	// The same split the server makes: https:// signs in with a token, anything else is SSH.
	const kind = $derived(url.trim() === '' ? '' : url.trim().startsWith('https://') ? 'https' : 'ssh');
	const changed = $derived(!!st && (url.trim() !== st.url || (kind === 'https' && (username.trim() !== st.username || token !== ''))));

	async function run(what: string, fn: () => Promise<GitState>) {
		busy = what;
		error = '';
		try {
			const s = await fn();
			if (what === 'save' || what === 'off') show(s);
			else st = s;
		} catch (e) {
			error = (e as ApiError).message;
		} finally {
			busy = '';
		}
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (!window.confirm('Nitka will overwrite the main branch of this repository now and after every change. Continue?')) return;
		await run('save', () => put<GitState>('/git', { url, username, token }));
		if (!error) run('check', () => post<GitState>('/git/check'));
	}

	function newKey() {
		if (!window.confirm('Make a new key? The current one stops working: add the new one to the repository.')) return;
		run('key', () => post<GitState>('/git/key'));
	}

	function turnOff() {
		if (!window.confirm('Stop sending the wiki to this repository? What is already there stays.')) return;
		run('off', () => post<GitState>('/git/off'));
	}

	async function copy() {
		await navigator.clipboard.writeText(st!.public_key);
		copied = true;
		setTimeout(() => (copied = false), 1500);
	}

	const when = (s: string) =>
		new Date(s).toLocaleString('en-GB', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
	const time = (s: string) => new Date(s).toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' });
	const cap = (s: string) => s && s[0].toUpperCase() + s.slice(1);
</script>

<svelte:head><title>Git — Nitka</title></svelte:head>

{#if st}
	<div class="warn">
		Nitka keeps a copy of the wiki in a git repository: every change is sent there. Sending goes one way and overwrites the
		main branch, so do not edit the repository itself — such changes are lost.
	</div>

	<form class="form" onsubmit={save}>
		<label>
			Repository
			<input bind:value={url} placeholder="https://github.com/you/wiki.git" autocomplete="off" spellcheck="false" />
			<span class="muted small">An https:// address signs in with a token, an SSH address such as git@github.com:you/wiki.git with a key.</span>
		</label>

		{#if kind === 'https'}
			<label>
				Login
				<input bind:value={username} autocomplete="off" spellcheck="false" placeholder="Your login on the git host" />
			</label>
			<label>
				Token
				<input
					type="password"
					bind:value={token}
					autocomplete="new-password"
					placeholder={st.has_token ? 'Saved; type a new one to replace it' : 'Access token'}
				/>
				<span class="muted small">A token with write access to this repository.</span>
			</label>
		{:else if kind === 'ssh'}
			<div class="label">
				Deploy key
				<span class="muted small">Add this key to the repository with write access, e.g. on GitHub in Settings → Deploy keys.</span>
				<div class="key">
					<code>{st.public_key}</code>
					<button type="button" class="icon" title="Copy" aria-label="Copy the key" onclick={copy}>
						{#if copied}<Check size={16} />{:else}<Copy size={16} />{/if}
					</button>
				</div>
				<button type="button" class="small-btn" onclick={newKey} disabled={!!busy}>New key</button>
			</div>
		{/if}

		{#if changed && kind}
			<button type="submit" class="primary save" disabled={!!busy}>Save</button>
		{/if}
		{#if error}<p class="error">{cap(error)}</p>{/if}
	</form>

	{#if st.url}
		<dl>
			<dt>Last sync</dt>
			<dd>
				{#if st.synced_at}{when(st.synced_at)}{:else}<span class="muted">not yet</span>{/if}
				{#if st.up_to_date}<span class="badge">up to date</span>{:else if !st.sync_error}<span class="badge">sending…</span>{/if}
			</dd>
			<dt>Connection</dt>
			<dd>
				{#if busy === 'check'}
					<span class="muted">checking…</span>
				{:else if !st.checked_at}
					<span class="muted">not checked yet</span>
				{:else if st.check_error}
					<span class="bad">failed {when(st.checked_at)}</span>
				{:else}
					works, checked {when(st.checked_at)}
				{/if}
			</dd>
		</dl>
		{#if st.check_error && busy !== 'check'}<p class="error msg">{st.check_error}</p>{/if}

		{#if st.sync_error}
			<div class="failed">
				<p>
					{#if st.stopped}
						Sending stopped after {st.failures} failed tries. It starts again with the next change, or retry now.
					{:else}
						Sending failed {st.failures === 1 ? 'once' : `${st.failures} times`}.
						{#if st.next_attempt}Next try at {time(st.next_attempt)}.{/if}
					{/if}
				</p>
				<p class="msg">{st.sync_error}</p>
			</div>
		{/if}

		<div class="actions">
			<button onclick={() => run('check', () => post<GitState>('/git/check'))} disabled={!!busy}>Check connection</button>
			{#if !st.up_to_date}
				<button onclick={() => run('sync', () => post<GitState>('/git/sync'))} disabled={!!busy}>
					{busy === 'sync' ? 'Sending…' : st.sync_error ? 'Retry' : 'Send now'}
				</button>
			{/if}
			<button class="off" onclick={turnOff} disabled={!!busy}>Turn off</button>
		</div>
	{/if}
{:else if error}
	<p class="error">{cap(error)}</p>
{/if}

<style>
	.warn,
	.failed {
		margin-bottom: 1.2rem;
		padding: 0.75rem 1rem;
		background: var(--warn-bg);
		border: 1px solid var(--warn-line);
		border-radius: var(--radius);
		font-size: 0.9rem;
		max-width: 40rem;
	}

	.failed p {
		margin: 0;
	}

	.failed {
		margin: 1rem 0 0;
	}

	.small {
		font-size: 0.8rem;
	}

	.key {
		display: flex;
		align-items: flex-start;
		gap: 0.4rem;
	}

	.key code {
		flex: 1;
		min-width: 0;
		word-break: break-all;
		font-size: 0.8rem;
		padding: 0.5rem 0.7rem;
		background: var(--soft);
		border-radius: var(--radius);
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

	.small-btn {
		align-self: flex-start;
		font-size: 0.8rem;
		padding: 0.1rem 0.5rem;
	}

	.save {
		align-self: flex-start;
	}

	dl {
		display: grid;
		grid-template-columns: max-content 1fr;
		gap: 0.4rem 1.2rem;
		margin: 2rem 0 0;
		font-size: 0.9rem;
	}

	dt {
		color: var(--muted);
	}

	dd {
		margin: 0;
		display: flex;
		align-items: center;
		gap: 0.5rem;
	}

	.bad,
	.error {
		color: var(--accent);
	}

	.msg {
		font-family: var(--mono, monospace);
		font-size: 0.8rem;
		word-break: break-word;
	}

	p.error.msg {
		margin: 0.4rem 0 0;
	}

	.actions {
		display: flex;
		gap: 0.5rem;
		margin-top: 1.2rem;
	}

	.actions button {
		font-size: 0.85rem;
		padding: 0.2rem 0.7rem;
	}

	.off {
		margin-left: auto;
	}
</style>
