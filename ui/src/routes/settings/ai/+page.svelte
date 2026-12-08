<script lang="ts">
	import { get, post, type ApiKey } from '#lib/api.ts';
	import Rules from '#lib/Rules.svelte';
	import Segmented from '#lib/Segmented.svelte';
	import { keyNameRules, valid } from '#lib/rules.ts';
	import { session } from '#lib/session.svelte.ts';
	import Check from 'phosphor-svelte/lib/CheckIcon';
	import Copy from 'phosphor-svelte/lib/CopyIcon';
	import Plus from 'phosphor-svelte/lib/PlusIcon';

	let keys = $state<ApiKey[]>([]);
	let name = $state('');
	let token = $state('');
	let error = $state('');
	let copied = $state('');
	const nr = $derived(keyNameRules(name, keys.map((k) => k.name)));
	let client = $state<'cursor' | 'claude' | 'other'>('cursor');
	let access = $state<'read' | 'write'>('read');
	const mayWrite = $derived(session.user?.role !== 'reader');
	const canWrite = $derived(mayWrite && access === 'write');
	const accessOptions: { value: typeof access; label: string }[] = [
		{ value: 'read', label: 'Read' },
		{ value: 'write', label: 'Read and write' }
	];

	const url = `${location.origin}/mcp`;
	const shown = $derived(token || '<your key>');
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

	async function create(e: SubmitEvent) {
		e.preventDefault();
		error = '';
		try {
			const r = await post<{ key: ApiKey; token: string }>('/keys', { name, can_write: canWrite });
			token = r.token;
			name = '';
			await load();
		} catch (err) {
			error = cap((err as Error).message);
		}
	}

	async function revoke(k: ApiKey) {
		if (!confirm(`Revoke “${k.name}”? Agents using it lose access.`)) return;
		await post(`/keys/${k.id}/delete`);
		await load();
	}

	async function copy(text: string) {
		await navigator.clipboard.writeText(text);
		copied = text;
		setTimeout(() => copied === text && (copied = ''), 1500);
	}

	const cap = (s: string) => s[0].toUpperCase() + s.slice(1);
	const date = (s: string) => new Date(s).toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric' });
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
				<span class="kname">{k.name} <span class="muted small">· {k.can_write ? 'read and write' : 'read only'}</span></span>
				<span class="muted small">created {date(k.created)} · {k.last_used ? `last used ${date(k.last_used)}` : 'never used'}</span>
				<button class="revoke" onclick={() => revoke(k)}>Revoke</button>
			</li>
		{/each}
	</ul>
{/if}

<form class="form" onsubmit={create}>
	{#if mayWrite}
		<Segmented options={accessOptions} value={access} label="Access" onchange={(v) => (access = v)} />
	{/if}
	<Rules
		rules={nr}
		touched={name !== ''}
		below
		note={canWrite
			? 'A key lets an AI assistant such as Cursor or Claude search, read and change the wiki as you. Its changes go into drafts unless you ask it to publish, and the history shows them as made by the agent. Name the key after where it is used.'
			: 'A key lets an AI assistant such as Cursor or Claude search and read the wiki as you. It cannot change anything. Name the key after where it is used.'}
	>
		<span class="inline">
			<input bind:value={name} placeholder="New key, e.g. “Cursor on laptop”" aria-label="Key name" aria-invalid={name !== '' && !valid(nr)} />
			{#if name.trim()}
				<button type="submit" class="inline-action" title="Create key" aria-label="Create key" disabled={!valid(nr)}><Plus size={16} /></button>
			{/if}
		</span>
	</Rules>
	{#if error}<p class="error">{error}</p>{/if}
</form>

{#if token}
	<div class="new">
		<p><strong>Copy the key now.</strong> It is shown only once.</p>
		<div class="line"><code>{token}</code>{@render copyable(token, 'Copy the key')}</div>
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
		{#if !token}Replace <code>&lt;your key&gt;</code> with a key created above.{/if}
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
		font-size: 0.9rem;
	}

	.small {
		font-size: 0.85rem;
	}

	.revoke {
		font-size: 0.8rem;
		padding: 0.1rem 0.5rem;
	}

	.form {
		gap: 0.3rem;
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
