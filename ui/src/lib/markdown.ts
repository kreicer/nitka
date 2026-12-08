import { Editor, parserCtx, remarkStringifyOptionsCtx, rootCtx, schemaCtx, serializerCtx } from '@milkdown/kit/core';
import { commonmark } from '@milkdown/kit/preset/commonmark';
import { gfm } from '@milkdown/kit/preset/gfm';
import type { Node, Schema } from '@milkdown/kit/prose/model';
import { fileLink, paragraph } from './schema';

// Canonical Markdown style: every editor writes the same file text.
export const canonical = {
	bullet: '-',
	emphasis: '*',
	strong: '*',
	fences: true,
	rule: '-',
	listItemIndent: 'one',
	incrementListMarker: true
} as const;

// The document model of the page text: every editor and the shared draft use
// the same plugins, so the same Markdown gives the same document everywhere.
export const plugins = [commonmark, paragraph, fileLink, gfm].flat();

export type Codec = { schema: Schema; parse: (markdown: string) => Node; serialize: (doc: Node) => string };

let codec: Promise<Codec> | undefined;

// Markdown to the document and back, without an editor on the screen.
export function getCodec(): Promise<Codec> {
	codec ??= Editor.make()
		.config((ctx) => {
			ctx.set(rootCtx, document.createElement('div'));
			ctx.update(remarkStringifyOptionsCtx, (prev) => ({ ...prev, ...canonical }));
		})
		.use(plugins)
		.create()
		.then((e) =>
			e.action((ctx) => {
				const parser = ctx.get(parserCtx);
				const serializer = ctx.get(serializerCtx);
				return { schema: ctx.get(schemaCtx), parse: (md: string) => parser(md), serialize: (doc: Node) => serializer(doc) };
			})
		);
	return codec;
}
