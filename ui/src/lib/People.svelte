<script lang="ts">
	import { get, post, type Invite, type Member, type Role } from './api';
	import { loadSession, session } from './session.svelte';
	import Check from 'phosphor-svelte/lib/CheckIcon';
	import Copy from 'phosphor-svelte/lib/CopyIcon';
	import LockKey from 'phosphor-svelte/lib/LockKeyIcon';
	import Plus from 'phosphor-svelte/lib/PlusIcon';
	import ShieldCheck from 'phosphor-svelte/lib/ShieldCheckIcon';
	import ShieldSlash from 'phosphor-svelte/lib/ShieldSlashIcon';
	import Trash from 'phosphor-svelte/lib/TrashIcon';
	import UserMinus from 'phosphor-svelte/lib/UserMinusIcon';

	let members = $state<Member[]>([]);
	let invites = $state<Invite[]>([]);
	let required = $state(false);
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
		const [m, i, r] = await Promise.all([
			get<{ members: Member[] }>('/members'),
			get<{ invites: Invite[] }>('/invites'),
			get<{ required: boolean }>('/settings/2fa')
		]);
		members = m.members;
		invites = i.invites;
		required = r.required;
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

	function resetTwoFactor(m: Member) {
		if (!confirm(`Turn off two-factor sign-in for ${m.login}? They can turn it on again.`)) return;
		act(() => post(`/members/${m.id}/reset-2fa`));
	}

	const without = $derived(members.filter((m) => !m.two_factor).length);

	function require(on: boolean) {
		if (on && without && !confirm(`Members without two-factor sign-in (${without}) will see only its setup until they turn it on.`)) {
			load();
			return;
		}
		act(() => post('/settings/2fa', { required: on }));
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
						{m.login}{#if m.two_factor}<span class="shield" title="Two-factor sign-in on"><ShieldCheck size={14} /></span>{/if}{#if m.login === me}<span class="muted you">(you)</span>{/if}
						{#if m.name || m.job}<span class="muted small who">{[m.name, m.job].filter(Boolean).join(' · ')}</span>{/if}
					</span>
					<span class="muted small">{m.pages ? `${m.pages} ${m.pages === 1 ? 'page' : 'pages'}` : ''}</span>
					<select value={m.role} aria-label="Role of {m.login}" onchange={(e) => setRole(m, e.currentTarget.value as Role)}>
						{#each roles as r (r)}<option value={r}>{r}</option>{/each}
					</select>
					<button class="row-action" title="Password reset link, valid 24 hours" aria-label="Password link for {m.login}" onclick={() => reset(m)}><LockKey size={16} /></button>
					<button
						class="row-action"
						disabled={!m.two_factor || m.login === me}
						title={m.login === me ? 'Turn it off in your settings' : m.two_factor ? 'Turn off two-factor sign-in' : 'Two-factor sign-in is off'}
						aria-label="Turn off two-factor sign-in for {m.login}"
						onclick={() => resetTwoFactor(m)}><ShieldSlash size={16} /></button
					>
					<button class="row-action danger" disabled={m.login === me} title={m.login === me ? 'You cannot remove yourself' : 'Remove'} aria-label="Remove {m.login}" onclick={() => remove(m)}><UserMinus size={16} /></button>
				</div>
				{#if fresh?.for === m.login}{@render link(`It lets ${m.login} set a new password once, within 24 hours.`)}{/if}
			</li>
		{/each}
	</ul>

	<h3>Invite</h3>
	<div class="add-row">
		<select bind:value={role} aria-label="Role of the new member">
			{#each roles as r (r)}<option value={r}>{r} — {roleHint[r]}</option>{/each}
		</select>
		<button title="Create invite link" aria-label="Create invite link" onclick={invite}><Plus size={16} /></button>
	</div>
	{#if fresh?.for === 'invite'}{@render link('It works once, within 7 days. No email is sent.')}{/if}

	{#if invites.length}
		<ul class="rows">
			{#each invites as i (i.id)}
				<li>
					<div class="row">
						<span class="login muted">Invite as {i.role}</span>
						<span class="muted small">created {date(i.created)}, expires {date(i.expires)}</span>
						<button class="row-action danger" title="Revoke" aria-label="Revoke the invite" onclick={() => revoke(i)}><Trash size={16} /></button>
					</div>
				</li>
			{/each}
		</ul>
	{/if}

	<h3>Two-factor sign-in</h3>
	<div class="add-row">
		{#key required}
			<select
				value={required ? 'on' : 'off'}
				disabled={!session.user?.two_factor && !required}
				aria-label="Two-factor sign-in"
				onchange={(e) => require(e.currentTarget.value === 'on')}
			>
				<option value="off">Optional</option>
				<option value="on">Required</option>
			</select>
		{/key}
	</div>
	{#if !session.user?.two_factor}
		<p class="muted small note">Turn it on for yourself first, in <a href="/settings/security">Security</a>.</p>
	{:else if required && without}
		<p class="muted small note">{without} {without === 1 ? 'member has' : 'members have'} it off.</p>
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

	.shield {
		display: inline-flex;
		margin-left: 0.3em;
		vertical-align: -0.1em;
		color: var(--muted);
	}

	.note {
		margin: 0.4rem 0 0;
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

	.row select {
		font-size: 0.8rem;
		padding-top: 0.1rem;
		padding-bottom: 0.1rem;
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
