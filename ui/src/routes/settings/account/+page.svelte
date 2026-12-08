<script lang="ts">
	import { post, type Profile } from '#lib/api.ts';
	import SaveButton from '#lib/SaveButton.svelte';
	import { session } from '#lib/session.svelte.ts';
	import { loadPeople, people } from '#lib/members.svelte.ts';

	type Key = keyof Profile;

	let profile = $state<Profile>({ name: '', job: '', about: '' });
	let saved = $state<Profile>({ name: '', job: '', about: '' });
	let done = $state<Key | ''>('');
	let error = $state<Partial<Record<Key, string>>>({});
	const changed = (k: Key) => profile[k].trim() !== saved[k];

	$effect(() => {
		loadPeople(true).then(() => {
			const m = people.byLogin[session.user!.login];
			if (m) profile = { ...(saved = { name: m.name, job: m.job, about: m.about }) };
		});
	});

	let timer: ReturnType<typeof setTimeout>;

	async function save(e: SubmitEvent | null, k: Key) {
		e?.preventDefault();
		if (!changed(k)) return;
		error[k] = '';
		try {
			const next = { ...saved, [k]: profile[k].trim() };
			await post('/account/profile', next);
			saved = next;
			profile[k] = next[k];
			loadPeople(true);
			done = k;
			clearTimeout(timer);
			timer = setTimeout(() => (done = ''), 2000);
		} catch (err) {
			error[k] = cap((err as Error).message);
		}
	}

	const cap = (s: string) => s[0].toUpperCase() + s.slice(1);
</script>

<svelte:head><title>Account — Nitka</title></svelte:head>

<div class="form">
	<form onsubmit={(e) => save(e, 'name')}>
		<label>
			Name
			<span class="inline">
				<input bind:value={profile.name} maxlength="80" autocomplete="name" placeholder="Anna Petrova" />
				<SaveButton show={changed('name')} done={done === 'name'} />
			</span>
		</label>
		{#if error.name}<p class="error">{error.name}</p>{/if}
	</form>
	<form onsubmit={(e) => save(e, 'job')}>
		<label>
			Role
			<span class="inline">
				<input bind:value={profile.job} maxlength="80" autocomplete="organization-title" placeholder="DevOps engineer" />
				<SaveButton show={changed('job')} done={done === 'job'} />
			</span>
		</label>
		{#if error.job}<p class="error">{error.job}</p>{/if}
	</form>
	<form onsubmit={(e) => save(e, 'about')}>
		<label>
			About
			<span class="inline">
				<textarea
					bind:value={profile.about}
					maxlength="500"
					rows="5"
					placeholder="What you work on, what people can ask you about"
					onkeydown={(e) => e.key === 'Enter' && (e.metaKey || e.ctrlKey) && save(null, 'about')}
				></textarea>
				<span class="corner">
					<span class="count" aria-hidden="true">{profile.about.length}/500</span>
					<span class="slot"><SaveButton show={changed('about')} done={done === 'about'} /></span>
				</span>
			</span>
		</label>
		{#if error.about}<p class="error">{error.about}</p>{/if}
	</form>
</div>

<style>
	form {
		display: flex;
		flex-direction: column;
		gap: 0.3rem;
	}

	.corner {
		position: absolute;
		right: 0.35rem;
		bottom: 0.3rem;
		display: flex;
		align-items: center;
		gap: 0.2rem;
	}

	.slot {
		position: relative;
		width: 1.75rem;
		height: 1.75rem;
	}

	.slot :global(.inline-action) {
		right: 0;
	}
</style>
