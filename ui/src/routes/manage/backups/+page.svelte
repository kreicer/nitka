<script lang="ts">
	import { onDestroy } from 'svelte';
	import { formatSize, get, post, put, type ApiError } from '#lib/api.ts';
	import Segmented from '#lib/Segmented.svelte';

	type Schedule = 'off' | 'daily' | 'weekly';
	type State = {
		schedule: Schedule;
		hour: number;
		keep: number;
		dir: string;
		zone: string;
		running: boolean;
		last_at: string | null;
		last_size: number;
		last_error: string;
		failed_at: string | null;
		next_at: string | null;
		archives: { name: string; size: number; created: string }[];
		files_outside: boolean;
	};

	let st = $state<State | null>(null);
	let error = $state('');

	const load = async () => (st = await get<State>('/backups'));
	load().catch((e: ApiError) => (error = e.message));
	const poll = setInterval(() => st?.running && load().catch(() => {}), 1500);
	onDestroy(() => clearInterval(poll));

	const schedules: { value: Schedule; label: string }[] = [
		{ value: 'off', label: 'Off' },
		{ value: 'daily', label: 'Daily' },
		{ value: 'weekly', label: 'Weekly' }
	];

	async function save(change: Partial<Pick<State, 'schedule' | 'hour' | 'keep'>>) {
		error = '';
		try {
			st = await put<State>('/backups', { schedule: st!.schedule, hour: st!.hour, keep: st!.keep, ...change });
		} catch (e) {
			error = (e as ApiError).message;
			await load();
		}
	}

	async function keep(n: number) {
		const extra = st!.archives.length - n;
		if (extra > 0 && !window.confirm(`Keep only the last ${n}? ${extra} older backup(s) will be deleted now.`)) {
			await load();
			return;
		}
		await save({ keep: n });
	}

	async function now() {
		error = '';
		try {
			st = await post<State>('/backups/run');
		} catch (e) {
			error = (e as ApiError).message;
		}
	}

	const when = (s: string) =>
		new Date(s).toLocaleString('en-GB', { day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit' });
	const hh = (h: number) => String(h).padStart(2, '0') + ':00';
	const cap = (s: string) => s && s[0].toUpperCase() + s.slice(1);
</script>

<svelte:head><title>Backups — Nitka</title></svelte:head>

{#if st}
	<div class="top">
		<p>
			{#if st.running}
				Making a backup…
			{:else if st.last_at}
				Last backup {when(st.last_at)}, {formatSize(st.last_size)}.
			{:else}
				No backups yet.
			{/if}
		</p>
		<button class="primary" onclick={now} disabled={st.running}>Back up now</button>
	</div>
	{#if st.last_error && !st.running}
		<div class="failed">
			<p>The backup of {when(st.failed_at!)} failed{st.schedule !== 'off' ? '; it is tried again in an hour' : ''}.</p>
			<p class="msg">{st.last_error}</p>
		</div>
	{/if}

	<div class="settings">
		<div class="row">
			<span class="label">Automatic</span>
			<Segmented options={schedules} value={st.schedule} label="Automatic backups" onchange={(v) => save({ schedule: v })} />
			{#if st.schedule !== 'off'}
				<span class="muted">at</span>
				<select value={st.hour} aria-label="Hour" onchange={(e) => save({ hour: Number(e.currentTarget.value) })}>
					{#each Array.from({ length: 24 }, (_, h) => h) as h (h)}<option value={h}>{hh(h)}</option>{/each}
				</select>
				<span class="muted small">server time{st.zone ? ` (${st.zone})` : ''}</span>
			{/if}
		</div>
		<div class="row">
			<span class="label">Keep</span>
			<input type="number" min="1" max="365" class="keep" aria-label="Backups to keep" value={st.keep} onchange={(e) => keep(Number(e.currentTarget.value))} />
			<span class="muted">last backups, older ones are deleted</span>
		</div>
		{#if st.next_at && !st.running}<p class="muted small">Next backup {when(st.next_at)}.</p>{/if}
	</div>
	{#if error}<p class="error">{cap(error)}</p>{/if}

	<div class="note">
		<p>
			Backups are saved on the server in <code>{st.dir}</code>. Copy them to another place from time to time: a backup on
			the same disk is lost with the disk.
		</p>
		<p>
			Each backup holds the whole wiki — pages, history, people and their password hashes, files, and the key that opens
			the saved git token and S3 keys. Keep the copies where strangers cannot read them.
		</p>
		{#if st.files_outside}<p>Files in the external S3 are not in the backups: that storage keeps them itself.</p>{/if}
		<p>To restore, stop the wiki and run <code>nitka restore &lt;backup&gt;</code>; the README shows how.</p>
	</div>

	{#if st.archives.length}
		<ul>
			{#each st.archives as a (a.name)}
				<li>
					<span>{when(a.created)}</span>
					<code class="muted small">{a.name}</code>
					<span class="muted small size">{formatSize(a.size)}</span>
				</li>
			{/each}
		</ul>
	{/if}
{:else if error}
	<p class="error">{cap(error)}</p>
{/if}

<style>
	.top {
		display: flex;
		align-items: center;
		gap: 1rem;
		margin-bottom: 1.2rem;
	}

	.top p {
		margin: 0;
	}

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

	.msg {
		font-family: var(--mono, monospace);
		font-size: 0.8rem;
		word-break: break-word;
	}

	.settings {
		display: flex;
		flex-direction: column;
		gap: 0.7rem;
		font-size: 0.9rem;
	}

	.settings p {
		margin: 0;
	}

	.row {
		display: flex;
		align-items: center;
		flex-wrap: wrap;
		gap: 0.5rem;
	}

	.label {
		width: 5.5rem;
	}

	.size {
		margin-left: auto;
	}

	.keep {
		width: 5rem;
	}

	.small {
		font-size: 0.8rem;
	}

	.error {
		color: var(--accent);
	}

	.note {
		margin-top: 2rem;
		max-width: 40rem;
		font-size: 0.85rem;
		color: var(--muted);
	}

	.note p {
		margin: 0 0 0.5rem;
	}

	ul {
		list-style: none;
		margin: 1.2rem 0 0;
		padding: 0;
		max-width: 40rem;
	}

	li {
		display: flex;
		align-items: baseline;
		gap: 1rem;
		padding: 0.4rem 0;
		border-bottom: 1px solid var(--line);
		font-size: 0.85rem;
	}
</style>
