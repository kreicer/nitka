<script lang="ts">
	import type { Conflict } from './api';

	let {
		conflict,
		busy,
		ontheirs,
		onmine,
		onmerge
	}: {
		conflict: Conflict;
		busy: boolean;
		ontheirs: () => void;
		onmine: () => void;
		onmerge: () => void;
	} = $props();

	const fieldNames: Record<string, string> = {
		title: 'title',
		icon: 'icon',
		domain: 'domain',
		summary: 'summary',
		answers: 'questions',
		author: 'author',
		id: 'id'
	};
</script>

<div class="backdrop">
	<div class="dialog" role="dialog" aria-modal="true" aria-labelledby="conflict-title">
		<h1 id="conflict-title">The page was changed while you were editing</h1>
		<p class="muted">
			Your changes are saved and not lost. While you were writing, someone changed the same place
			{#if conflict.body}in the text{/if}{#if conflict.body && conflict.fields.length}
				and{/if}{#if conflict.fields.length}
				in {conflict.fields.map((f) => fieldNames[f] ?? f).join(', ')}{/if}. Choose what to keep.
		</p>
		<div class="sides">
			<section>
				<h2>In the wiki now</h2>
				<p class="title">{conflict.theirs.title}</p>
				<pre>{conflict.theirs.body}</pre>
				<button onclick={ontheirs}>Keep this version</button>
			</section>
			<section>
				<h2>Your version</h2>
				<p class="title">{conflict.ours.title}</p>
				<pre>{conflict.ours.body}</pre>
				<button class="primary" disabled={busy} onclick={onmine}>Keep mine</button>
			</section>
		</div>
		<p><button onclick={onmerge}>Merge by hand</button></p>
	</div>
</div>

<style>
	.backdrop {
		position: fixed;
		inset: 0;
		z-index: 20;
		display: flex;
		align-items: flex-start;
		justify-content: center;
		padding: 6vh 1rem;
		background: rgb(0 0 0 / 0.3);
		overflow: auto;
	}

	.dialog {
		width: min(900px, 100%);
		background: var(--bg);
		border-radius: 12px;
		padding: 1.2rem 1.5rem;
		box-shadow: 0 20px 60px rgb(0 0 0 / 0.25);
	}

	h1 {
		font-size: 1.4rem;
		margin: 0 0 0.5rem;
	}

	.sides {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 1rem;
		margin: 1.5rem 0;
	}

	.sides section {
		border: 1px solid var(--line);
		border-radius: var(--radius);
		padding: 0.5rem 1rem 1rem;
	}

	h2 {
		font-size: 0.85rem;
		text-transform: uppercase;
		letter-spacing: 0.05em;
		color: var(--muted);
	}

	.title {
		font-weight: 600;
	}

	pre {
		white-space: pre-wrap;
		font-family: var(--mono);
		font-size: 0.85rem;
		max-height: 40vh;
		overflow: auto;
	}
</style>
