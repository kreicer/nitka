export const CARD_W = 220;
export const CARD_H = 40;
const GAP = 16;

// color is a CSS color of the page's domain; foreign marks a page of another domain.
export type MapPage = { id: string; title: string; icon: string; outdated: boolean; draft?: boolean; color?: string; foreign?: string };
// from depends on to.
export type Link = { from: string; to: string };
export type Laid = {
	cards: { page: MapPage; x: number; y: number }[];
	// box bounds the link with its bend.
	links: { id: string; from: string; to: string; path: string; color?: string; box: Box }[];
	// focus is the point the view starts at.
	focus: { x: number; y: number };
};

type Pos = Map<string, { x: number; y: number }>;
export type Box = { x0: number; y0: number; x1: number; y1: number };

// radial puts the center page in the middle and the rest on rings by link
// distance, ignoring direction. Rings are ellipses twice as wide as tall, so
// that wide cards fit side by side. Every other group of linked pages gets its
// own rings, in rows starting next to the main one, and pages without links go
// to a grid under them.
export function radial(pages: MapPage[], links: Link[], center?: string): Laid {
	const near = new Map<string, string[]>(pages.map((p) => [p.id, []]));
	for (const l of links) {
		near.get(l.from)?.push(l.to);
		near.get(l.to)?.push(l.from);
	}
	const byDegree = [...near.keys()].sort((x, y) => near.get(y)!.length - near.get(x)!.length);
	if (!center || !near.has(center)) center = byDegree[0];
	if (!center) return finish([], [], new Map(), 0, 0, { x: 0, y: 0 }, () => '');

	const parent = new Map<string, string>();
	const seen = new Set<string>();
	const main = rings(center, near, seen, parent);
	const pos: Pos = new Map();
	const place = (r: Rings, bx: number, by: number) => {
		for (const [id, p] of r.pos) pos.set(id, { x: p.x + bx, y: p.y + by });
	};
	place(main, 0, 0);
	let w = main.w, h = main.h;
	const row = Math.max(w, 8 * (CARD_W + GAP)), gap = 5 * GAP;
	let x = w + gap, y = 0, rowH = h;
	for (const id of byDegree) {
		if (seen.has(id) || !near.get(id)!.length) continue;
		const r = rings(id, near, seen, parent);
		if (x > 0 && x + r.w > row) {
			x = 0;
			y += rowH + gap;
			rowH = 0;
		}
		place(r, x, y);
		x += r.w + gap;
		rowH = Math.max(rowH, r.h);
		w = Math.max(w, x - gap);
		h = Math.max(h, y + rowH);
	}

	const c = pos.get(center)!;
	// Links outside the BFS tree may run along a branch and hide under its
	// cards, so they bend.
	const tree = (l: Link) => parent.get(l.from) === l.to || parent.get(l.to) === l.from;
	return finish(pages, links, pos, w, h, { x: c.x + CARD_W / 2, y: c.y + CARD_H / 2 }, (p, q, l) => {
		const x1 = p.x + CARD_W / 2, y1 = p.y + CARD_H / 2, x2 = q.x + CARD_W / 2, y2 = q.y + CARD_H / 2;
		if (tree(l)) return `M${x1} ${y1}L${x2} ${y2}`;
		const mx = (x1 + x2) / 2 - (y2 - y1) * 0.3, my = (y1 + y2) / 2 + (x2 - x1) * 0.3;
		return `M${x1} ${y1}Q${mx} ${my} ${x2} ${y2}`;
	});
}

// Rings holds card positions with the top left of their bounding box at the
// origin, and the box size.
type Rings = { pos: Pos; w: number; h: number };

// rings lays out the pages reachable from center, marking them in seen and
// recording the BFS tree in parent.
function rings(center: string, near: Map<string, string[]>, seen: Set<string>, parent: Map<string, string>): Rings {
	const levels: string[][] = [[center]];
	seen.add(center);
	while (levels.at(-1)!.length) {
		const next: string[] = [];
		for (const id of levels.at(-1)!) {
			for (const n of near.get(id) ?? []) {
				if (seen.has(n)) continue;
				seen.add(n);
				parent.set(n, id);
				next.push(n);
			}
		}
		levels.push(next);
	}
	if (!levels.at(-1)!.length) levels.pop();

	// Each page gets a slice of the circle sized by the leaves below it in the
	// BFS tree, and its children share that slice, so branches don't cross.
	const kids = new Map<string, string[]>();
	for (const level of levels.slice(1)) for (const n of level) kids.set(parent.get(n)!, [...(kids.get(parent.get(n)!) ?? []), n]);
	const leaves = new Map<string, number>();
	for (let k = levels.length - 1; k >= 0; k--)
		for (const id of levels[k]) leaves.set(id, Math.max(1, (kids.get(id) ?? []).reduce((s, c) => s + leaves.get(c)!, 0)));
	const angle = new Map<string, number>();
	const slice = (id: string, from: number, to: number) => {
		angle.set(id, (from + to) / 2);
		let at = from;
		for (const c of kids.get(id) ?? []) {
			const w = ((to - from) * leaves.get(c)!) / leaves.get(id)!;
			slice(c, at, at + w);
			at += w;
		}
	};
	slice(center, -Math.PI / 2, (3 * Math.PI) / 2);

	const pos: Pos = new Map();
	pos.set(center, { x: -CARD_W / 2, y: -CARD_H / 2 });
	let a = 0;
	const at = (r: number, t: number) => ({ x: r * Math.cos(t), y: (r / 2) * Math.sin(t) });
	const fit = (th: number[], from: number) => {
		const clash = (r: number) =>
			th.length > 1 &&
			th.some((t, i) => {
				const p = at(r, t), q = at(r, th[(i + 1) % th.length]);
				return Math.abs(p.x - q.x) < CARD_W + GAP && Math.abs(p.y - q.y) < CARD_H + GAP;
			});
		let r = from;
		while (clash(r)) r *= 1.1;
		return r;
	};
	for (let k = 1; k < levels.length; k++) {
		// Slices of small branches can be too narrow and push the ring far out;
		// then the ring is spaced evenly, in the same order.
		const ring = levels[k].sort((x, y) => angle.get(x)! - angle.get(y)!);
		const want = ring.map((id) => angle.get(id)!);
		const step = (2 * Math.PI) / ring.length;
		let sin = 0, cos = 0;
		want.forEach((t, i) => {
			sin += Math.sin(t - i * step);
			cos += Math.cos(t - i * step);
		});
		const shift = Math.atan2(sin, cos);
		const even = ring.map((_, i) => shift + i * step);
		const ra = fit(want, a + CARD_W + 80), re = fit(even, a + CARD_W + 80);
		const th = ra > 1.3 * re ? even : want;
		a = th === even ? re : ra;
		ring.forEach((id, i) => {
			angle.set(id, th[i]);
			const p = at(a, th[i]);
			pos.set(id, { x: p.x - CARD_W / 2, y: p.y - CARD_H / 2 });
		});
	}
	const ps = [...pos.values()];
	const x0 = Math.min(...ps.map((p) => p.x)), y0 = Math.min(...ps.map((p) => p.y));
	for (const p of ps) {
		p.x -= x0;
		p.y -= y0;
	}
	return { pos, w: Math.max(...ps.map((p) => p.x)) + CARD_W, h: Math.max(...ps.map((p) => p.y)) + CARD_H };
}

// finish puts pages without a position in a grid below the w×h area and
// builds the link paths.
function finish(
	pages: MapPage[],
	links: Link[],
	pos: Pos,
	w: number,
	h: number,
	focus: { x: number; y: number },
	path: (a: { x: number; y: number }, b: { x: number; y: number }, l: Link) => string
): Laid {
	const lone = pages.filter((p) => !pos.has(p.id));
	const cols = Math.max(1, Math.floor(Math.max(w, 4 * (CARD_W + GAP)) / (CARD_W + GAP)));
	const top = pos.size ? h + 4 * GAP : 0;
	lone.forEach((p, i) => pos.set(p.id, { x: (i % cols) * (CARD_W + GAP), y: top + Math.floor(i / cols) * (CARD_H + GAP) }));
	const color = new Map(pages.map((p) => [p.id, p.foreign ? undefined : p.color]));
	return {
		cards: pages.map((page) => ({ page, ...pos.get(page.id)! })),
		links: links.map((l) => {
			const a = pos.get(l.to)!, b = pos.get(l.from)!;
			const bend = 0.15 * Math.hypot(a.x - b.x, a.y - b.y);
			const box = {
				x0: Math.min(a.x, b.x) - bend,
				y0: Math.min(a.y, b.y) - bend,
				x1: Math.max(a.x, b.x) + CARD_W + bend,
				y1: Math.max(a.y, b.y) + CARD_H + bend
			};
			return { id: l.from + '>' + l.to, ...l, path: path(a, b, l), color: color.get(l.from), box };
		}),
		focus
	};
}
