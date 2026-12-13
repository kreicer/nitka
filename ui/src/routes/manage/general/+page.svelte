<script lang="ts">
	import { get, post, type ApiError } from '#lib/api.ts';
	import { session } from '#lib/session.svelte.ts';

	let open = $state<boolean | null>(null);
	let error = $state('');

	get<{ public: boolean }>('/settings/public')
		.then((r) => (open = r.public))
		.catch((e: ApiError) => (error = e.message));

	async function set(el: HTMLSelectElement) {
		const on = el.value === 'anyone';
		if (on && !confirm('Open the wiki to everyone? Anyone can read the published pages, and search engines index them.')) {
			el.value = 'members';
			return;
		}
		error = '';
		try {
			open = (await post<{ public: boolean }>('/settings/public', { public: on })).public;
			session.public = open;
		} catch (e) {
			error = (e as ApiError).message;
		}
	}
</script>

<svelte:head><title>General — Nitka</title></svelte:head>

<h3>Who can read</h3>
{#if open !== null}
	<div class="add-row">
		<select value={open ? 'anyone' : 'members'} aria-label="Who can read" onchange={(e) => set(e.currentTarget)}>
			<option value="members">Members</option>
			<option value="anyone">Anyone, without signing in</option>
		</select>
	</div>
	{#if open}<p class="muted small note">Drafts, history and members stay hidden.</p>{/if}
{/if}
{#if error}<p class="error">{error[0].toUpperCase() + error.slice(1)}</p>{/if}

<style>
	h3 {
		font-size: 1rem;
		margin: 0 0 0.6rem;
	}

	.small {
		font-size: 0.85rem;
	}

	.note {
		margin: 0.4rem 0 0;
	}

	.error {
		color: var(--accent);
	}
</style>
