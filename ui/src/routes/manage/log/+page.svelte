<script lang="ts">
	import { get, put, type ApiError, type Member } from '#lib/api.ts';

	type Entry = { id: number; at: string; actor: string; action: string; target: string; detail: string; ip: string };

	let entries = $state<Entry[]>([]);
	let more = $state(false);
	// Days the log is kept; null keeps it forever.
	let days = $state<number | null>(null);
	let who = $state('');
	let logins = $state<string[]>([]);
	let loaded = $state(false);
	let error = $state('');

	async function load(append = false) {
		const q = new URLSearchParams();
		if (who) q.set('who', who);
		if (append && entries.length) q.set('before', String(entries[entries.length - 1].id));
		const r = await get<{ entries: Entry[]; more: boolean; days: number | null }>('/audit?' + q);
		entries = append ? [...entries, ...r.entries] : r.entries;
		more = r.more;
		days = r.days;
		loaded = true;
	}
	load().catch((e: ApiError) => (error = e.message));
	get<{ members: Member[] }>('/members').then((r) => (logins = r.members.map((m) => m.login).sort()));

	async function keep(d: number | null) {
		error = '';
		try {
			await put('/audit/settings', { days: d });
			await load();
		} catch (e) {
			error = (e as ApiError).message;
		}
	}

	function filter(login: string) {
		who = login;
		load().catch((e: ApiError) => (error = e.message));
	}

	const at = (s: string) => new Date(s).toLocaleString('sv-SE', { dateStyle: 'short', timeStyle: 'short' });

	function what(e: Entry): string {
		const t = e.target;
		switch (e.action) {
			case 'member.join':
				return `joined as ${e.detail}`;
			case 'member.role':
				return `changed the role of ${t}: ${e.detail}`;
			case 'member.remove':
				return `removed ${t}`;
			case 'member.password_link':
				return `made a password link for ${t}`;
			case 'member.reset_2fa':
				return `turned off two-factor sign-in for ${t}`;
			case 'invite.create':
				return `made an invite as ${e.detail}`;
			case 'invite.revoke':
				return 'revoked an invite';
			case 'account.login':
				return `changed the login from ${e.detail}`;
			case 'account.password':
				return 'changed the password';
			case 'account.password_reset':
				return 'set a new password by a link';
			case 'account.2fa_on':
				return 'turned on two-factor sign-in';
			case 'account.2fa_off':
				return 'turned off two-factor sign-in';
			case 'account.backup_codes':
				return 'made new backup codes';
			case 'key.create':
				return `made the ${e.detail} key ${t}`;
			case 'key.rotate':
				return `rotated the key ${t}`;
			case 'key.revoke':
				return `revoked the key ${t}`;
			case 'sign_in.locked':
				return `sign-in of ${t} locked after failed attempts`;
			case 'sign_in.locked_ip':
				return 'sign-in from this address locked after failed attempts';
			case 'settings.2fa':
				return `made two-factor sign-in ${e.detail}`;
			case 'settings.files':
				return e.detail === 'off' ? 'turned off deleting unused files' : `set unused files to be deleted after ${e.detail} days`;
			case 'files.delete_unused':
				return `deleted ${e.detail} unused ${e.detail === '1' ? 'file' : 'files'}`;
			case 'file.delete':
				return `deleted the file ${t}`;
			case 'storage.set':
				return `set the external storage ${t}`;
			case 'storage.forget':
				return 'removed the external storage';
			case 'storage.move':
				return `started moving files to the ${e.detail === 'builtin' ? 'built-in' : 'external'} storage`;
			case 'git.set':
				return `set the git remote ${t}`;
			case 'git.off':
				return 'turned off sending to git';
			case 'git.key':
				return 'made a new SSH key for git';
			case 'backups.set':
				return `set backups: ${e.detail}`;
			case 'backups.run':
				return 'started a backup';
			case 'settings.public':
				return e.detail === 'anyone' ? 'opened the wiki to everyone' : 'closed the wiki to members only';
			case 'log.keep':
				return e.detail === 'forever' ? 'set the log to be kept forever' : `set the log to be kept ${e.detail} days`;
		}
		return [e.action, t, e.detail].filter(Boolean).join(' ');
	}
</script>

<svelte:head><title>Log — Nitka</title></svelte:head>

{#if error}<p class="error">{error[0].toUpperCase() + error.slice(1)}</p>{/if}

{#if loaded}
	<div class="bar">
		<form class="keep" onsubmit={(e) => (e.preventDefault(), keep(days))}>
			<label>
				<input type="checkbox" checked={days !== null} onchange={(e) => keep(e.currentTarget.checked ? 365 : null)} />
				Delete entries older than
			</label>
			<input type="number" min="1" max="3650" class="days" value={days ?? 365} disabled={days === null} onchange={(e) => keep(Number(e.currentTarget.value))} />
			<span class="muted">days</span>
		</form>
		<select value={who} aria-label="Whose actions" onchange={(e) => filter(e.currentTarget.value)}>
			<option value="">Everyone</option>
			{#each logins as l (l)}<option value={l}>{l}</option>{/each}
		</select>
	</div>

	{#if entries.length}
		<ul>
			{#each entries as e (e.id)}
				<li>
					<span class="at muted">{at(e.at)}</span>
					<span class="what">{#if e.actor}<strong>{e.actor}</strong>{' '}{/if}{what(e)}{#if e.detail === 'command line'}<span class="muted"> · command line</span>{/if}</span>
					<span class="ip muted" title="IP address">{e.ip}</span>
				</li>
			{/each}
		</ul>
		{#if more}<button class="more" onclick={() => load(true)}>Show more</button>{/if}
	{:else}
		<p class="muted">Nothing yet.</p>
	{/if}
{/if}

<style>
	.error {
		color: var(--accent);
	}

	.bar {
		display: flex;
		align-items: center;
		justify-content: space-between;
		flex-wrap: wrap;
		gap: 0.6rem;
		margin-bottom: 1rem;
	}

	.keep {
		display: flex;
		align-items: center;
		flex-wrap: wrap;
		gap: 0.5rem;
		font-size: 0.9rem;
	}

	.keep label {
		display: flex;
		align-items: center;
		gap: 0.4rem;
	}

	.days {
		width: 5rem;
	}

	.bar select {
		font-size: 0.9rem;
	}

	ul {
		list-style: none;
		margin: 0;
		padding: 0;
	}

	li {
		display: flex;
		align-items: baseline;
		gap: 0.8rem;
		padding: 0.4rem 0.2rem;
		border-bottom: 1px solid var(--line);
		font-size: 0.9rem;
	}

	.at {
		flex: none;
		font-variant-numeric: tabular-nums;
	}

	.what {
		flex: 1;
		min-width: 0;
		overflow-wrap: anywhere;
	}

	strong {
		font-weight: 600;
	}

	.ip {
		flex: none;
		font-size: 0.8rem;
		font-variant-numeric: tabular-nums;
	}

	.more {
		margin-top: 0.8rem;
		font-size: 0.85rem;
	}
</style>
