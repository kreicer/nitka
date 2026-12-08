import { get, type DomainStyle, type PageRef } from './api';

// All pages of the wiki, shared by the panel, search and the new page dialog,
// and the look of domains from domains.yaml.
export const wiki = $state({
	pages: [] as PageRef[],
	domains: {} as Record<string, DomainStyle>,
	colors: [] as string[],
	loaded: false
});

export async function loadPages() {
	const [p, d] = await Promise.all([
		get<{ pages: PageRef[] }>('/pages'),
		get<{ domains: Record<string, DomainStyle>; colors: string[] }>('/domains')
	]);
	wiki.pages = p.pages;
	wiki.domains = d.domains;
	wiki.colors = d.colors;
	wiki.loaded = true;
}

// The color name of a domain: chosen in domains.yaml, or picked from the name
// so every new domain gets its own color without a commit. "none" is no color.
export function colorName(domain: string): string {
	const c = wiki.domains[domain]?.color;
	if (c) return c === 'none' ? '' : c;
	if (!domain || !wiki.colors.length) return '';
	const h = [...domain].reduce((h, ch) => (h * 31 + ch.codePointAt(0)!) >>> 0, 7);
	return wiki.colors[h % wiki.colors.length];
}

// Icons of pages take the color of their domain.
export function colorOf(domain: string): string | undefined {
	const c = colorName(domain);
	return c ? `var(--c-${c})` : undefined;
}
