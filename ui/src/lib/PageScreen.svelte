<script lang="ts">
	import {
		ApiError,
		canEdit,
		get,
		localizeLinks,
		post,
		type Conflict,
		type Edit,
		type FileInfo,
		type Member,
		type PageRef,
		type PageView,
		type Reason,
		type Source
	} from './api';
	import Attachments from './Attachments.svelte';
	import ConflictDialog from './ConflictDialog.svelte';
	import DepPicker from './DepPicker.svelte';
	import DomainPicker from './DomainPicker.svelte';
	import Icon from './Icon.svelte';
	import { colorOf, wiki } from './wiki.svelte';
	import IconPicker from './IconPicker.svelte';
	import Popover from './Popover.svelte';
	import History from './History.svelte';
	import { session } from './session.svelte';
	import DotsThree from 'phosphor-svelte/lib/DotsThreeIcon';
	import Folder from 'phosphor-svelte/lib/FolderIcon';
	import Shapes from 'phosphor-svelte/lib/ShapesIcon';
	import Info from 'phosphor-svelte/lib/InfoIcon';
	import ClockCounterClockwise from 'phosphor-svelte/lib/ClockCounterClockwiseIcon';
	import LinkSimple from 'phosphor-svelte/lib/LinkSimpleIcon';
	import Copy from 'phosphor-svelte/lib/CopyIcon';
	import Check from 'phosphor-svelte/lib/CheckIcon';
	import CloudArrowUp from 'phosphor-svelte/lib/CloudArrowUpIcon';
	import CloudCheck from 'phosphor-svelte/lib/CloudCheckIcon';
	import CloudSlash from 'phosphor-svelte/lib/CloudSlashIcon';
	import { beforeNavigate, goto } from '$app/navigation';
	import { onDestroy, untrack, type Component } from 'svelte';
	import type { Draft, Keep, Why } from './draft.svelte';

	let { id, startEditing = false }: { id: string; startEditing?: boolean } = $props();

	let view = $state<PageView | null>(null);
	let reasons = $state<Reason[]>([]);
	let error = $state('');
	let showToc = $state(true);
	let open = $state<Record<string, boolean>>({});
	let menuOpen = $state(false);
	let infoOpen = $state(false);
	let historyOpen = $state(false);
	let copied = $state('');

	// Editors work on the shared draft of the page: `edit` is what it holds
	// now, with the changes of everyone who edits it.
	let draft = $state<Draft | null>(null);
	const edit = $derived(draft?.edit ?? null);
	let pages = $state<PageRef[]>([]);
	let conflict = $state<Conflict | null>(null);
	let reference = $state<Edit | null>(null);
	// Text of this browser that could not go into the draft, to copy by hand.
	let lostText = $state('');
	let notice = $state('');
	let editing = $state(false);
	let bodyOn = $state(false);
	let bodyReady = $state(false);
	let at = $state<{ x: number; y: number } | null>(null);
	let editorKey = $state(0);
	let saving = $state(false);
	let saveError = $state('');
	type EditorApi = { insertFile: (f: FileInfo) => void; removeFile: (url: string) => void };
	let EditorC = $state<Component<any, EditorApi>>();
	let editorRef = $state<EditorApi>();
	let article = $state<HTMLElement>();

	const editable = $derived(canEdit(session.user));
	const unpublished = $derived(!!draft?.exists);
	const stateText = { ok: 'up to date', changed: 'changed', deleted: 'deleted' } as const;
	const toc = $derived((view?.toc ?? []).filter((h) => h.level > 1));

	const loadEditor = () => import('./Editor.svelte').then((m) => (EditorC = m.default));

	async function loadView() {
		const v = await get<PageView>('/pages/' + id);
		reasons =
			v.freshness === 'possibly_outdated' ? (await get<{ reasons: Reason[] }>(`/pages/${id}/reasons`)).reasons : [];
		view = v;
	}

	async function loadSource(keep: Keep | null = null) {
		const [src, m, codec] = await Promise.all([
			get<Source>(`/pages/${id}/source`),
			import('./draft.svelte'),
			import('./markdown').then((md) => md.getCodec())
		]);
		conflict = src.conflict;
		draft?.close();
		const me = session.user!.login;
		const d = new m.Draft(id, codec, { name: me }, { reload, published });
		lostText = d.load(src, keep) ?? '';
		draft = d;
		editorKey++;
		if (!d.exists && !editing) closeBody();
	}

	// A draft shows live, also one someone else starts while the page is open.
	$effect(() => {
		if (draft?.exists && !bodyOn) untrack(() => openBody(null, false));
	});

	$effect(() => {
		const tasks: Promise<unknown>[] = [loadView()];
		if (editable) {
			tasks.push(loadSource(), get<{ pages: PageRef[] }>('/pages').then((r) => (pages = r.pages)));
		}
		Promise.all(tasks)
			.then(() => startEditing && edit && openBody(null))
			.catch((e: ApiError) => {
				view = null;
				error = e.status === 404 ? 'Page not found' : e.message;
			});
	});

	onDestroy(() => draft?.close());

	// The fields around the text go into the draft as they change.
	$effect(() => {
		const d = draft;
		if (!d) return;
		JSON.stringify([d.edit.title, d.edit.icon, d.edit.domain, d.edit.summary, d.edit.answers, d.edit.depends_on]);
		untrack(() => d.push());
	});

	let reloading: Promise<unknown> | null = null;

	// The draft ended (published, discarded) or this browser lost it: load the page again.
	function reload(why: Why, by: string, keep: Keep | null) {
		const other = by && by !== session.user?.login ? by : '';
		if (why === 'published' && other) notice = `${other} published the page.`;
		else if (why === 'discarded' && other) notice = `${other} discarded the draft.`;
		else if (why === 'restored' && other) notice = `${other} restored an earlier version of the page.`;
		reloading ??= Promise.all([loadView(), loadSource(keep)])
			.then(() => session.changes++)
			.catch((e: ApiError) => {
				view = null;
				error = e.status === 404 ? 'Page not found' : e.message;
			})
			.finally(() => (reloading = null));
	}

	// Someone published, and changes made after that stay in the draft.
	function published(by: string) {
		if (by !== session.user?.login) notice = `${by} published the page; newer changes are still a draft.`;
		session.changes++;
		loadView();
	}

	function openBody(point: { x: number; y: number } | null, focus = true) {
		at = point;
		bodyOn = true;
		if (focus) editing = true;
		loadEditor();
	}

	function onbodyclick(e: MouseEvent) {
		if (!edit || (e.target as Element).closest('a, button, input') || !getSelection()?.isCollapsed) return;
		openBody({ x: e.clientX, y: e.clientY });
	}

	function exit() {
		editing = false;
		(document.activeElement as HTMLElement | null)?.blur();
		draft?.flush();
		if (!unpublished && bodyReady) closeBody();
	}

	function onkeydown(e: KeyboardEvent) {
		if (!edit || conflict) return;
		if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 's') {
			e.preventDefault();
			if (unpublished && !saving) publish();
		} else if (e.key === 'Escape' && editing && !document.querySelector('.popover .panel, .link-form')) {
			exit();
		}
	}

	function onpointerdown(e: PointerEvent) {
		const t = e.target as Element;
		if (editing && !conflict && article && !article.contains(t) && !t.closest('.bar, .panel')) exit();
	}

	const draftTip = {
		pending: 'Sending your changes…',
		saving: 'Sending your changes…',
		saved: 'Draft saved: everyone editing the page sees it',
		failed: 'Changes not sent yet, retrying'
	};

	beforeNavigate(() => {
		draft?.flush();
	});

	// Publish: the draft becomes one commit, with the changes of everyone in it.
	// baseCommit is set when the editor keeps the draft over a newer version.
	async function publish(baseCommit?: string) {
		const d = draft;
		if (!d) return;
		saving = true;
		saveError = '';
		try {
			if (!(await d.flush())) throw new Error('The draft could not be saved, try again');
			const p = $state.snapshot(d.edit);
			await post(`/pages/${id}/save`, {
				base_commit: baseCommit ?? d.base,
				gen: d.gen,
				seq: d.seq,
				page: { ...p, body: localizeLinks(p.body) }
			});
			conflict = null;
			reference = null;
			lostText = '';
			notice = '';
			reload('published', session.user!.login, null);
			await reloading;
		} catch (e) {
			const err = e as ApiError;
			if (err.status === 409) conflict = (await get<Source>(`/pages/${id}/source`)).conflict;
			else saveError = err.message;
		} finally {
			saving = false;
		}
	}

	function closeBody() {
		editing = false;
		bodyOn = false;
		bodyReady = false;
	}

	// Discards the shared draft for everyone who edits the page.
	async function discard() {
		if (!confirm('Discard the draft? Unpublished changes of everyone who edits this page will be lost.')) return;
		await post(`/pages/${id}/draft/discard`);
		reference = null;
		lostText = '';
		closeBody();
		reload('discarded', session.user!.login, null);
	}

	async function keepTheirs() {
		if (!confirm('Keep the version in the wiki? The draft will be discarded for everyone who edits this page.')) return;
		await post(`/pages/${id}/draft/discard`);
		conflict = null;
		reference = null;
		closeBody();
		reload('discarded', session.user!.login, null);
	}

	function restored() {
		historyOpen = false;
		reference = null;
		lostText = '';
		closeBody();
		reload('restored', session.user!.login, null);
	}

	function keepMine(c: Conflict) {
		publish(c.theirs_commit);
	}

	async function mergeByHand(c: Conflict) {
		reference = c.theirs;
		conflict = null;
		if (draft?.gen) await post(`/pages/${id}/draft/rebase`, { gen: draft.gen, base_commit: c.theirs_commit });
		if (draft) draft.base = c.theirs_commit;
		openBody(null);
	}

	async function ack(dep: string) {
		await post(`/pages/${id}/ack`, { dep });
		session.changes++;
		await loadView();
	}

	function showOnMap() {
		menuOpen = false;
		if (!view) return;
		goto(`/map?d=${view.domain ? encodeURIComponent(view.domain) : '-'}&p=${id}`);
	}

	const canHandOver = $derived(
		!!view && editable && (session.user!.role === 'admin' || session.user!.login === view.author)
	);
	let authors = $state<string[]>([]);
	$effect(() => {
		if (!infoOpen || !canHandOver || authors.length) return;
		get<{ members: Member[] }>('/members').then((r) => {
			authors = r.members.filter((m) => m.role !== 'reader').map((m) => m.login);
		});
	});

	async function setAuthor(login: string) {
		if (!view || login === view.author) return;
		await post(`/pages/${id}/author`, { login });
		session.changes++;
		await loadView();
	}

	async function remove() {
		menuOpen = false;
		if (!view || !confirm(`Delete “${view.title}”? It can be restored from git history.`)) return;
		await post(`/pages/${id}/delete`);
		goto('/');
	}

	function ontitlekey(e: KeyboardEvent) {
		if (e.key !== 'Enter') return;
		e.preventDefault();
		openBody(null);
	}

	let linkCopied = $state(false);

	async function copyLink() {
		await navigator.clipboard.writeText(`${location.origin}/p/${id}`);
		linkCopied = true;
		setTimeout(() => (linkCopied = false), 1500);
	}

	async function copy(text: string) {
		await navigator.clipboard.writeText(text);
		copied = text;
		setTimeout(() => copied === text && (copied = ''), 1500);
	}

	const answersText = {
		get value() {
			return edit?.answers.join('\n') ?? '';
		},
		set value(v: string) {
			if (edit) edit.answers = v.split('\n');
		}
	};
</script>

<svelte:head>
	{#if view}<title>{edit?.title || view.title} — Nitka</title>{/if}
</svelte:head>

<svelte:window
	onkeydowncapture={onkeydown}
	onpointerdowncapture={onpointerdown}
	ondragover={(e) => e.dataTransfer?.types.includes('Files') && e.preventDefault()}
	ondrop={(e) => e.dataTransfer?.types.includes('Files') && e.preventDefault()}
	onpagehide={() => draft?.close()}
	onpageshow={(e) => e.persisted && editable && reload('gone', '', null)}
/>

{#snippet copyable(text: string)}
	<span class="copyable">
		<code>{text}</code>
		<button class="copy" title="Copy" aria-label="Copy" onclick={() => copy(text)}>
			{#if copied === text}<Check size={14} />{:else}<Copy size={14} />{/if}
		</button>
	</span>
{/snippet}

{#snippet saveArea()}
	<span class="save-area">
		{#if saveError}<span class="error">{saveError}</span>{/if}
		{#if unpublished}
			{#if !editing}
				<span class="muted">Draft{draft?.lastBy && draft.lastBy !== session.user?.login ? ` by ${draft.lastBy}` : ''}</span>
			{:else if draft?.status}
				<!-- An icon, not text: the bar must stay one line wide. -->
				<span class="draft muted" class:failed={draft.status === 'failed'} role="status" title={draftTip[draft.status]}>
					{#if draft.status === 'saved'}<CloudCheck size={18} />{:else if draft.status === 'failed'}<CloudSlash size={18} />{:else}<CloudArrowUp size={18} />{/if}
				</span>
			{/if}
			{#if !editing}<button onclick={discard}>Discard</button>{/if}
			<button class="primary" disabled={saving} onclick={() => publish()}>{saving ? 'Publishing…' : 'Publish'}</button>
		{:else if editing}
			<span class="muted">Esc to finish</span>
		{/if}
	</span>
{/snippet}

{#if error}
	<p class="center muted">{error}</p>
{:else if view}
	<div class="layout">
		<article
			bind:this={article}
			class:editable={!!edit}
			onfocusin={() => edit && (editing = true)}
			onpointerenter={edit ? loadEditor : undefined}
		>
			<div class="meta">
				{#if edit}
					<DomainPicker bind:value={edit.domain} domains={pages.map((p) => p.domain)} />
					<DepPicker {pages} bind:selected={edit.depends_on} self={id} domain={edit.domain} oncreated={(p) => (pages = [...pages, p])} />
				{:else}
					<a class="pill" class:empty={!view.domain} href="/d/{view.domain ? encodeURIComponent(view.domain) : '-'}">
						{#if wiki.domains[view.domain]?.icon}<Icon name={wiki.domains[view.domain].icon} size="15px" color={colorOf(view.domain)} />{:else}<Folder size={15} />{/if}
						{view.domain || 'No domain'}
					</a>
					<DepPicker
						pages={view.depends_on.filter((d) => d.exists)}
						selected={view.depends_on.map((d) => d.id)}
						self={id}
						domain=""
						oncreated={() => {}}
						readonly
					/>
				{/if}
				{#if view.draft || unpublished}
					{@const by = draft?.lastBy || view.draft?.user}
					<span class="badge draft" title={by ? `Unpublished changes, last by ${by}` : 'Unpublished changes'}>draft</span>
				{/if}
				<span class="spacer"></span>
				<button class="tool" title={linkCopied ? 'Link copied' : 'Copy link to this page'} aria-label="Copy link to this page" onclick={copyLink}>
					{#if linkCopied}<Check size={18} />{:else}<LinkSimple size={18} />{/if}
				</button>
				{#if session.user}
					<Popover bind:open={historyOpen} width="min(36rem, calc(100vw - 2rem))" align="right">
						{#snippet trigger()}
							<button class="tool" class:on={historyOpen} title="History" aria-label="History" aria-expanded={historyOpen} onclick={() => (historyOpen = !historyOpen)}>
								<ClockCounterClockwise size={18} />
							</button>
						{/snippet}
						<History {id} canRestore={editable} onrestored={restored} />
					</Popover>
				{/if}
				<Popover bind:open={infoOpen} width="min(30rem, calc(100vw - 2rem))" align="right">
					{#snippet trigger()}
						<button class="tool" class:on={infoOpen} title="About this page" aria-label="About this page" aria-expanded={infoOpen} onclick={() => (infoOpen = !infoOpen)}>
							<Info size={18} />
						</button>
					{/snippet}
					<div class="info">
					<dl>
						<dt>Author</dt>
						<dd>
							{#if canHandOver && authors.length}
								<select value={view.author} aria-label="Author" title="The author keeps the page up to date" onchange={(e) => setAuthor(e.currentTarget.value)}>
									{#if !authors.includes(view.author)}<option value={view.author}>{view.author}</option>{/if}
									{#each authors as a (a)}<option value={a}>{a}</option>{/each}
								</select>
							{:else}
								{view.author}
							{/if}
						</dd>
						{#if view.updated}
							<dt>Updated</dt>
							<dd>{new Date(view.updated.time * 1000).toLocaleString('sv-SE', { dateStyle: 'short', timeStyle: 'short' })} by {view.updated.author}</dd>
						{/if}
						<dt>id</dt>
						<dd>{@render copyable(view.id)}</dd>
						<dt>File</dt>
						<dd>{@render copyable(view.path)}</dd>
						{#if view.dependents.length}
							<dt title="Pages that list this one as related">Linked from</dt>
							<dd>{#each view.dependents as d, i (d.id)}{i ? ', ' : ''}<a href="/p/{d.id}">{d.title}</a>{/each}</dd>
						{/if}
						{#if edit}
							<dt><label for="info-summary" title="Used by search and AI agents">Summary</label></dt>
							<dd><textarea id="info-summary" rows="1" bind:value={edit.summary} placeholder="What this page is about, 1–2 sentences"></textarea></dd>
							<dt><label for="info-answers" title="Used by search and AI agents">Answers</label></dt>
							<dd><textarea id="info-answers" rows="1" bind:value={answersText.value} placeholder="Questions this page answers, one per line"></textarea></dd>
						{:else}
							{#if view.summary}<dt>Summary</dt><dd>{view.summary}</dd>{/if}
							{#if view.answers.length}<dt>Answers</dt><dd>{view.answers.join('; ')}</dd>{/if}
						{/if}
					</dl>
					</div>
				</Popover>
				<Popover bind:open={menuOpen} width="15rem" align="right">
					{#snippet trigger()}
						<button class="tool" class:on={menuOpen} title="More" aria-label="More" onclick={() => (menuOpen = !menuOpen)}>
							<DotsThree size={18} weight="bold" />
						</button>
					{/snippet}
					<ul>
						<li><button onclick={showOnMap}>Show on map</button></li>
						{#if edit}
							<li><button class="danger" onclick={remove}>Delete page</button></li>
						{/if}
					</ul>
				</Popover>
			</div>

			<div class="title-row">
				{#if edit}
					<IconPicker bind:value={edit.icon}>
						{#snippet button(show)}
							<button class="page-icon" class:empty={!edit!.icon} title={edit!.icon ? 'Change icon' : 'Add icon'} onclick={show}>
								{#if edit!.icon}<Icon name={edit!.icon} size="2.2rem" color={colorOf(edit!.domain)} />{:else}<Shapes size={20} />{/if}
							</button>
						{/snippet}
					</IconPicker>
					<h1
						contenteditable="plaintext-only"
						spellcheck="false"
						bind:textContent={edit.title}
						onkeydown={ontitlekey}
						aria-label="Title"
						data-placeholder="Untitled"
					></h1>
				{:else}
					{#if view.icon}<span class="page-icon"><Icon name={view.icon} size="2.2rem" color={colorOf(view.domain)} /></span>{/if}
					<h1>{view.title}</h1>
				{/if}
			</div>

			{#if reasons.length}
				<aside class="stale">
					<strong>May be outdated.</strong>
					Related pages changed since the last check:
					<ul>
						{#each reasons as r (r.dep.id)}
							<li>
								<button class="link" onclick={() => (open[r.dep.id] = !open[r.dep.id])}>
									{r.dep.title || r.dep.id}
								</button>
								<span class="badge warn">{stateText[r.state]}</span>
								{#if edit}
									<button
										class="small-btn"
										title={r.state === 'deleted'
											? 'This page no longer needs it: remove the link'
											: 'I checked: this page is still correct'}
										onclick={() => ack(r.dep.id)}
									>
										{r.state === 'deleted' ? 'Remove' : 'Still correct'}
									</button>
								{/if}
								{#if open[r.dep.id]}
									<div class="diff">
										<p class="muted small">
											{r.state === 'deleted'
												? 'The page was deleted. This is how it looked at the last check:'
												: 'What changed since the last check:'}
										</p>
										<!-- Built on the server from escaped text with only <ins>, <del> and <br>. -->
										{@html r.diff_html}
									</div>
								{/if}
							</li>
						{/each}
					</ul>
				</aside>
			{/if}

			{#if reference}
				<details class="notice" open>
					<summary>The version in the wiki now</summary>
					<pre>{reference.body}</pre>
				</details>
			{/if}

			{#if notice}
				<p class="notice muted">{notice} <button class="link" onclick={() => (notice = '')}>OK</button></p>
			{/if}

			{#if lostText}
				<details class="notice" open>
					<summary>Your last change was made while the page was being published, and could not go into the draft. Copy what you need:</summary>
					<pre>{lostText}</pre>
					<button class="link" onclick={() => (lostText = '')}>Done</button>
				</details>
			{/if}

			{#if view.is_stub && !edit}
				<p class="muted">{view.draft ? 'This page is a draft: it is not published yet.' : 'This page is empty: it was created but not written yet.'}</p>
			{/if}

			{#if bodyOn && EditorC}
				<div class:hidden={!bodyReady}>
					{#key editorKey}
						<EditorC
							bind:this={editorRef}
							draft={draft!}
							{at}
							autofocus={editing}
							tools={editing}
							extra={saveArea}
							onready={() => (bodyReady = true)}
						/>
					{/key}
				</div>
			{/if}
			{#if !bodyReady}
				<!-- Sanitized on the server. -->
				<div class="prose read" class:empty={!view.html.trim()} onclick={onbodyclick} role="presentation">
					{@html view.html}
				</div>
			{/if}

			<Attachments
				text={edit ? edit.body : view.html}
				pageId={id}
				editor={bodyReady ? editorRef : undefined}
				canRename={editable}
			/>
		</article>

		{#if toc.length > 1}
			<nav class="toc" aria-label="Contents">
				<button class="link muted small" onclick={() => (showToc = !showToc)}>
					{showToc ? 'Hide contents' : 'Contents'}
				</button>
				{#if showToc}
					<ul>
						{#each toc as h (h.id)}
							<li class:sub={h.level === 3}><a href="#{h.id}">{h.text}</a></li>
						{/each}
					</ul>
				{/if}
			</nav>
		{/if}
	</div>

	{#if edit && (unpublished || saveError) && !(bodyReady && editing)}
		<div class="bar">{@render saveArea()}</div>
	{/if}

	{#if conflict}
		<ConflictDialog
			{conflict}
			busy={saving}
			ontheirs={keepTheirs}
			onmine={() => keepMine(conflict!)}
			onmerge={() => mergeByHand(conflict!)}
		/>
	{/if}
{/if}

<style>
	.layout {
		max-width: 720px;
		margin: 0 auto;
		position: relative;
	}

	article {
		padding-bottom: 5rem;
	}

	.meta {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.5rem 0.9rem;
		min-height: 2.6rem;
	}

	.spacer {
		flex: 1;
	}

	.tool {
		display: inline-flex;
		align-items: center;
		border: none;
		padding: 0.3rem;
		color: var(--muted);
	}

	.tool:hover,
	.tool.on {
		background: var(--soft);
		color: var(--fg);
	}

	.danger {
		color: var(--accent);
	}

	.title-row {
		display: flex;
		align-items: center;
		gap: 0.6rem;
		margin: 0.4rem 0 1.5rem;
	}

	.page-icon {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		width: 2.6rem;
		height: 2.6rem;
		border: 1px solid transparent;
		border-radius: var(--radius);
		padding: 0;
		color: var(--accent);
	}

	.page-icon.empty {
		border: 1px dashed var(--line);
		color: var(--muted);
		opacity: 0.6;
	}

	.page-icon.empty:hover {
		opacity: 1;
		color: var(--fg);
	}

	h1 {
		flex: 0 1 auto;
		min-width: 4rem;
		font-size: 2rem;
		line-height: 1.2;
		margin: 0;
		letter-spacing: -0.015em;
	}

	h1[contenteditable] {
		outline: none;
		cursor: text;
	}

	h1[contenteditable]:empty::before {
		content: attr(data-placeholder);
		color: var(--muted);
	}

	.editable .read {
		cursor: text;
	}

	.editable .read.empty {
		min-height: 8rem;
	}

	.editable .read.empty::before {
		content: 'Start writing…';
		color: var(--muted);
	}

	.hidden {
		display: none;
	}

	.info {
		padding: 0.3rem 0.4rem;
		font-size: 0.9rem;
	}

	.info dl {
		margin: 0;
		display: grid;
		grid-template-columns: 6.5rem 1fr;
		align-items: center;
		gap: 0.3rem 0.8rem;
	}

	.info textarea {
		width: 100%;
		box-sizing: border-box;
		field-sizing: content;
		min-height: 0;
		padding: 0.25rem 0.45rem;
		font: inherit;
		resize: none;
	}

	.info dd {
		min-width: 0;
	}

	.info select {
		padding: 0.1rem 1.5rem 0.1rem 0.45rem;
		line-height: 1.4;
		border-radius: 6px;
		background-position:
			calc(100% - 0.8rem) 55%,
			calc(100% - 0.5rem) 55%;
	}

	.info label {
		cursor: help;
	}

	.copyable {
		display: inline-flex;
		align-items: center;
		gap: 0.3rem;
		max-width: 100%;
	}

	.copyable code {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.copy {
		display: inline-flex;
		border: none;
		padding: 0.2rem;
		color: var(--muted);
	}

	.copy:hover {
		color: var(--fg);
	}

	textarea {
		font: inherit;
		color: inherit;
		background: var(--bg);
		border: 1px solid var(--line);
		border-radius: var(--radius);
		padding: 0.5rem 0.7rem;
		resize: vertical;
	}

	.notice {
		background: var(--soft);
		border-radius: var(--radius);
		padding: 0.6rem 0.9rem;
		font-size: 0.92rem;
		margin: 0 0 1rem;
	}

	.notice pre {
		white-space: pre-wrap;
		font-family: var(--mono);
		font-size: 0.85rem;
		max-height: 40vh;
		overflow: auto;
	}

	.error {
		color: var(--accent);
	}

	.toc {
		position: fixed;
		top: 5rem;
		right: max(1.25rem, calc((100vw - 720px) / 2 - 260px));
		width: 220px;
		font-size: 0.88rem;
	}

	@media (max-width: 1200px) {
		.toc {
			display: none;
		}
	}

	.toc ul {
		list-style: none;
		padding: 0;
		margin: 0.5rem 0 0;
		border-left: 1px solid var(--line);
	}

	.toc li {
		padding: 0.15rem 0 0.15rem 0.8rem;
	}

	.toc li.sub {
		padding-left: 1.6rem;
	}

	.toc a {
		text-decoration: none;
		color: var(--muted);
	}

	.toc a:hover {
		color: var(--fg);
	}

	.small-btn {
		font-size: 0.8rem;
		padding: 0.05rem 0.5rem;
		margin-left: 0.3rem;
		border-color: var(--warn-line);
		background: var(--bg);
	}

	.stale {
		background: var(--warn-bg);
		border: 1px solid var(--warn-line);
		border-radius: var(--radius);
		padding: 0.75rem 1rem;
		margin-bottom: 1.5rem;
		font-size: 0.95rem;
	}

	.stale ul {
		margin: 0.5rem 0 0;
		padding-left: 1.2rem;
	}

	.stale li {
		margin: 0.25rem 0;
	}

	.diff {
		margin: 0.5rem 0 0.75rem;
		padding: 0.6rem 0.8rem;
		background: var(--bg);
		border-radius: 6px;
		border: 1px solid var(--line);
	}

	.link {
		border: none;
		padding: 0;
		text-decoration: underline;
		text-underline-offset: 3px;
		text-decoration-color: var(--line);
	}

	.link:hover {
		background: none;
		text-decoration-color: var(--accent);
	}

	.small {
		font-size: 0.85rem;
		margin: 0 0 0.3rem;
	}

	dl {
		display: grid;
		grid-template-columns: 11rem 1fr;
		gap: 0.4rem 1rem;
		margin: 1rem 0 0;
	}

	dt {
		color: var(--muted);
	}

	dd {
		margin: 0;
	}

	code {
		font-family: var(--mono);
		font-size: 0.85em;
	}

	.center {
		text-align: center;
		margin-top: 20vh;
	}
</style>
