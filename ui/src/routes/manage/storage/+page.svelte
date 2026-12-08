<script lang="ts">
	import { onDestroy } from 'svelte';
	import { get, post, put, type ApiError } from '#lib/api.ts';
	import Check from 'phosphor-svelte/lib/CheckIcon';

	type Kind = 'builtin' | 'external';
	type Storage = {
		active: Kind;
		external: { url: string; region: string; bucket: string; access_key: string; has_secret: boolean } | null;
		moving: { to: Kind; moved: number; total: number; error: string } | null;
		moved_at: string | null;
	};

	let st = $state<Storage | null>(null);
	let url = $state('');
	let region = $state('');
	let bucket = $state('');
	let accessKey = $state('');
	let secretKey = $state('');
	let busy = $state('');
	let error = $state('');
	let checked = $state(false);

	function show(s: Storage) {
		st = s;
		url = s.external?.url ?? '';
		region = s.external?.region ?? '';
		bucket = s.external?.bucket ?? '';
		accessKey = s.external?.access_key ?? '';
		secretKey = '';
	}

	get<Storage>('/files/storage')
		.then(show)
		.catch((e: ApiError) => (error = e.message));
	const poll = setInterval(async () => {
		if (st?.moving && !st.moving.error) st = await get<Storage>('/files/storage').catch(() => st);
	}, 2000);
	onDestroy(() => clearInterval(poll));

	const form = $derived({ url, region, bucket, access_key: accessKey, secret_key: secretKey });
	const changed = $derived(
		!!st &&
			(url.trim() !== (st.external?.url ?? '') ||
				region.trim() !== (st.external?.region ?? '') ||
				bucket.trim() !== (st.external?.bucket ?? '') ||
				accessKey.trim() !== (st.external?.access_key ?? '') ||
				secretKey !== '')
	);
	const filled = $derived(!!(url.trim() && bucket.trim() && accessKey.trim() && (secretKey || st?.external?.has_secret)));
	$effect(() => {
		void form;
		checked = false;
	});

	const names: Record<Kind, string> = { builtin: 'the built-in storage', external: 'the external S3' };
	const cap = (s: string) => s && s[0].toUpperCase() + s.slice(1);
	const host = (u: string) => u.replace(/^https?:\/\//, '');

	async function run<T>(what: string, fn: () => Promise<T>): Promise<T | undefined> {
		busy = what;
		error = '';
		try {
			return await fn();
		} catch (e) {
			error = cap((e as ApiError).message);
		} finally {
			busy = '';
		}
	}

	async function check() {
		if (await run('check', () => post('/files/storage/check', form))) checked = true;
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		const s = await run('save', () => put<Storage>('/files/storage', form));
		if (s) show(s);
	}

	async function move(to: Kind) {
		const again = st?.moving?.error;
		if (!again && !window.confirm(`Copy all files to ${names[to]}? The wiki switches to it when every file is copied. ${cap(names[st!.active])} keeps its copies.`)) return;
		const s = await run('move', () => post<Storage>('/files/storage/move', { to }));
		if (s) st = s;
	}

	async function forget() {
		if (!window.confirm('Remove the external S3 settings? The files in it stay there.')) return;
		const s = await run('forget', () => post<Storage>('/files/storage/forget'));
		if (s) show(s);
	}
</script>

<svelte:head><title>Storage — Nitka</title></svelte:head>

{#if st}
	<p class="now">
		Files are kept in
		{#if st.active === 'builtin'}
			<strong>the built-in storage</strong> on this server.
		{:else}
			<strong>the external S3</strong>, bucket {st.external?.bucket} at {host(st.external?.url ?? '')}.
		{/if}
	</p>

	{#if st.moving}
		<div class="box">
			{#if st.moving.error}
				<p>Copying to {names[st.moving.to]} stopped at {st.moving.moved} of {st.moving.total}. Files are still served from {names[st.active]}.</p>
				<p class="msg">{st.moving.error}</p>
				<button onclick={() => move(st!.moving!.to)} disabled={!!busy}>Retry</button>
			{:else}
				<p>Copying files to {names[st.moving.to]}: {st.moving.moved} of {st.moving.total}. The wiki works as usual meanwhile.</p>
				<progress max={Math.max(st.moving.total, 1)} value={st.moving.moved}></progress>
			{/if}
		</div>
	{/if}

	<form class="form" onsubmit={save}>
		<div class="label head">External S3</div>
		<label>
			Address
			<input bind:value={url} placeholder="https://s3.eu-central-1.amazonaws.com" autocomplete="off" spellcheck="false" />
		</label>
		<label>
			Bucket
			<input bind:value={bucket} autocomplete="off" spellcheck="false" />
		</label>
		<label>
			Region
			<input bind:value={region} placeholder="Optional, e.g. eu-central-1" autocomplete="off" spellcheck="false" />
		</label>
		<label>
			Access key
			<input bind:value={accessKey} autocomplete="off" spellcheck="false" />
		</label>
		<label>
			Secret key
			<input
				type="password"
				bind:value={secretKey}
				autocomplete="new-password"
				placeholder={st.external?.has_secret ? 'Saved; type a new one to replace it' : ''}
			/>
		</label>
		{#if st.active === 'external'}
			<p class="muted small">Files are not copied when these change: keep the same bucket, e.g. with new keys.</p>
		{/if}
		{#if changed}
			<div class="buttons">
				<button type="button" onclick={check} disabled={!filled || !!busy}>
					{busy === 'check' ? 'Checking…' : 'Check connection'}
				</button>
				{#if checked}<span class="ok"><Check size={16} /> Works</span>{/if}
				<button type="submit" class="primary" disabled={!filled || !!busy}>{busy === 'save' ? 'Checking…' : 'Save'}</button>
			</div>
		{/if}
		{#if error}<p class="error">{error}</p>{/if}
	</form>

	{#if !st.moving && !changed}
		<div class="actions">
			{#if st.active === 'builtin' && st.external}
				<button class="primary" onclick={() => move('external')} disabled={!!busy}>Move files to the external S3</button>
				<button onclick={forget} disabled={!!busy}>Remove settings</button>
			{:else if st.active === 'external'}
				<button onclick={() => move('builtin')} disabled={!!busy}>Move files back to the built-in storage</button>
			{/if}
		</div>
	{/if}
{:else if error}
	<p class="error">{error}</p>
{/if}

<style>
	.now {
		margin: 0 0 1.5rem;
		font-size: 0.95rem;
	}

	.box {
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: 0.5rem;
		margin-bottom: 1.5rem;
		padding: 0.75rem 1rem;
		background: var(--warn-bg);
		border: 1px solid var(--warn-line);
		border-radius: var(--radius);
		font-size: 0.9rem;
		max-width: 40rem;
	}

	.box p {
		margin: 0;
	}

	progress {
		width: 100%;
		accent-color: var(--accent);
	}

	.msg {
		font-family: var(--mono, monospace);
		font-size: 0.8rem;
		word-break: break-word;
	}

	.head {
		font-weight: 600;
		font-size: 1rem;
	}

	.small {
		font-size: 0.8rem;
	}

	.buttons,
	.actions {
		display: flex;
		align-items: center;
		gap: 0.5rem;
	}

	.actions {
		margin-top: 1.5rem;
	}

	.ok {
		display: inline-flex;
		align-items: center;
		gap: 0.25rem;
		color: var(--accent);
		font-size: 0.85rem;
	}

	.buttons .primary {
		margin-left: auto;
	}
</style>
