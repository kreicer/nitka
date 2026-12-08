<script lang="ts">
	import { formatSize, get, post, put, type ApiError, type FileInfo } from '#lib/api.ts';
	import FileText from 'phosphor-svelte/lib/FileTextIcon';

	let files = $state<FileInfo[]>([]);
	let total = $state(0);
	// Days an unused file is kept before it is deleted; null means never.
	let ttl = $state<number | null>(null);
	let loaded = $state(false);
	let error = $state('');

	async function load() {
		const r = await get<{ files: FileInfo[]; total: number; ttl_days: number | null }>('/files');
		files = r.files;
		total = r.total;
		ttl = r.ttl_days;
		loaded = true;
	}
	load().catch((e: ApiError) => (error = e.message));

	// A file no page, draft or conflict uses is an orphan.
	const orphans = $derived(files.filter((f) => f.unused_since));
	const used = $derived(files.filter((f) => !f.unused_since));

	const date = (s: string) => new Date(s).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' });
	const deletedOn = (since: string, days: number) => date(new Date(new Date(since).getTime() + days * 864e5).toISOString());

	async function saveTTL(days: number | null) {
		error = '';
		try {
			await put('/files/settings', { ttl_days: days });
			ttl = days;
			await load();
		} catch (e) {
			error = (e as ApiError).message;
		}
	}

	async function removeOne(f: FileInfo) {
		const where = f.pages.length ? ` It will also be removed from ${f.pages.map((p) => `“${p.title}”`).join(', ')}.` : '';
		if (!confirm(`Delete “${f.name}” now? This cannot be undone.${where}`)) return;
		try {
			await post(`/files/${f.id}/delete`);
			await load();
		} catch (e) {
			error = (e as ApiError).message;
		}
	}

	async function removeOrphans() {
		if (!confirm(`Delete ${orphans.length} unused file(s)? This cannot be undone.`)) return;
		try {
			await post('/files/delete-orphans');
			await load();
		} catch (e) {
			error = (e as ApiError).message;
		}
	}
</script>

<svelte:head><title>Files — Nitka</title></svelte:head>

{#if error}<p class="error">{error}</p>{/if}

{#if loaded}
	<form class="ttl" onsubmit={(e) => (e.preventDefault(), saveTTL(ttl))}>
		<label>
			<input type="checkbox" checked={ttl !== null} onchange={(e) => saveTTL(e.currentTarget.checked ? 30 : null)} />
			Delete unused files automatically after
		</label>
		<input type="number" min="1" max="3650" class="days" value={ttl ?? 30} disabled={ttl === null} onchange={(e) => saveTTL(Number(e.currentTarget.value))} />
		<span class="muted">days</span>
	</form>

	<h2>Used <span class="muted">{used.length}</span></h2>
	{#if used.length}
		<ul>
			{#each used as f (f.id)}
				{@render row(f)}
			{/each}
		</ul>
	{:else}
		<p class="muted">No files in use.</p>
	{/if}

	<h2>
		Unused <span class="muted">{orphans.length}</span>
		{#if orphans.length}<button class="danger" onclick={removeOrphans}>Delete all unused</button>{/if}
	</h2>
	{#if orphans.length}
		<ul>
			{#each orphans as f (f.id)}
				{@render row(f)}
			{/each}
		</ul>
	{:else}
		<p class="muted">Nothing unused.</p>
	{/if}

	<p class="small muted">{files.length} {files.length === 1 ? 'file' : 'files'}, {formatSize(total)}</p>
{/if}

{#snippet row(f: FileInfo)}
	<li>
		{#if f.image}
			<img class="thumb" src={f.url} alt="" loading="lazy" />
		{:else}
			<span class="thumb"><FileText size={20} /></span>
		{/if}
		<div class="about">
			<a href={f.url} target="_blank" rel="noopener">{f.name}</a>
			<span class="muted small">
				{formatSize(f.size)} · {f.uploaded_by || 'removed user'} · {date(f.created)} ·
				{#if f.pages.length}
					on {#each f.pages as p, i (p.id)}{i ? ', ' : ''}<a href="/p/{p.id}">{p.title}</a>{/each}
				{:else if f.unused_since}
					<span class="unused">no page{ttl !== null ? `, deleted on ${deletedOn(f.unused_since, ttl)}` : ''}</span>
				{:else}
					in a draft
				{/if}
			</span>
		</div>
		<button onclick={() => removeOne(f)}>Delete</button>
	</li>
{/snippet}

<style>
	.small {
		font-size: 0.85rem;
	}

	.error,
	.unused {
		color: var(--accent);
	}

	h2 {
		display: flex;
		align-items: center;
		gap: 0.6rem;
		font-size: 1.05rem;
		margin: 1.5rem 0 0.5rem;
	}

	h2 .muted {
		font-weight: normal;
	}

	h2 button {
		margin-left: auto;
		font-size: 0.85rem;
		font-weight: normal;
	}

	.ttl {
		display: flex;
		align-items: center;
		flex-wrap: wrap;
		gap: 0.5rem;
		font-size: 0.9rem;
	}

	.ttl label {
		display: flex;
		align-items: center;
		gap: 0.4rem;
	}

	.days {
		width: 5rem;
	}

	ul {
		list-style: none;
		margin: 0;
		padding: 0;
	}

	li {
		display: flex;
		align-items: center;
		gap: 0.7rem;
		padding: 0.45rem 0;
		border-bottom: 1px solid var(--line);
	}

	.thumb {
		flex: none;
		width: 2.2rem;
		height: 2.2rem;
		border-radius: 6px;
		object-fit: cover;
		background: var(--soft);
		display: inline-flex;
		align-items: center;
		justify-content: center;
		color: var(--muted);
	}

	.about {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
		line-height: 1.4;
	}

	.about > a {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	button {
		font-size: 0.85rem;
		padding: 0.2rem 0.7rem;
	}
</style>
