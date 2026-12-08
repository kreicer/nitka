import { paragraphSchema } from '@milkdown/kit/preset/commonmark';
import { $nodeSchema } from '@milkdown/kit/utils';

// Milkdown writes an empty paragraph as a lone <br />, and the read view
// shows raw HTML as text. Markdown has no empty paragraphs, so drop them.
export const paragraph = paragraphSchema.extendSchema((prev) => (ctx) => {
	const spec = prev(ctx);
	return {
		...spec,
		toMarkdown: {
			match: spec.toMarkdown.match,
			runner: (state, node) => {
				if (node.content.size) spec.toMarkdown.runner(state, node);
			}
		}
	};
});

type MdNode = { value?: unknown; children?: unknown[] };
const textOf = (n: MdNode): string =>
	typeof n.value === 'string' ? n.value : (n.children ?? []).map((c) => textOf(c as MdNode)).join('');

// A link to an attachment is one piece in the editor: it is moved by
// dragging and removed as a whole. In Markdown it stays a plain link.
export const fileLink = $nodeSchema('file_link', () => ({
	group: 'inline',
	inline: true,
	atom: true,
	selectable: true,
	draggable: true,
	attrs: { href: { default: '', validate: 'string' }, name: { default: '', validate: 'string' } },
	parseDOM: [
		{
			tag: 'a[href^="/files/"]',
			priority: 60,
			getAttrs: (dom) => ({ href: (dom as HTMLElement).getAttribute('href') ?? '', name: dom.textContent ?? '' })
		}
	],
	toDOM: (node) => ['a', { href: node.attrs.href }, node.attrs.name],
	parseMarkdown: {
		match: (node) => node.type === 'link' && typeof node.url === 'string' && node.url.startsWith('/files/'),
		runner: (state, node, type) => {
			state.addNode(type, { href: node.url as string, name: textOf(node) });
		}
	},
	toMarkdown: {
		match: (node) => node.type.name === 'file_link',
		runner: (state, node) => {
			state.addNode('link', [{ type: 'text', value: node.attrs.name }], undefined, { url: node.attrs.href });
		}
	}
}));

// Display width of an image, kept in its address: /files/<id>#w=50.
export const sizes = [
	{ w: '', label: 'Auto', title: 'Its own size, at most the page width' },
	{ w: '25', label: '¼', title: 'A quarter of the page width' },
	{ w: '50', label: '½', title: 'Half of the page width' },
	{ w: '75', label: '¾', title: 'Three quarters of the page width' },
	{ w: '100', label: 'Full', title: 'The whole page width' }
];
export const widthOf = (src: string) => src.match(/#w=(\d+)$/)?.[1] ?? '';
export const withoutWidth = (src: string) => src.replace(/#w=\d+$/, '');
