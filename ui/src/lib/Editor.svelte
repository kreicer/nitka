<script lang="ts">
	import { Editor, editorViewCtx, remarkStringifyOptionsCtx, rootCtx, type CmdKey } from '@milkdown/kit/core';
	import { clipboard } from '@milkdown/kit/plugin/clipboard';
	import { listener, listenerCtx } from '@milkdown/kit/plugin/listener';
	import { collab, collabServiceCtx } from '@milkdown/plugin-collab';
	import { redo as yRedo, undo as yUndo } from 'y-prosemirror';
	import {
		createCodeBlockCommand,
		insertHrCommand,
		toggleEmphasisCommand,
		toggleInlineCodeCommand,
		toggleLinkCommand,
		toggleStrongCommand,
		turnIntoTextCommand,
		wrapInBlockquoteCommand,
		wrapInBulletListCommand,
		wrapInHeadingCommand,
		wrapInOrderedListCommand
	} from '@milkdown/kit/preset/commonmark';
	import { insertTableCommand, toggleStrikethroughCommand } from '@milkdown/kit/preset/gfm';
	import { NodeSelection, Selection, TextSelection, type EditorState } from '@milkdown/kit/prose/state';
	import type { EditorView } from '@milkdown/kit/prose/view';
	import type { Ctx } from '@milkdown/kit/ctx';
	import { callCommand } from '@milkdown/kit/utils';
	import { tick, untrack, type Snippet } from 'svelte';
	import { fileTypes, upload, type FileInfo } from './api';
	import { focus } from './focus';
	import { sizes, widthOf, withoutWidth } from './schema';
	import { canonical, plugins } from './markdown';
	import type { Draft } from './draft.svelte';
	import Paperclip from 'phosphor-svelte/lib/PaperclipIcon';
	import Plus from 'phosphor-svelte/lib/PlusIcon';
	import X from 'phosphor-svelte/lib/XIcon';
	import ArrowClockwise from 'phosphor-svelte/lib/ArrowClockwiseIcon';
	import ArrowCounterClockwise from 'phosphor-svelte/lib/ArrowCounterClockwiseIcon';
	import Code from 'phosphor-svelte/lib/CodeIcon';
	import CodeBlock from 'phosphor-svelte/lib/CodeBlockIcon';
	import LinkIcon from 'phosphor-svelte/lib/LinkIcon';
	import ListBullets from 'phosphor-svelte/lib/ListBulletsIcon';
	import ListNumbers from 'phosphor-svelte/lib/ListNumbersIcon';
	import MarkdownLogo from 'phosphor-svelte/lib/MarkdownLogoIcon';
	import Minus from 'phosphor-svelte/lib/MinusIcon';
	import Quotes from 'phosphor-svelte/lib/QuotesIcon';
	import Table from 'phosphor-svelte/lib/TableIcon';
	import TextB from 'phosphor-svelte/lib/TextBIcon';
	import TextItalic from 'phosphor-svelte/lib/TextItalicIcon';
	import TextStrikethrough from 'phosphor-svelte/lib/TextStrikethroughIcon';

	let {
		draft,
		at = null,
		autofocus = true,
		tools,
		extra,
		onready
	}: {
		// The shared draft: the editor shows its document and changes it.
		draft: Draft;
		// Where the user clicked in the read view; the cursor goes there.
		at?: { x: number; y: number } | null;
		autofocus?: boolean;
		tools: boolean;
		extra: Snippet;
		onready: () => void;
	} = $props();

	let root = $state<HTMLDivElement>();
	let editor: Editor | undefined;
	let source = $state(false);
	let active = $state<Record<string, boolean>>({});
	let block = $state('p');
	let placed = false;
	let linkOpen = $state(false);
	let href = $state('');

	function sync(state: EditorState) {
		const { from, to, empty } = state.selection;
		const at = state.selection.$from;
		const marks: Record<string, boolean> = {};
		for (const name of ['strong', 'emphasis', 'strike_through', 'inlineCode', 'link']) {
			const type = state.schema.marks[name];
			if (!type) continue;
			marks[name] = empty
				? !!type.isInSet(state.storedMarks ?? at.marks())
				: state.doc.rangeHasMark(from, to, type);
		}
		for (let d = at.depth; d > 0; d--) {
			const n = at.node(d).type.name;
			if (n === 'bullet_list' || n === 'ordered_list' || n === 'blockquote') marks[n] = true;
		}
		active = marks;
		const parent = at.parent;
		block = parent.type.name === 'heading' ? 'h' + parent.attrs.level : parent.type.name === 'code_block' ? 'code' : 'p';
	}

	let wrap = $state<HTMLDivElement>();
	// The selected image and where its size buttons go.
	let picked = $state<{ pos: number; width: string; top: number; left: number } | null>(null);

	function pick(view: EditorView) {
		const { from, to } = view.state.selection;
		const node = view.state.doc.nodeAt(from);
		const dom = node?.type.name === 'image' && to === from + 1 ? view.nodeDOM(from) : null;
		if (!node || !(dom instanceof HTMLElement) || !wrap) return (picked = null);
		const r = dom.getBoundingClientRect();
		const box = wrap.getBoundingClientRect();
		picked = { pos: from, width: widthOf(node.attrs.src), top: r.top - box.top, left: r.left - box.left };
	}

	function resize(w: string) {
		const at = picked?.pos;
		editor?.action((ctx) => {
			const view = ctx.get(editorViewCtx);
			const node = at === undefined ? null : view.state.doc.nodeAt(at);
			if (at === undefined || node?.type.name !== 'image') return;
			const src = withoutWidth(node.attrs.src) + (w ? '#w=' + w : '');
			const tr = view.state.tr.setNodeMarkup(at, undefined, { ...node.attrs, src });
			view.dispatch(tr.setSelection(NodeSelection.create(tr.doc, at)));
			view.focus();
		});
	}

	// Listeners fire while a transaction is applied, before the view has the
	// new state (or any state during setup), so read it right after.
	function syncLater(ctx: Ctx) {
		queueMicrotask(() => {
			const view = ctx.get(editorViewCtx);
			if (!view?.state) return;
			sync(view.state);
			pick(view);
		});
	}

	$effect(() => {
		if (source || !root) return;
		const el = root;
		const d = untrack(() => draft);
		let destroyed = false;
		Editor.make()
			.config((ctx) => {
				ctx.set(rootCtx, el);
				ctx.update(remarkStringifyOptionsCtx, (prev) => ({ ...prev, ...canonical }));
				ctx.get(listenerCtx).updated(syncLater).selectionUpdated(syncLater);
			})
			.use(plugins)
			.use(clipboard)
			.use(listener)
			.use(collab)
			.create()
			.then(async (e) => {
				if (destroyed) return e.destroy();
				e.action((ctx) => ctx.get(collabServiceCtx).bindDoc(d.doc).setAwareness(d.awareness).connect());
				editor = e;
				const first = !placed;
				placed = true;
				onready();
				await tick();
				if (first) place(e);
			});
		return () => {
			destroyed = true;
			editor?.destroy();
			editor = undefined;
		};
	});

	function place(e: Editor) {
		if (!untrack(() => autofocus)) return;
		const point = untrack(() => at);
		e.action((ctx) => {
			const view = ctx.get(editorViewCtx);
			const pos = point ? view.posAtCoords({ left: point.x, top: point.y })?.pos : undefined;
			const doc = view.state.doc;
			const sel = pos === undefined ? Selection.atStart(doc) : TextSelection.near(doc.resolve(pos));
			view.dispatch(view.state.tr.setSelection(sel));
			view.focus();
		});
	}

	function run<T>(cmd: { key: CmdKey<T> }, payload?: T) {
		editor?.action((ctx) => {
			ctx.get(editorViewCtx).focus();
			callCommand(cmd.key, payload)(ctx);
		});
	}

	function setBlock(v: string) {
		if (v === 'p') run(turnIntoTextCommand);
		else if (v === 'code') run(createCodeBlockCommand);
		else run(wrapInHeadingCommand, Number(v.slice(1)));
	}

	function link() {
		if (active.link) return run(toggleLinkCommand, {});
		href = '';
		linkOpen = true;
	}

	function applyLink(e: SubmitEvent) {
		e.preventDefault();
		linkOpen = false;
		const url = href.trim();
		if (url) run(toggleLinkCommand, { href: /^[a-z]+:|^\/|^#/i.test(url) ? url : 'https://' + url });
	}

	// Toolbar buttons must not take the selection away from the text.
	function keepSelection(e: MouseEvent) {
		if ((e.target as HTMLElement).closest('button')) e.preventDefault();
	}

	// History of the shared text: undo takes back only this person's changes.
	function history(back: boolean) {
		editor?.action((ctx) => {
			const view = ctx.get(editorViewCtx);
			view.focus();
			if (back) yUndo(view.state);
			else yRedo(view.state);
		});
	}

	// The source is the draft text too. Typing replaces the parts that differ;
	// changes of others come in, keeping the cursor where it was.
	let sourceEl = $state<HTMLTextAreaElement>();

	function onsource(e: Event) {
		draft.setBody((e.target as HTMLTextAreaElement).value);
	}

	function setSource(v: string) {
		const el = sourceEl;
		if (!el || el.value === v) return;
		const [a, b] = [el.selectionStart, el.selectionEnd];
		el.value = v;
		el.setSelectionRange(a, b);
	}

	$effect(() => {
		void draft.remote;
		if (sourceEl) untrack(() => setSource(draft.edit.body));
	});
	let picker = $state<HTMLInputElement>();
	let dragDepth = $state(0);
	let uploading = $state<string[]>([]);
	let uploadError = $state('');

	const stem = (name: string) => name.replace(/\.[^.]+$/, '');

	function markdownFor(f: FileInfo) {
		const label = (f.image ? stem(f.name) : f.name).replace(/[[\]\\]/g, '\\$&');
		return (f.image ? '!' : '') + `[${label}](${f.url})`;
	}

	// Puts a file at the cursor: an image is shown, any other file is a link.
	export function insertFile(f: FileInfo) {
		if (source && sourceEl) {
			const el = sourceEl;
			const from = el.selectionStart;
			const md = markdownFor(f);
			el.value = el.value.slice(0, from) + md + el.value.slice(el.selectionEnd);
			el.setSelectionRange(from + md.length, from + md.length);
			draft.setBody(el.value);
			return;
		}
		editor?.action((ctx) => {
			const view = ctx.get(editorViewCtx);
			const { schema, selection, tr } = view.state;
			const here = selection.$from;
			const image = schema.nodes.image.create({ src: f.url, alt: stem(f.name) });
			if (f.image && here.depth > 0) {
				// An image gets its own paragraph, and typing goes on below it.
				const block = schema.nodes.paragraph.create(null, image);
				const blank = here.parent.isTextblock && here.parent.content.size === 0;
				const pos = blank ? here.before() : here.after();
				if (blank) tr.delete(here.before(), here.after());
				tr.insert(pos, [block, schema.nodes.paragraph.create()]);
				tr.setSelection(TextSelection.create(tr.doc, pos + block.nodeSize + 1));
			} else if (f.image) {
				tr.replaceSelectionWith(image, false);
			} else {
				tr.replaceSelectionWith(schema.nodes.file_link.create({ href: f.url, name: f.name }), false);
			}
			view.dispatch(tr.scrollIntoView());
			view.focus();
		});
	}

	// Takes every image and link of the file out of the page.
	export function removeFile(url: string) {
		if (source && sourceEl) {
			const u = url.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
			sourceEl.value = sourceEl.value.replace(new RegExp(`!?\\[(?:\\\\.|[^\\]])*\\]\\(${u}(?:#[^)\\s]*)?(?:\\s+"(?:\\\\.|[^"\\\\])*")?\\)`, 'g'), '');
			draft.setBody(sourceEl.value);
			return;
		}
		editor?.action((ctx) => {
			const view = ctx.get(editorViewCtx);
			const { doc, schema, tr } = view.state;
			const ranges: [number, number][] = [];
			doc.descendants((node, pos) => {
				const linked = node.isText && node.marks.some((m) => m.type === schema.marks.link && m.attrs.href === url);
				const own =
					(node.type.name === 'image' && withoutWidth(node.attrs.src) === url) ||
					(node.type.name === 'file_link' && node.attrs.href === url);
				if (linked || own) ranges.push([pos, pos + node.nodeSize]);
			});
			for (const [a, b] of ranges.reverse()) tr.delete(a, b);
			if (ranges.length) view.dispatch(tr);
		});
	}

	async function attach(list: File[]) {
		uploadError = '';
		for (const file of list) {
			uploading = [...uploading, file.name];
			try {
				insertFile(await upload(file));
			} catch (e) {
				uploadError = `${file.name}: ${(e as Error).message}`;
			} finally {
				uploading = uploading.filter((_, i) => i !== uploading.indexOf(file.name));
			}
		}
	}

	// A browser adds the file itself when an image of the page is dragged, so a
	// drag that starts in the text is a move, never an upload.
	let inner = false;
	const hasFiles = (e: DragEvent) => !inner && !!e.dataTransfer?.types.includes('Files');

	function ondragover(e: DragEvent) {
		if (!hasFiles(e)) return;
		e.preventDefault();
		e.dataTransfer!.dropEffect = 'copy';
	}

	function ondrop(e: DragEvent) {
		dragDepth = 0;
		if (inner) return (inner = false);
		const list = [...(e.dataTransfer?.files ?? [])];
		if (!list.length) return;
		e.preventDefault();
		e.stopPropagation();
		if (!source) {
			editor?.action((ctx) => {
				const view = ctx.get(editorViewCtx);
				const pos = view.posAtCoords({ left: e.clientX, top: e.clientY })?.pos;
				if (pos !== undefined) view.dispatch(view.state.tr.setSelection(TextSelection.near(view.state.doc.resolve(pos))));
			});
		}
		attach(list);
	}

	// Text copied from an office app also carries a picture of it: paste the text.
	function onpaste(e: ClipboardEvent) {
		const data = e.clipboardData;
		if (!data?.files.length || data.types.includes('text/plain')) return;
		e.preventDefault();
		e.stopPropagation();
		attach([...data.files]);
	}
</script>

<div
	class="editor"
	role="presentation"
	bind:this={wrap}
	ondragstartcapture={() => ((inner = true), (picked = null))}
	ondragendcapture={() => (inner = false)}
	ondragenter={(e) => hasFiles(e) && dragDepth++}
	ondragleave={(e) => hasFiles(e) && (dragDepth = Math.max(0, dragDepth - 1))}
	{ondragover}
	ondropcapture={ondrop}
	onpastecapture={onpaste}
>
	{#if source}
		<textarea class="source" bind:this={sourceEl} value={untrack(() => draft.edit.body)} oninput={onsource} spellcheck="false" aria-label="Markdown source"></textarea>
	{:else}
		<div class="prose surface" bind:this={root}></div>
		{#if picked}
			<div class="sizes" role="toolbar" aria-label="Image size" style:top="{picked.top + 8}px" style:left="{picked.left + 8}px">
				{#each sizes as s (s.w)}
					<button type="button" class:on={picked.width === s.w} title={s.title} onmousedown={(e) => e.preventDefault()} onclick={() => resize(s.w)}>
						{s.label}
					</button>
				{/each}
			</div>
		{/if}
	{/if}
	{#if dragDepth > 0}
		<div class="drop">
			<div class="hint"><Plus size={28} /><span>Drop to attach</span></div>
		</div>
	{/if}
</div>
<input
	type="file"
	multiple
	hidden
	accept={fileTypes}
	bind:this={picker}
	onchange={(e) => {
		const list = [...(e.currentTarget.files ?? [])];
		e.currentTarget.value = '';
		attach(list);
	}}
/>

{#if tools}
<div class="bar">
	<div class="toolbar" role="toolbar" aria-label="Formatting" tabindex="-1" onmousedown={keepSelection}>
		{#if !source}
			<select value={block} onchange={(e) => setBlock(e.currentTarget.value)} aria-label="Block type">
				<option value="p">Text</option>
				<option value="h1">Heading 1</option>
				<option value="h2">Heading 2</option>
				<option value="h3">Heading 3</option>
				<option value="code">Code</option>
			</select>
			<span class="sep"></span>
			<button type="button" class:on={active.strong} title="Bold (⌘B)" onclick={() => run(toggleStrongCommand)}><TextB size={18} /></button>
			<button type="button" class:on={active.emphasis} title="Italic (⌘I)" onclick={() => run(toggleEmphasisCommand)}><TextItalic size={18} /></button>
			<button type="button" class:on={active.strike_through} title="Strikethrough" onclick={() => run(toggleStrikethroughCommand)}><TextStrikethrough size={18} /></button>
			<button type="button" class:on={active.inlineCode} title="Inline code" onclick={() => run(toggleInlineCodeCommand)}><Code size={18} /></button>
			<button type="button" class:on={active.link} title={active.link ? 'Remove link' : 'Link'} onclick={link}><LinkIcon size={18} /></button>
			<span class="sep"></span>
			<button type="button" class:on={active.bullet_list} title="Bulleted list" onclick={() => run(wrapInBulletListCommand)}><ListBullets size={18} /></button>
			<button type="button" class:on={active.ordered_list} title="Numbered list" onclick={() => run(wrapInOrderedListCommand)}><ListNumbers size={18} /></button>
			<button type="button" class:on={active.blockquote} title="Quote" onclick={() => run(wrapInBlockquoteCommand)}><Quotes size={18} /></button>
			<button type="button" class:on={block === 'code'} title="Code block" onclick={() => run(createCodeBlockCommand)}><CodeBlock size={18} /></button>
			<button type="button" title="Table" onclick={() => run(insertTableCommand, { row: 3, col: 3 })}><Table size={18} /></button>
			<button type="button" title="Divider" onclick={() => run(insertHrCommand)}><Minus size={18} /></button>
			<span class="sep"></span>
			<button type="button" title="Undo (⌘Z)" onclick={() => history(true)}><ArrowCounterClockwise size={18} /></button>
			<button type="button" title="Redo (⇧⌘Z)" onclick={() => history(false)}><ArrowClockwise size={18} /></button>
			<span class="sep"></span>
		{/if}
		<button type="button" title="Attach a file or image (or drop it on the page)" onclick={() => picker?.click()}><Paperclip size={18} /></button>
		<button type="button" class="mode" class:on={source} title={source ? 'Back to the visual editor' : 'Show Markdown source'} onclick={() => (source = !source)}>
			<MarkdownLogo size={18} />{#if source}<span>Visual</span>{/if}
		</button>
		{#if linkOpen}
			<form class="link-form" onsubmit={applyLink}>
				<input bind:value={href} placeholder="Link address, e.g. example.com" {@attach focus} onkeydown={(e) => e.key === 'Escape' && (linkOpen = false)} />
				<button class="primary">Add</button>
				<button type="button" onclick={() => (linkOpen = false)}>Cancel</button>
			</form>
		{/if}
		{#if uploading.length}
			<span class="status muted">Uploading {uploading.join(', ')}…</span>
		{/if}
		{#if uploadError}
			<span class="status error">
				{uploadError}
				<button type="button" title="Dismiss" onclick={() => (uploadError = '')}><X size={14} /></button>
			</span>
		{/if}
		{@render extra()}
	</div>
</div>
{/if}

<style>
	.editor {
		position: relative;
	}

	.drop {
		position: absolute;
		inset: -0.6rem;
		z-index: 5;
		border: 2px dashed var(--accent);
		border-radius: var(--radius);
		background: color-mix(in srgb, var(--bg) 85%, transparent);
		color: var(--accent);
		pointer-events: none;
	}

	.drop .hint {
		position: sticky;
		top: 40vh;
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.3rem;
		padding: 2rem 0;
		font-weight: 600;
	}

	.sizes {
		position: absolute;
		z-index: 4;
		display: flex;
		gap: 0.1rem;
		padding: 0.15rem;
		border: 1px solid var(--line);
		border-radius: var(--radius);
		background: var(--bg);
		box-shadow: 0 2px 8px rgb(0 0 0 / 0.15);
	}

	.sizes button {
		border: none;
		padding: 0.2rem 0.5rem;
		font-size: 0.85rem;
		color: var(--muted);
	}

	.sizes button:hover,
	.sizes button.on {
		color: var(--fg);
		background: var(--soft);
	}

	.status {
		flex-basis: 100%;
		display: flex;
		align-items: center;
		gap: 0.3rem;
		font-size: 0.85rem;
		padding-top: 0.25rem;
	}

	.status.error {
		color: var(--accent);
	}

	.toolbar {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.15rem;
	}

	.toolbar button {
		display: inline-flex;
		align-items: center;
		gap: 0.3rem;
		border: none;
		padding: 0.35rem;
		color: var(--muted);
	}

	.toolbar button:hover,
	.toolbar button.on {
		color: var(--fg);
		background: var(--soft);
	}

	.toolbar select {
		border: none;
		padding: 0.3rem 1.5rem 0.3rem 0.4rem;
		font-size: 0.9rem;
		background-color: transparent;
	}

	.sep {
		width: 1px;
		height: 1.2rem;
		background: var(--line);
		margin: 0 0.3rem;
	}

	.mode {
		font-size: 0.85rem;
	}

	.link-form {
		flex-basis: 100%;
		display: flex;
		gap: 0.4rem;
		padding-top: 0.35rem;
	}

	.link-form input {
		flex: 1;
	}

	.link-form button {
		color: inherit;
		border: 1px solid var(--line);
		padding: 0.3rem 0.7rem;
	}

	.link-form button.primary {
		color: var(--bg);
	}

	.surface {
		min-height: 50vh;
	}

	.surface :global(.ProseMirror) {
		outline: none;
		white-space: pre-wrap;
		word-wrap: break-word;
		min-height: 50vh;
	}

	.surface :global(.ProseMirror > p:only-child:has(> br:only-child)::before) {
		content: 'Start writing…';
		color: var(--muted);
		position: absolute;
		pointer-events: none;
	}

	.surface :global(li > p) {
		margin: 0.15rem 0;
	}

	.surface :global(.ProseMirror > :first-child) {
		margin-top: 0;
	}

	.source {
		width: 100%;
		min-height: 55vh;
		font-family: var(--mono);
		font-size: 0.9rem;
		line-height: 1.55;
		color: inherit;
		background: var(--bg);
		border: 1px solid var(--line);
		border-radius: var(--radius);
		padding: 0.6rem 0.8rem;
		resize: vertical;
	}
</style>
