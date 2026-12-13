export class ApiError extends Error {
	constructor(
		public status: number,
		message: string
	) {
		super(message);
	}
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
	const res = await fetch('/api/v1' + path, {
		method,
		headers: body === undefined ? {} : { 'Content-Type': 'application/json' },
		body: body === undefined ? undefined : JSON.stringify(body)
	});
	const data = await res.json().catch(() => ({}));
	if (!res.ok) throw new ApiError(res.status, data.error ?? res.statusText);
	return data as T;
}

export const get = <T>(path: string) => request<T>('GET', path);
export const post = <T>(path: string, body: unknown = {}) => request<T>('POST', path, body);
export const put = <T>(path: string, body: unknown = {}) => request<T>('PUT', path, body);

export type FileInfo = {
	id: string;
	name: string;
	mime: string;
	size: number;
	uploaded_by: string;
	created: string;
	unused_since: string | null;
	pages: { id: string; title: string }[];
	url: string;
	image: boolean;
};

// The same list the server allows (internal/files/types.go).
export const fileTypes = '.png,.jpg,.jpeg,.gif,.webp,.svg,.pdf,.txt,.md,.csv,.docx,.xlsx,.pptx,.odt,.ods,.odp';

export async function upload(file: File): Promise<FileInfo> {
	const res = await fetch('/api/v1/files', {
		method: 'POST',
		headers: { 'X-File-Name': encodeURIComponent(file.name), 'Content-Type': 'application/octet-stream' },
		body: file
	});
	const data = await res.json().catch(() => ({}));
	if (!res.ok) throw new ApiError(res.status, data.error ?? res.statusText);
	return data as FileInfo;
}

const fileRef = /\/files\/([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})/g;

// Ids of the files a page body (Markdown or HTML) links to, in order.
export const fileRefs = (text: string) => [...new Set([...text.matchAll(fileRef)].map((m) => m[1]))];

export function formatSize(n: number): string {
	if (n < 1024) return n + ' B';
	if (n < 1 << 20) return Math.round(n / 1024) + ' KB';
	return (n / (1 << 20)).toFixed(n < 10 << 20 ? 1 : 0) + ' MB';
}

export type DomainStyle = { icon: string; color: string };

export type User = { login: string; role: 'reader' | 'editor' | 'admin'; two_factor?: boolean };

export type PageRef = {
	id: string;
	title: string;
	icon: string;
	author: string;
	domain: string;
	freshness: 'current' | 'possibly_outdated';
	is_stub: boolean;
	// The page has unpublished changes.
	draft?: boolean;
	deps?: string[];
};

export type DepView = PageRef & {
	exists: boolean;
	state: 'ok' | 'changed' | 'deleted';
	reviewed: string;
};

export type Heading = { level: number; id: string; text: string };

export type PageView = PageRef & {
	summary: string;
	answers: string[];
	path: string;
	html: string;
	toc: Heading[] | null;
	depends_on: DepView[];
	dependents: PageRef[];
	commit: string;
	draft: { user: string; updated_at: string } | null;
	// The last edit that was not technical; time in Unix seconds.
	updated?: { author: string; time: number } | null;
};

export type Reason = {
	dep: PageRef;
	state: 'changed' | 'deleted';
	reviewed: string;
	diff_html: string;
};

export type SearchHit = Omit<PageRef, 'author'> & { snippet: string; draft: boolean };

export type Edit = {
	title: string;
	icon: string;
	domain: string;
	summary: string;
	answers: string[];
	depends_on: string[];
	body: string;
};

export type Conflict = {
	fields: string[];
	body: boolean;
	theirs_commit: string;
	theirs: Edit;
	ours: Edit;
};

export type Source = {
	commit: string;
	page: Edit;
	// The shared draft: a Yjs document as a log of base64 updates; user is the last editor.
	draft: DraftSource | null;
	conflict: Conflict | null;
};

export type DraftSource = {
	gen: string;
	base_commit: string;
	user: string;
	updated_at: string;
	content: Edit | null;
	updates: string[];
	seq: number;
};

export type Commit = { hash: string; author: string; time: number; subject: string; technical: boolean; agent?: string };

export type Change = { commit: string; title_before: string; title_after: string; diff_html: string; fields: string[] };

export type Role = 'reader' | 'editor' | 'admin';
export type Profile = { name: string; job: string; about: string };
export type Member = { id: number; login: string; role: Role; joined: string; pages: number; two_factor: boolean } & Profile;
export type Invite = { id: number; role: Role; created: string; expires: string };

export type ApiKey = { id: number; name: string; can_write: boolean; created: string; last_used: string | null };

// Links to this wiki are stored as /p/<id>: they survive a move to another
// address and are not counted as content changes.
export function localizeLinks(md: string): string {
	return md.replaceAll(`](${location.origin}/p/`, '](/p/');
}

export const canEdit = (u: User | null) => u !== null && u.role !== 'reader';
