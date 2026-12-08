<script lang="ts">
	import Robot from 'phosphor-svelte/lib/RobotIcon';
	import { ApiError, get, post, type Change, type Commit } from './api';

	let { id, canRestore = false, onrestored }: { id: string; canRestore?: boolean; onrestored?: () => void } = $props();

	let commits = $state<Commit[] | null>(null);
	let error = $state('');
	let open = $state<Record<string, Change | 'loading'>>({});
	let showTech = $state(false);

	$effect(() => {
		get<{ commits: Commit[] }>(`/pages/${id}/history`)
			.then((r) => (commits = r.commits))
			.catch((e: ApiError) => (error = e.message));
	});

	async function toggle(hash: string) {
		if (open[hash]) {
			delete open[hash];
			return;
		}
		open[hash] = 'loading';
		open[hash] = await get<Change>(`/pages/${id}/changes/${hash}`);
	}

	const shown = $derived((commits ?? []).filter((c) => showTech || !c.technical));
	// The newest edit by a person is what the page is now.
	const current = $derived((commits ?? []).find((c) => !c.technical)?.hash);
	const when = (c: Commit) => new Date(c.time * 1000).toLocaleString('en-GB', { dateStyle: 'short', timeStyle: 'short' });

	let restoring = $state('');
	let restoreError = $state({ hash: '', message: '' });

	async function restore(c: Commit) {
		restoreError = { hash: '', message: '' };
		restoring = c.hash;
		try {
			const { plan, draft } = await get<{ plan: { missing_files: number; missing_pages: number }; draft: boolean }>(
				`/pages/${id}/restore/${c.hash}`
			);
			const lines = [`Restore the version by ${c.author} of ${when(c)}? It becomes the newest version; the history keeps all others.`];
			if (draft) lines.push('The unpublished draft of this page will be discarded.');
			if (plan.missing_files)
				lines.push(plan.missing_files === 1 ? '1 file of that version was deleted since and will not come back.' : `${plan.missing_files} files of that version were deleted since and will not come back.`);
			if (plan.missing_pages)
				lines.push(plan.missing_pages === 1 ? '1 related page of that version no longer exists.' : `${plan.missing_pages} related pages of that version no longer exist.`);
			if (!confirm(lines.join('\n\n'))) return;
			await post(`/pages/${id}/restore`, { commit: c.hash });
			onrestored?.();
		} catch (e) {
			restoreError = { hash: c.hash, message: (e as ApiError).message };
		} finally {
			restoring = '';
		}
	}
</script>

<div class="history">
	{#if error}
		<p class="muted">{error}</p>
	{:else if !commits}
		<p class="muted">Loading…</p>
	{:else}
		<div class="list">
			{#each shown as c (c.hash)}
				{@const ch = open[c.hash]}
				<div class="item">
					<button class="row" class:on={!!ch} onclick={() => toggle(c.hash)}>
						<span class="subject" class:muted={c.technical}>{c.subject}</span>
						<span class="muted when">
							{c.author}{#if c.agent}<span class="agent" title="Made by an AI agent with the key “{c.agent}”"><Robot size={14} /></span>{/if} · {when(c)}
						</span>
					</button>
					{#if ch === 'loading'}
						<p class="muted change">Loading…</p>
					{:else if ch}
						<div class="diff change">
							{#if ch.title_before !== ch.title_after}
								<p>Title: <del>{ch.title_before || '—'}</del> → <ins>{ch.title_after || '—'}</ins></p>
							{/if}
							{#if ch.fields.length}
								<p class="muted">Changed: {ch.fields.join(', ')}</p>
							{/if}
							<!-- Built on the server from escaped text with only <ins>, <del>, <br> and the gap mark. -->
							{#if ch.diff_html}{@html ch.diff_html}{:else}<span class="muted">Text unchanged</span>{/if}
						</div>
						{#if canRestore && !c.technical && c.hash !== current}
							<div class="change restore">
								<button disabled={!!restoring} onclick={() => restore(c)}>{restoring === c.hash ? 'Restoring…' : 'Restore this version'}</button>
								{#if restoreError.hash === c.hash}<span class="error">{restoreError.message}</span>{/if}
							</div>
						{/if}
					{/if}
				</div>
			{/each}
		</div>
		<label class="muted tech"><input type="checkbox" bind:checked={showTech} /> Show system commits</label>
	{/if}
</div>

<style>
	.agent {
		display: inline-flex;
		vertical-align: -2px;
		margin-left: 0.25rem;
	}

	.history {
		font-size: 0.9rem;
	}

	.list {
		max-height: min(60vh, 32rem);
		overflow: auto;
	}

	.row {
		width: 100%;
		display: flex;
		justify-content: space-between;
		align-items: baseline;
		gap: 1rem;
		text-align: left;
		border: none;
		padding: 0.4rem 0.5rem;
	}

	.row:hover,
	.row.on {
		background: var(--soft);
	}

	.subject {
		min-width: 0;
		overflow-wrap: anywhere;
	}

	.when {
		flex: none;
		font-size: 0.8rem;
	}

	.change {
		margin: 0.3rem 0.5rem 0.6rem;
	}

	.diff {
		padding: 0.5rem 0.7rem;
		border: 1px solid var(--line);
		border-radius: 6px;
		overflow-wrap: anywhere;
	}

	.diff p {
		margin: 0 0 0.4rem;
	}

	.restore {
		display: flex;
		align-items: center;
		gap: 0.6rem;
		margin-top: -0.2rem;
	}

	.restore button {
		padding: 0.2rem 0.7rem;
		font-size: 0.85rem;
	}

	.tech {
		display: flex;
		align-items: center;
		gap: 0.4rem;
		margin: 0.4rem 0.5rem 0.2rem;
		font-size: 0.8rem;
	}

	.tech input {
		width: auto;
		margin: 0;
	}
</style>
