import * as Y from 'yjs';
import { Awareness, applyAwarenessUpdate, encodeAwarenessUpdate, removeAwarenessStates } from 'y-protocols/awareness';
import { prosemirrorToYXmlFragment, updateYFragment, yXmlFragmentToProseMirrorRootNode } from 'y-prosemirror';
import { ApiError, post, type Edit, type Source } from './api';
import type { Codec } from './markdown';

// The shared draft of a page: one Yjs document that everyone who edits the
// page changes at the same time. Every change goes to the server at once and
// from there to the others; Yjs merges them in each browser. The server keeps
// the document as a log of updates and does not read it.

const META = ['title', 'icon', 'domain', 'summary', 'answers', 'depends_on'] as const;
type MetaKey = (typeof META)[number];
const SEND_DELAY = 100;
const CONTENT_DELAY = 2000;
const RETRY_DELAY = 3000;
const COMPACT_AFTER = 200;

export type Person = { name: string };

type Event =
	| { type: 'update'; gen: string; base: string; seq: number; data: string; by: string }
	| { type: 'awareness'; data: string }
	| { type: 'published'; gen: string; commit: string; kept: boolean; by: string }
	| { type: 'rebased'; gen: string; base: string }
	| { type: 'reset'; reason: 'discarded' | 'deleted' | 'restored' | 'gone'; by?: string };

// Why the draft this browser had ended.
export type Why = 'published' | 'discarded' | 'deleted' | 'restored' | 'gone';

export type Handlers = {
	// The draft ended or this browser lost it: load the page again. keep holds
	// changes of this browser the server has not got; they go into the new
	// draft (see Draft.load).
	reload: (why: Why, by: string, keep: Keep | null) => void;
	// Someone published and newer changes stayed a draft.
	published: (by: string) => void;
};

// Changes of this browser made on top of `from` that the server has not got.
export type Keep = { from: Edit; mine: Edit };

const toB64 = (u: Uint8Array) => {
	let s = '';
	for (let i = 0; i < u.length; i += 0x8000) s += String.fromCharCode(...u.subarray(i, i + 0x8000));
	return btoa(s);
};
const fromB64 = (s: string) => Uint8Array.from(atob(s), (c) => c.charCodeAt(0));

const emptyEdit = (): Edit => ({ title: '', icon: '', domain: '', summary: '', answers: [], depends_on: [], body: '' });
const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

// The first state of a draft, built from the published page. Every browser
// builds it the same way under client id 0, so when two start a draft at the
// same time Yjs sees one first state, not two copies of the text.
function firstState(page: Edit, codec: Codec): Uint8Array {
	const doc = new Y.Doc();
	doc.clientID = 0;
	doc.transact(() => {
		const meta = doc.getMap('meta');
		const blank = emptyEdit();
		for (const k of META) meta.set(k, page[k] ?? blank[k]);
		prosemirrorToYXmlFragment(codec.parse(page.body), doc.getXmlFragment('prosemirror'));
	});
	const u = Y.encodeStateAsUpdate(doc);
	doc.destroy();
	return u;
}

export class Draft {
	// The page as the draft has it now, for the fields around the text.
	edit = $state<Edit>(emptyEdit());
	// A draft is on the server, or this browser is about to start one.
	exists = $state(false);
	status = $state<'' | 'pending' | 'saving' | 'saved' | 'failed'>('');
	// Last editor of the draft.
	lastBy = $state('');
	// Bumped when a change of someone else comes in.
	remote = $state(0);

	doc = new Y.Doc();
	awareness = new Awareness(this.doc);
	gen = '';
	base = '';
	// The newest update of the log this browser has.
	seq = 0;

	#queue: Uint8Array[] = [];
	// The server has the first state of this document.
	#synced = false;
	#chain: Promise<boolean> = Promise.resolve(true);
	#timers: Record<string, ReturnType<typeof setTimeout>> = {};
	#events: EventSource | undefined;
	#confirmed: Edit = emptyEdit();
	#closed = false;
	#deriving = false;
	#remoteChange = false;

	constructor(
		private id: string,
		private codec: Codec,
		private me: Person,
		private on: Handlers
	) {}

	get #meta() {
		return this.doc.getMap('meta');
	}
	get #fragment() {
		return this.doc.getXmlFragment('prosemirror');
	}

	// Starts from what the server has. keep (changes this browser could not
	// send) goes on top; a text change that clashes with the new text is
	// returned instead, for the user to copy by hand.
	load(src: Source, keep: Keep | null = null): string | null {
		const d = src.draft;
		this.gen = d?.gen ?? '';
		this.base = d?.base_commit ?? src.commit;
		this.seq = d?.seq ?? 0;
		this.exists = !!d;
		this.lastBy = d?.user ?? '';
		this.status = d ? 'saved' : '';
		if (d?.updates.length) {
			for (const u of d.updates) Y.applyUpdate(this.doc, fromB64(u), 'server');
			this.#synced = true;
		} else {
			// A draft without a log is one an AI agent wrote: its snapshot is the
			// first state, built the same way in every browser.
			Y.applyUpdate(this.doc, firstState(d?.content ?? src.page, this.codec), 'init');
		}
		this.#derive();
		this.#confirmed = $state.snapshot(this.edit);
		this.#listen();
		if (d && d.updates.length > COMPACT_AFTER) this.#compact();
		return keep ? this.#apply(keep) : null;
	}

	#apply({ from, mine }: Keep): string | null {
		const now = $state.snapshot(this.edit);
		this.doc.transact(() => {
			for (const k of META) if (!same(mine[k], from[k])) this.#meta.set(k, $state.snapshot(mine[k]));
		}, 'local');
		if (mine.body === from.body) return null;
		if (now.body !== from.body) return mine.body;
		this.setBody(mine.body);
		return null;
	}

	#listen() {
		this.doc.on('update', (u: Uint8Array, origin: unknown) => {
			if (origin === 'server' || origin === 'init') return;
			this.#queue.push(u);
			this.exists = true;
			this.status = 'pending';
			this.#later('send', SEND_DELAY, () => this.flush());
		});
		this.doc.on('afterTransaction', (tr: Y.Transaction) => {
			if (tr.origin === 'server') this.#remoteChange = true;
			if (this.#deriving) return;
			this.#deriving = true;
			queueMicrotask(() => {
				this.#deriving = false;
				if (!this.#closed) this.#derive();
			});
		});

		this.awareness.setLocalStateField('user', this.me);
		this.awareness.on('update', ({ added, updated, removed }: Record<string, number[]>, origin: unknown) => {
			if (origin === 'local') this.#later('awareness', 50, () => this.#sendAwareness());
			// Someone new came: tell them who is here without waiting for the renewal.
			else if (added.some((c) => c !== this.doc.clientID)) this.#sendAwareness();
			void updated;
			void removed;
		});

		const es = new EventSource(`/api/v1/pages/${this.id}/draft/events?after=${this.seq}`);
		es.onmessage = (m) => this.#event(JSON.parse(m.data) as Event);
		es.onopen = () => this.#sendAwareness();
		this.#events = es;
	}

	#event(e: Event) {
		switch (e.type) {
			case 'update':
				if (e.gen !== this.gen) {
					if (this.gen !== '' || e.base !== this.base) return this.#lost('gone', '');
					// Someone started the draft from the same commit: join it.
					this.gen = e.gen;
					this.exists = true;
				}
				Y.applyUpdate(this.doc, fromB64(e.data), 'server');
				this.seq = Math.max(this.seq, e.seq);
				this.lastBy = e.by;
				if (!this.#queue.length) this.#confirmed = $state.snapshot(this.edit);
				return;
			case 'awareness':
				applyAwarenessUpdate(this.awareness, fromB64(e.data), 'server');
				return;
			case 'rebased':
				if (e.gen === this.gen) this.base = e.base;
				return;
			case 'published':
				if (e.gen !== this.gen) return;
				if (e.kept) {
					this.base = e.commit;
					return this.on.published(e.by);
				}
				return this.#lost('published', e.by);
			case 'reset':
				this.#queue = [];
				return this.#lost(e.reason, e.by ?? '');
		}
	}

	#lost(why: Why, by: string) {
		const keep = this.#queue.length ? { from: this.#confirmed, mine: $state.snapshot(this.edit) } : null;
		this.close();
		this.on.reload(why, by, keep);
	}

	#derive() {
		const m = this.#meta;
		const next: Edit = {
			title: (m.get('title') as string) ?? '',
			icon: (m.get('icon') as string) ?? '',
			domain: (m.get('domain') as string) ?? '',
			summary: (m.get('summary') as string) ?? '',
			answers: (m.get('answers') as string[]) ?? [],
			depends_on: (m.get('depends_on') as string[]) ?? [],
			body: this.codec.serialize(yXmlFragmentToProseMirrorRootNode(this.#fragment, this.codec.schema))
		};
		for (const k of [...META, 'body'] as const) {
			if (!same(this.edit[k], next[k])) (this.edit as Record<string, unknown>)[k] = next[k];
		}
		if (this.#remoteChange) {
			this.#remoteChange = false;
			this.remote++;
		}
	}

	// Takes the fields around the text from `edit` into the document.
	push() {
		const changed = META.filter((k) => !same(this.#meta.get(k) ?? (k === 'answers' || k === 'depends_on' ? [] : ''), this.edit[k]));
		if (!changed.length) return;
		this.doc.transact(() => {
			for (const k of changed) this.#meta.set(k, $state.snapshot(this.edit[k]) as never);
		}, 'local');
	}

	// Makes the text equal to markdown, changing only the parts that differ.
	setBody(markdown: string) {
		const node = this.codec.parse(markdown);
		this.doc.transact(() => updateYFragment(this.doc, this.#fragment, node, { mapping: new Map(), isOMark: new Map() }), 'local');
	}

	setMeta<K extends MetaKey>(key: K, value: Edit[K]) {
		this.edit[key] = value;
		this.push();
	}

	// Sends everything this browser changed; true when the server has it.
	flush(): Promise<boolean> {
		clearTimeout(this.#timers.send);
		this.#chain = this.#chain.then(() => this.#send());
		return this.#chain;
	}

	async #send(): Promise<boolean> {
		if (this.#closed) return false;
		if (!this.#queue.length) return true;
		const n = this.#queue.length;
		// The first send of a draft carries the first state too.
		const update = this.#synced ? Y.mergeUpdates(this.#queue) : Y.encodeStateAsUpdate(this.doc);
		this.status = 'saving';
		try {
			const r = await post<{ gen: string; base_commit: string; seq: number }>(`/pages/${this.id}/draft/update`, {
				gen: this.gen,
				base_commit: this.base,
				update: toB64(update)
			});
			this.#queue.splice(0, n);
			this.#synced = true;
			this.gen = r.gen;
			this.base = r.base_commit;
			this.seq = Math.max(this.seq, r.seq);
			this.lastBy = this.me.name;
			if (this.#queue.length) {
				this.#later('send', SEND_DELAY, () => this.flush());
			} else {
				this.status = 'saved';
				this.#confirmed = $state.snapshot(this.edit);
			}
			this.#later('content', CONTENT_DELAY, () => this.#sendContent());
			return true;
		} catch (e) {
			if (e instanceof ApiError && e.status === 409) {
				this.#lost('gone', '');
				return false;
			}
			this.status = 'failed';
			this.#later('send', RETRY_DELAY, () => this.flush());
			return false;
		}
	}

	#sendContent() {
		if (!this.gen || this.#closed) return;
		post(`/pages/${this.id}/draft/content`, { gen: this.gen, page: $state.snapshot(this.edit) }).catch(() => {});
	}

	#compact() {
		const state = toB64(Y.encodeStateAsUpdate(this.doc));
		post(`/pages/${this.id}/draft/compact`, { gen: this.gen, seq: this.seq, state }).catch(() => {});
	}

	#sendAwareness(clients = [this.doc.clientID], keepalive = false) {
		const data = toB64(encodeAwarenessUpdate(this.awareness, clients));
		fetch(`/api/v1/pages/${this.id}/draft/awareness`, {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({ data }),
			keepalive
		}).catch(() => {});
	}

	#later(name: string, ms: number, fn: () => void) {
		clearTimeout(this.#timers[name]);
		this.#timers[name] = setTimeout(fn, ms);
	}

	close() {
		if (this.#closed) return;
		this.#closed = true;
		for (const t of Object.values(this.#timers)) clearTimeout(t);
		this.#events?.close();
		removeAwarenessStates(this.awareness, [this.doc.clientID], 'closed');
		this.#sendAwareness([this.doc.clientID], true);
		this.awareness.destroy();
		this.doc.destroy();
	}
}
