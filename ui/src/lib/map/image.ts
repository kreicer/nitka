import { CARD_H, CARD_W, type Laid, type MapPage } from './layout';

const PAD = 32;
// Browsers refuse canvases much bigger than this on a side.
const MAX_SIDE = 8192;

// mapImage draws the whole map, not only the part on screen, as the cards
// look in the current theme.
export async function mapImage(laid: Laid): Promise<Blob> {
	const css = getComputedStyle(document.documentElement);
	const probe = document.createElement('canvas').getContext('2d')!;
	const resolve = (c: string) => c.replace(/var\((--[\w-]+)\)/g, (_, v) => css.getPropertyValue(v).trim());
	// The canvas turns any CSS color into #rrggbb or rgba(), which can be mixed.
	const rgb = (c: string): number[] => {
		probe.fillStyle = '#000';
		probe.fillStyle = resolve(c);
		const s = probe.fillStyle;
		if (s.startsWith('#')) return [1, 3, 5].map((i) => parseInt(s.slice(i, i + 2), 16));
		return s.match(/[\d.]+/g)!.slice(0, 3).map(Number);
	};
	const mix = (a: string, b: string, t: number) => {
		const x = rgb(a), y = rgb(b);
		return `rgb(${x.map((v, i) => Math.round(v * t + y[i] * (1 - t))).join(',')})`;
	};
	const bg = resolve('var(--bg)'), fg = resolve('var(--fg)'), muted = resolve('var(--muted)');
	const font = resolve('var(--font)');

	const xs = laid.cards.map((c) => c.x), ys = laid.cards.map((c) => c.y);
	const boxes = laid.links.map((l) => l.box);
	const x0 = Math.min(...xs, ...boxes.map((b) => b.x0)) - PAD;
	const y0 = Math.min(...ys, ...boxes.map((b) => b.y0)) - PAD;
	const x1 = Math.max(...xs.map((x) => x + CARD_W), ...boxes.map((b) => b.x1)) + PAD;
	const y1 = Math.max(...ys.map((y) => y + CARD_H), ...boxes.map((b) => b.y1)) + PAD;
	const w = x1 - x0, h = y1 - y0;
	const k = Math.min(2, MAX_SIDE / w, MAX_SIDE / h);

	const canvas = document.createElement('canvas');
	canvas.width = Math.ceil(w * k);
	canvas.height = Math.ceil(h * k);
	const ctx = canvas.getContext('2d')!;
	ctx.fillStyle = bg;
	ctx.fillRect(0, 0, canvas.width, canvas.height);
	ctx.setTransform(k, 0, 0, k, -x0 * k, -y0 * k);

	ctx.globalAlpha = 0.55;
	ctx.lineWidth = 1.2;
	for (const l of laid.links) {
		ctx.strokeStyle = resolve(l.color ?? 'var(--muted)');
		ctx.stroke(new Path2D(l.path));
	}
	ctx.globalAlpha = 1;

	const icons = new Map<string, Promise<Shape[]>>();
	const icon = (file: string) => {
		if (!icons.has(file)) icons.set(file, loadIcon(file));
		return icons.get(file)!;
	};
	const cards = await Promise.all(
		laid.cards.map(async (c) => {
			const color = resolve(c.page.color ?? 'var(--muted)');
			const file = /^ph:([a-z0-9-]+)$/.exec(c.page.icon)?.[1] ?? 'file';
			return { ...c, color, icon: await icon(file) };
		})
	);
	for (const c of cards) drawCard(ctx, c, c.icon, c.color, { fg, muted, font, border: mix(c.color, bg, 0.6), fill: mix(c.color, bg, 0.12), line: resolve('var(--line)'), orange: resolve('var(--c-orange)') });

	return new Promise((ok, fail) => canvas.toBlob((b) => (b ? ok(b) : fail(new Error('The map is too big for an image'))), 'image/png'));
}

// Shape is a path of a 256×256 Phosphor icon. Icons are drawn as paths: the
// page policy does not let data: or blob: images in.
type Shape = { path: Path2D; opacity: number };

async function loadIcon(file: string): Promise<Shape[]> {
	try {
		const svg = new DOMParser().parseFromString(await (await fetch(`/icons/ph/${file}.svg`)).text(), 'image/svg+xml');
		return [...svg.querySelectorAll('path')].map((p) => ({ path: new Path2D(p.getAttribute('d') ?? ''), opacity: Number(p.getAttribute('opacity') ?? 1) }));
	} catch {
		return [];
	}
}

type Style = { fg: string; muted: string; font: string; border: string; fill: string; line: string; orange: string };

// drawCard follows Card.svelte.
function drawCard(ctx: CanvasRenderingContext2D, c: { page: MapPage; x: number; y: number }, icon: Shape[], color: string, s: Style) {
	const { page, x, y } = c;
	ctx.beginPath();
	ctx.roundRect(x + 0.5, y + 0.5, CARD_W - 1, CARD_H - 1, 8);
	ctx.fillStyle = s.fill;
	ctx.fill();
	ctx.setLineDash(page.foreign || page.draft ? [4, 3] : []);
	ctx.strokeStyle = s.border;
	ctx.lineWidth = 1;
	ctx.stroke();
	ctx.setLineDash([]);

	let left = x + 9.6;
	ctx.save();
	ctx.translate(left, y + CARD_H / 2 - 8);
	ctx.scale(16 / 256, 16 / 256);
	ctx.fillStyle = color;
	for (const p of icon) {
		ctx.globalAlpha = p.opacity;
		ctx.fill(p.path);
	}
	ctx.restore();
	left += 16 + 7.2;
	let right = x + CARD_W - 9.6;

	ctx.textBaseline = 'middle';
	if (page.outdated) {
		ctx.beginPath();
		ctx.arc(right - 4, y + CARD_H / 2, 4, 0, 2 * Math.PI);
		ctx.fillStyle = s.orange;
		ctx.fill();
		right -= 8 + 7.2;
	}
	if (page.foreign) {
		ctx.font = `12px ${s.font}`;
		const t = fit(ctx, page.foreign, 80);
		const tw = ctx.measureText(t).width + 14.4;
		ctx.beginPath();
		ctx.roundRect(right - tw, y + CARD_H / 2 - 8.5, tw, 17, 8.5);
		ctx.strokeStyle = s.line;
		ctx.stroke();
		ctx.fillStyle = s.muted;
		ctx.fillText(t, right - tw + 7.2, y + CARD_H / 2);
		right -= tw + 7.2;
	}
	ctx.font = `13.6px ${s.font}`;
	ctx.fillStyle = s.fg;
	ctx.fillText(fit(ctx, page.title, right - left), left, y + CARD_H / 2);
}

function fit(ctx: CanvasRenderingContext2D, text: string, width: number): string {
	if (ctx.measureText(text).width <= width) return text;
	let t = text;
	while (t && ctx.measureText(t + '…').width > width) t = t.slice(0, -1);
	return t.trimEnd() + '…';
}
