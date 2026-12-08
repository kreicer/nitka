// Copies Phosphor duotone icons to static/icons/ph and writes a catalog for the picker.
import { icons } from '@phosphor-icons/core';
import { copyFileSync, mkdirSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';

const assets = new URL('../node_modules/@phosphor-icons/core/assets/duotone/', import.meta.url).pathname;
const out = new URL('../static/icons/ph/', import.meta.url).pathname;
mkdirSync(out, { recursive: true });

const catalog = icons.map((i) => {
	copyFileSync(join(assets, `${i.name}-duotone.svg`), join(out, `${i.name}.svg`));
	return { n: i.name, c: i.categories, t: i.tags.filter((t) => !t.startsWith('*')) };
});
writeFileSync(join(out, 'catalog.json'), JSON.stringify(catalog));
console.log(`icons: ${catalog.length}`);
