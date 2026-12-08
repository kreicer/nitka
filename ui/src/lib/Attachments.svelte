<script lang="ts">
	import { fileRefs, formatSize, get, post, type ApiError, type FileInfo } from './api';
	import { focus } from './focus';
	import FileText from 'phosphor-svelte/lib/FileTextIcon';
	import PencilSimple from 'phosphor-svelte/lib/PencilSimpleIcon';
	import Plus from 'phosphor-svelte/lib/PlusIcon';
	import X from 'phosphor-svelte/lib/XIcon';

	type EditorApi = { insertFile: (f: FileInfo) => void; removeFile: (url: string) => void };

	let {
		text,
		pageId,
		editor,
		canRename
	}: {
		// Markdown of the working copy or HTML of the read view.
		text: string;
		pageId: string;
		// Present while the page is open in the editor.
		editor?: EditorApi;
		canRename: boolean;
	} = $props();

	const ids = $derived(fileRefs(text));
	const key = $derived(ids.join(','));
	let found = $state<Record<string, FileInfo>>({});
	let loaded = $state('');
	let renaming = $state('');
	let stem = $state('');
	let error = $state('');

	$effect(() => {
		const q = key;
		if (!q) return;
		let stale = false;
		get<{ files: FileInfo[] }>('/files?ids=' + q).then((r) => {
			if (stale) return;
			found = Object.fromEntries(r.files.map((f) => [f.id, f]));
			loaded = q;
		});
		return () => (stale = true);
	});

	const ext = (name: string) => name.match(/\.[^.]+$/)?.[0] ?? '';
	const date = (s: string) => new Date(s).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' });

	function startRename(f: FileInfo) {
		error = '';
		renaming = f.id;
		stem = f.name.slice(0, f.name.length - ext(f.name).length);
	}

	async function rename(f: FileInfo) {
		const name = stem.trim() + ext(f.name);
		if (!stem.trim() || name === f.name) {
			renaming = '';
			return;
		}
		try {
			found[f.id] = await post<FileInfo>(`/files/${f.id}/rename`, { name });
			renaming = '';
		} catch (e) {
			error = (e as ApiError).message;
		}
	}
</script>

{#if ids.length}
	<!-- Working with the list does not switch the page into editing. -->
	<section class="files" aria-label="Attachments" onfocusin={(e) => e.stopPropagation()}>
		<h2>Attachments <span class="muted">{ids.length}</span></h2>
		<ul>
			{#each ids as id (id)}
				{@const f = found[id]}
				<li>
					{#if f}
						{#if f.image}
							<img class="thumb" src={f.url} alt="" loading="lazy" />
						{:else}
							<span class="thumb"><FileText size={20} /></span>
						{/if}
						<div class="about">
							{#if renaming === f.id}
								<form class="rename" onsubmit={(e) => (e.preventDefault(), rename(f))}>
									<input
										bind:value={stem}
										aria-label="File name"
										{@attach focus}
										onkeydown={(e) => e.key === 'Escape' && (renaming = '')}
									/><span class="muted">{ext(f.name)}</span>
									<button class="primary">Rename</button>
									<button type="button" onclick={() => (renaming = '')}>Cancel</button>
								</form>
								{#if error}<p class="error small">{error}</p>{/if}
							{:else}
								<a href={f.url} target={f.image || f.mime === 'application/pdf' ? '_blank' : undefined} rel="noopener">{f.name}</a>
							{/if}
							<span class="muted small">
								{formatSize(f.size)} · {f.uploaded_by || 'removed user'} · {date(f.created)}
								{#if f.pages.some((p) => p.id !== pageId)}
									· also on
									{#each f.pages.filter((p) => p.id !== pageId) as p, i (p.id)}{i ? ', ' : ' '}<a href="/p/{p.id}">{p.title}</a>{/each}
								{/if}
							</span>
						</div>
						<div class="actions">
							{#if editor}
								<button title="Insert at the cursor" onclick={() => editor.insertFile(f)}><Plus size={16} /></button>
							{/if}
							{#if canRename && renaming !== f.id}
								<button title="Rename (the name is shared by every page with this file)" onclick={() => startRename(f)}><PencilSimple size={16} /></button>
							{/if}
							{#if editor}
								<button title="Remove from this page" onclick={() => editor.removeFile(f.url)}><X size={16} /></button>
							{/if}
						</div>
					{:else if loaded === key}
						<span class="thumb"><FileText size={20} /></span>
						<div class="about"><span class="muted">This file was deleted</span></div>
						<div class="actions">
							{#if editor}
								<button title="Remove the link from this page" onclick={() => editor.removeFile('/files/' + id)}><X size={16} /></button>
							{/if}
						</div>
					{/if}
				</li>
			{/each}
		</ul>
	</section>
{/if}

<style>
	.files {
		margin-top: 2.5rem;
		border-top: 1px solid var(--line);
		padding-top: 0.8rem;
	}

	h2 {
		font-size: 0.9rem;
		margin: 0 0 0.4rem;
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
		padding: 0.3rem 0;
		min-height: 2.6rem;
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
		line-height: 1.35;
	}

	.about > a {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.small {
		font-size: 0.8rem;
	}

	.error {
		color: var(--accent);
		margin: 0.2rem 0 0;
	}

	.actions {
		display: flex;
		gap: 0.1rem;
	}

	.actions button {
		border: none;
		padding: 0.3rem;
		color: var(--muted);
		display: inline-flex;
	}

	.actions button:hover {
		color: var(--fg);
	}

	.rename {
		display: flex;
		align-items: center;
		gap: 0.3rem;
	}

	.rename input {
		flex: 1;
		min-width: 0;
		padding: 0.15rem 0.45rem;
	}

	.rename button {
		padding: 0.15rem 0.6rem;
		font-size: 0.85rem;
	}
</style>
