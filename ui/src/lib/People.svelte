<script lang="ts">
	import { get, post, type Invite, type Member, type Role } from './api';
	import { loadSession, session } from './session.svelte';
	import Check from 'phosphor-svelte/lib/CheckIcon';
	import Copy from 'phosphor-svelte/lib/CopyIcon';

	let members = $state<Member[]>([]);
	let invites = $state<Invite[]>([]);
	let role = $state<Role>('editor');
	// The one link just made: shown once, under the button or the member.
	let fresh = $state<{ for: string; url: string } | null>(null);
	let error = $state('');
	let copied = $state(false);

	const roles: Role[] = ['reader', 'editor', 'admin'];
	const roleHint: Record<Role, string> = {
		reader: 'reads pages',
		editor: 'reads and writes pages',
		admin: 'writes pages, manages people and settings'
	};
	const me = $derived(session.user!.login);

	async function load() {
		const [m, i] = await Promise.all([get<{ members: Member[] }>('/members'), get<{ invites: Invite[] }>('/invites')]);
		members = m.members;
		invites = i.invites;
	}
	load();

	async function act(fn: () => Promise<unknown>) {
		error = '';
		try {
			await fn();
		} catch (e) {
			error = (e as Error).message;
		}
		await load();
	}

	const invite = () =>
		act(async () => {
			const r = await post<{ path: string }>('/invites', { role });
			fresh = { for: 'invite', url: location.origin + r.path };
		});

	const setRole = (m: Member, r: Role) =>
		act(async () => {
			await post(`/members/${m.id}/role`, { role: r });
			if (m.login === me) await loadSession();
		});

	const reset = (m: Member) =>
		act(async () => {
			const r = await post<{ path: string }>(`/members/${m.id}/reset`);
			fresh = { for: m.login, url: location.origin + r.path };
		});

	function remove(m: Member) {
		const pages = m.pages ? ` Their ${m.pages === 1 ? 'page' : `${m.pages} pages`} will be handed to you.` : '';
		if (!confirm(`Remove ${m.login} from the wiki?${pages} Their edits stay in the history.`)) return;
		act(() => post(`/members/${m.id}/delete`));
	}

	const revoke = (i: Invite) => act(() => post(`/invites/${i.id}/delete`));

	async function copy(text: string) {
		await navigator.clipboard.writeText(text);
		copied = true;
		setTimeout(() => (copied = false), 1500);
	}

	const date = (s: string) => new Date(s).toLocaleDateString('en-GB', { day: 'numeric', month: 'short' });
</script>

{#snippet link(note: string)}
	<div class="fresh">
		<p><strong>Send this link yourself.</strong> {note}</p>
		<div class="line">
			<code>{fresh!.url}</code>
			<button class="copy" title="Copy" aria-label="Copy the link" onclick={() => copy(fresh!.url)}>
				{#if copied}<Check size={16} />{:else}<Copy size={16} />{/if}
			</button>
		</div>
	</div>
{/snippet}

<section>
	{#if error}<p class="error">{error[0].toUpperCase() + error.slice(1)}</p>{/if}

	<ul class="rows">
		{#each members as m (m.id)}
			<li>
				<div class="row">
					<span class="login">
						{m.login}{#if m.login === me}<span class="muted you">(you)</span>{/if}
						{#if m.name || m.job}<span class="muted small who">{[m.name, m.job].filter(Boolean).join(' · ')}</span>{/if}
					</span>
					<span class="muted small">{m.pages ? `${m.pages} ${m.pages === 1 ? 'page' : 'pages'}` : ''}</span>
					<select value={m.role} aria-label="Role of {m.login}" onchange={(e) => setRole(m, e.currentTarget.value as Role)}>
						{#each roles as r (r)}<option value={r}>{r}</option>{/each}
					</select>
					<button class="small" title="A one-time link to set a new password, valid for 24 hours" onclick={() => reset(m)}>Password link</button>
					<button class="small danger" disabled={m.login === me} title={m.login === me ? 'You cannot remove yourself' : ''} onclick={() => remove(m)}>Remove</button>
				</div>
				{#if fresh?.for === m.login}{@render link(`It lets ${m.login} set a new password once, within 24 hours.`)}{/if}
			</li>
		{/each}
	</ul>

	<h3>Invite</h3>
	<div class="invite">
		<select bind:value={role} aria-label="Role of the new member">
			{#each roles as r (r)}<option value={r}>{r} — {roleHint[r]}</option>{/each}
		</select>
		<button onclick={invite}>Create invite link</button>
	</div>
	{#if fresh?.for === 'invite'}{@render link('It works once, within 7 days. No email is sent.')}{/if}

	{#if invites.length}
		<ul class="rows">
			{#each invites as i (i.id)}
				<li>
					<div class="row">
						<span class="login muted">Invite as {i.role}</span>
						<span class="muted small">created {date(i.created)}, expires {date(i.expires)}</span>
						<button class="small" onclick={() => revoke(i)}>Revoke</button>
					</div>
				</li>
			{/each}
		</ul>
	{/if}
</section>

<style>
	h3 {
		font-size: 1rem;
		margin: 1.6rem 0 0.6rem;
	}

	.rows {
		list-style: none;
		padding: 0;
		margin: 0;
	}

	.rows li {
		border-bottom: 1px solid var(--line);
	}

	.row {
		display: flex;
		align-items: center;
		gap: 0.6rem;
		padding: 0.45rem 0.2rem;
	}

	.login {
		flex: 1;
	}

	.you {
		margin-left: 0.35em;
	}

	.who {
		display: block;
	}

	.small {
		font-size: 0.85rem;
	}

	button.small,
	.row select {
		font-size: 0.8rem;
		padding-top: 0.1rem;
		padding-bottom: 0.1rem;
	}

	button.small {
		padding-left: 0.5rem;
		padding-right: 0.5rem;
	}

	.danger:not(:disabled) {
		color: var(--accent);
	}

	.invite {
		display: flex;
		gap: 0.5rem;
	}

	.invite select {
		flex: 1;
	}

	.fresh {
		margin: 0.4rem 0 0.8rem;
		padding: 0.75rem 1rem;
		background: var(--warn-bg);
		border: 1px solid var(--warn-line);
		border-radius: var(--radius);
	}

	.fresh p {
		margin: 0 0 0.4rem;
	}

	.line {
		display: flex;
		align-items: flex-start;
		gap: 0.4rem;
	}

	.line code {
		word-break: break-all;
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

	.error {
		color: var(--accent);
	}
</style>
