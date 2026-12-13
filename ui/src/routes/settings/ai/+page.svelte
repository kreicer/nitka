<script lang="ts">
	import { get, post, type ApiKey } from '#lib/api.ts';
	import Segmented from '#lib/Segmented.svelte';
	import { session } from '#lib/session.svelte.ts';
	import ArrowsClockwise from 'phosphor-svelte/lib/ArrowsClockwiseIcon';
	import Check from 'phosphor-svelte/lib/CheckIcon';
	import Copy from 'phosphor-svelte/lib/CopyIcon';
	import Eye from 'phosphor-svelte/lib/EyeIcon';
	import Pencil from 'phosphor-svelte/lib/PencilSimpleIcon';
	import Plus from 'phosphor-svelte/lib/PlusIcon';
	import Trash from 'phosphor-svelte/lib/TrashIcon';

	let keys = $state<ApiKey[]>([]);
	// The key just made or rotated: its token is shown once.
	let fresh = $state<{ name: string; token: string } | null>(null);
	let error = $state('');
	let copied = $state('');
	let client = $state<'cursor' | 'claude' | 'other'>('cursor');
	let access = $state<'read' | 'write'>('read');
	const mayWrite = $derived(session.user?.role !== 'reader');
	// The key being renamed and the name typed so far.
	let renaming = $state<number | null>(null);
	let newName = $state('');

	const url = `${location.origin}/mcp`;
	const shown = $derived(fresh?.token || '<your key>');
	const snippet = $derived(
		{
			cursor: JSON.stringify({ mcpServers: { nitka: { url, headers: { Authorization: `Bearer ${shown}` } } } }, null, 2),
			claude: `claude mcp add --transport http nitka ${url} \\\n  --header "Authorization: Bearer ${shown}"`,
			other: `Transport:  Streamable HTTP\nURL:        ${url}\nHeader:     Authorization: Bearer ${shown}`
		}[client]
	);
	const clients: { value: typeof client; label: string }[] = [
		{ value: 'cursor', label: 'Cursor' },
		{ value: 'claude', label: 'Claude Code' },
		{ value: 'other', label: 'Other' }
	];

	async function load() {
		keys = (await get<{ keys: ApiKey[] }>('/keys')).keys;
	}
	load();

	async function act(fn: () => Promise<unknown>) {
		error = '';
		try {
			await fn();
		} catch (err) {
			error = cap((err as Error).message);
		}
		await load();
	}

	const create = () =>
		act(async () => {
			const r = await post<{ key: ApiKey; token: string }>('/keys', { can_write: mayWrite && access === 'write' });
			fresh = { name: r.key.name, token: r.token };
		});

	function rotate(k: ApiKey) {
		if (!confirm(`Rotate “${k.name}”? The current key stops working.`)) return;
		act(async () => {
			const r = await post<{ token: string }>(`/keys/${k.id}/rotate`);
			fresh = { name: k.name, token: r.token };
		});
	}

	function revoke(k: ApiKey) {
		if (!confirm(`Revoke “${k.name}”? Agents using it lose access.`)) return;
		act(async () => {
			await post(`/keys/${k.id}/delete`);
			if (fresh?.name === k.name) fresh = null;
		});
	}

	function startRename(k: ApiKey) {
		renaming = k.id;
		newName = k.name;
	}

	function rename(k: ApiKey) {
		const name = newName.trim();
		renaming = null;
		if (!name || name === k.name) return;
		act(() => post(`/keys/${k.id}/rename`, { name }));
	}

	function renameKey(e: KeyboardEvent, k: ApiKey) {
		if (e.key === 'Enter') rename(k);
		if (e.key === 'Escape') renaming = null;
	}

	async function copy(text: string) {
		await navigator.clipboard.writeText(text);
		copied = text;
		setTimeout(() => copied === text && (copied = ''), 1500);
	}

	const cap = (s: string) => s[0].toUpperCase() + s.slice(1);
	const date = (s: string) => new Date(s).toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric' });
	const focus = (el: HTMLInputElement) => el.select();
</script>

<svelte:head><title>AI agents — Nitka</title></svelte:head>

{#snippet copyable(text: string, label: string)}
	<button class="copy" title="Copy" aria-label={label} onclick={() => copy(text)}>
		{#if copied === text}<Check size={16} />{:else}<Copy size={16} />{/if}
	</button>
{/snippet}

{#if keys.length}
	<ul class="keys">
		{#each keys as k (k.id)}
			<li>
				<span class="access muted" title={k.can_write ? 'Write' : 'Read'}>
					{#if k.can_write}<Pencil size={16} />{:else}<Eye size={16} />{/if}
				</span>
				{#if renaming === k.id}
					<input class="kname" bind:value={newName} maxlength="64" aria-label="Key name" use:focus onblur={() => rename(k)} onkeydown={(e) => renameKey(e, k)} />
				{:else}
					<button class="kname" title="Rename" onclick={() => startRename(k)}>{k.name}</button>
				{/if}
				<span class="muted small">created {date(k.created)} · {k.last_used ? `last used ${date(k.last_used)}` : 'never used'}</span>
				<button class="row-action" title="Rotate" aria-label="Rotate {k.name}" onclick={() => rotate(k)}><ArrowsClockwise size={16} /></button>
				<button class="row-action danger" title="Revoke" aria-label="Revoke {k.name}" onclick={() => revoke(k)}><Trash size={16} /></button>
			</li>
		{/each}
	</ul>
{/if}

<div class="create">
	<div class="add-row">
		<select bind:value={access} aria-label="Access of the new key">
			<option value="read">Read — searches and reads pages</option>
			{#if mayWrite}<option value="write">Write — also changes pages, as drafts unless asked to publish</option>{/if}
		</select>
		<button title="Create key" aria-label="Create key" onclick={create}><Plus size={16} /></button>
	</div>
	<p class="muted small">
		A key lets an AI assistant such as Cursor or Claude work with the wiki as you; the history marks its changes. Click a key name to rename it after where it is used.
	</p>
	{#if error}<p class="error">{error}</p>{/if}
</div>

{#if fresh}
	<div class="new">
		<p><strong>Copy the key “{fresh.name}” now.</strong> It is shown only once.</p>
		<div class="line"><code>{fresh.token}</code>{@render copyable(fresh.token, 'Copy the key')}</div>
	</div>
{/if}

<div class="connect">
	<Segmented options={clients} value={client} label="Assistant" onchange={(c) => (client = c)} />
	<p class="muted small">
		{#if client === 'cursor'}
			Add this to <code>.cursor/mcp.json</code> in a project, or to <code>~/.cursor/mcp.json</code> for every project.
		{:else if client === 'claude'}
			Run this in a terminal.
		{:else}
			Any assistant that supports remote MCP servers: add a server with these settings.
		{/if}
		{#if !fresh}Replace <code>&lt;your key&gt;</code> with a key created above.{/if}
	</p>
	<div class="snippet"><pre>{snippet}</pre>{@render copyable(snippet, 'Copy the settings')}</div>
</div>

<style>
	.keys {
		list-style: none;
		padding: 0;
		margin: 0 0 1.2rem;
	}

	.keys li {
		display: flex;
		align-items: center;
		gap: 0.6rem;
		padding: 0.5rem 0.2rem;
		border-bottom: 1px solid var(--line);
	}

	.kname {
		flex: 1;
		min-width: 0;
		font-size: 0.9rem;
	}

	button.kname {
		border: none;
		padding: 0.15rem 0;
		background: none;
		text-align: left;
		cursor: text;
	}

	button.kname:hover {
		text-decoration: underline dotted var(--muted);
	}

	input.kname {
		padding: 0.15rem 0.4rem;
	}

	.small {
		font-size: 0.85rem;
	}

	.access {
		display: inline-flex;
	}

	.create {
		display: flex;
		flex-direction: column;
		gap: 0.4rem;
	}

	.create p {
		margin: 0;
	}

	.error {
		color: var(--accent);
	}

	.new {
		margin-top: 0.8rem;
		padding: 0.75rem 1rem;
		background: var(--warn-bg);
		border: 1px solid var(--warn-line);
		border-radius: var(--radius);
	}

	.new p {
		margin: 0 0 0.4rem;
	}

	.line,
	.snippet {
		display: flex;
		align-items: flex-start;
		gap: 0.4rem;
	}

	.line code {
		word-break: break-all;
	}

	.connect {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
		margin-top: 2rem;
	}

	.connect p {
		margin: 0;
	}

	.snippet pre {
		flex: 1;
		margin: 0;
		padding: 0.75rem 1rem;
		background: var(--soft);
		border-radius: var(--radius);
		overflow-x: auto;
		font-size: 0.85rem;
	}

	.copy {
		display: inline-flex;
		border: none;
		padding: 0.3rem;
		color: var(--muted);
	}

	.copy:hover {
		color: var(--fg);
		background: var(--soft);
	}
</style>
