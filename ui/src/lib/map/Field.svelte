<script lang="ts">
	import Card from './Card.svelte';
	import { CARD_H, CARD_W, type Box, type MapPage, type Laid } from './layout';
	import { theme } from '../theme.svelte';
	import { untrack } from 'svelte';

	let { laid, onopen }: { laid: Laid; onopen: (p: MapPage) => void } = $props();

	let el: HTMLElement;
	let view = $state({ x: 0, y: 0, k: 1 });
	let size = $state({ w: 0, h: 0 });
	let drag: { id: number; x: number; y: number; moved: boolean } | null = null;
	let suppressClick = false;

	// Only cards near the screen are in the DOM and only links near it are
	// drawn, so big maps stay smooth; the margin hides pop-in while panning.
	// The box moves in steps of 200 screen pixels, so the lists below change
	// only once in a while during a pan.
	const step = $derived.by(() => {
		const s = 200 / view.k;
		return [-view.x / view.k, -view.y / view.k, (size.w - view.x) / view.k, (size.h - view.y) / view.k]
			.map((v) => Math.round(v / s) * s)
			.concat(2 * s)
			.join(' ');
	});
	const seen = $derived.by((): Box => {
		const [x0, y0, x1, y1, m] = step.split(' ').map(Number);
		return { x0: x0 - m, y0: y0 - m, x1: x1 + m, y1: y1 + m };
	});
	const hit = (b: Box) => b.x1 > seen.x0 && b.x0 < seen.x1 && b.y1 > seen.y0 && b.y0 < seen.y1;
	const cards = $derived(laid.cards.filter((c) => hit({ x0: c.x, y0: c.y, x1: c.x + CARD_W, y1: c.y + CARD_H })));
	const links = $derived(laid.links.filter((l) => hit(l.box)).map((l) => ({ ...l, p: new Path2D(l.path) })));

	// The card under the pointer and its links stand out.
	let hover = $state<string | null>(null);

	// Links are drawn on a canvas the size of the screen: long SVG lines under
	// a moving transform get repainted every frame and cost most of it.
	let canvas: HTMLCanvasElement;
	$effect(() => {
		const r = devicePixelRatio;
		if (canvas.width !== size.w * r || canvas.height !== size.h * r) {
			canvas.width = size.w * r;
			canvas.height = size.h * r;
		}
		const ctx = canvas.getContext('2d')!;
		ctx.setTransform(1, 0, 0, 1, 0, 0);
		ctx.clearRect(0, 0, canvas.width, canvas.height);
		void theme.dark; // colors below are read from CSS, so redraw on theme change
		const css = getComputedStyle(el);
		const colors = new Map<string, string>();
		const resolve = (c = 'var(--muted)') => {
			if (!colors.has(c)) colors.set(c, c.replace(/var\((--[\w-]+)\)/, (_, v) => css.getPropertyValue(v)));
			return colors.get(c)!;
		};
		ctx.setTransform(r * view.k, 0, 0, r * view.k, r * view.x, r * view.y);
		const on = hover;
		for (const l of links) {
			const mine = on !== null && (l.from === on || l.to === on);
			ctx.globalAlpha = mine ? 0.9 : 0.55;
			ctx.lineWidth = mine ? 2 : 1.2;
			ctx.strokeStyle = resolve(l.color);
			ctx.stroke(l.p);
		}
	});

	$effect(() => {
		const ro = new ResizeObserver(([e]) => (size = { w: e.contentRect.width, h: e.contentRect.height }));
		ro.observe(el);
		const r = el.getBoundingClientRect();
		size = { w: r.width, h: r.height };
		const f = untrack(() => laid.focus);
		view = { k: 1, x: r.width / 2 - f.x, y: r.height / 2 - f.y };
		return () => ro.disconnect();
	});

	$effect(() => {
		const onwheel = (e: WheelEvent) => {
			e.preventDefault();
			if (e.ctrlKey || e.metaKey) {
				const r = el.getBoundingClientRect();
				const k = Math.min(2, Math.max(0.15, view.k * Math.exp(-e.deltaY * 0.01)));
				const px = e.clientX - r.left, py = e.clientY - r.top;
				view = { k, x: px - ((px - view.x) * k) / view.k, y: py - ((py - view.y) * k) / view.k };
			} else {
				view = { ...view, x: view.x - e.deltaX, y: view.y - e.deltaY };
			}
		};
		el.addEventListener('wheel', onwheel, { passive: false });
		return () => el.removeEventListener('wheel', onwheel);
	});

	function onpointerdown(e: PointerEvent) {
		if (e.button !== 0) return;
		drag = { id: e.pointerId, x: e.clientX, y: e.clientY, moved: false };
	}

	function onpointermove(e: PointerEvent) {
		if (!drag || drag.id !== e.pointerId) return;
		const dx = e.clientX - drag.x, dy = e.clientY - drag.y;
		if (!drag.moved && Math.hypot(dx, dy) < 4) return;
		if (!drag.moved) {
			el.setPointerCapture(e.pointerId);
			hover = null;
		}
		drag = { ...drag, x: e.clientX, y: e.clientY, moved: true };
		view = { ...view, x: view.x + dx, y: view.y + dy };
	}

	function onpointerup() {
		suppressClick = !!drag?.moved;
		drag = null;
	}

	function open(p: MapPage) {
		if (suppressClick) suppressClick = false;
		else onopen(p);
	}
</script>

<div class="field" bind:this={el} {onpointerdown} {onpointermove} {onpointerup} onpointercancel={onpointerup} role="application">
	<canvas class="links" bind:this={canvas} style:width="{size.w}px" style:height="{size.h}px"></canvas>
	<div class="layer" style:transform="translate({view.x}px, {view.y}px) scale({view.k})">
		{#each cards as c (c.page.id)}
			<button
				class="at"
				class:on={hover === c.page.id}
				style:left="{c.x}px"
				style:top="{c.y}px"
				style:width="{CARD_W}px"
				style:height="{CARD_H}px"
				onpointerenter={() => !drag?.moved && (hover = c.page.id)}
				onpointerleave={() => (hover = null)}
				onclick={() => open(c.page)}
			>
				<Card page={c.page} />
			</button>
		{/each}
	</div>
</div>

<style>
	.field {
		position: absolute;
		inset: 0;
		overflow: hidden;
		touch-action: none;
		user-select: none;
		-webkit-user-select: none;
		cursor: grab;
		background-image: radial-gradient(var(--line) 1px, transparent 1px);
		background-size: 20px 20px;
	}

	.layer {
		position: absolute;
		top: 0;
		left: 0;
		transform-origin: 0 0;
	}

	.links {
		position: absolute;
		top: 0;
		left: 0;
	}

	.at {
		position: absolute;
		padding: 0;
		border: none;
		background: none;
		cursor: pointer;
	}

	.at.on :global(.card) {
		border-color: var(--c);
	}
</style>
