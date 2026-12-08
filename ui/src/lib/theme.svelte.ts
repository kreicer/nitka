export type ThemeMode = 'system' | 'light' | 'dark';

const media = matchMedia('(prefers-color-scheme: dark)');
const saved = localStorage.getItem('theme');

export const theme = $state({
	mode: (saved === 'light' || saved === 'dark' ? saved : 'system') as ThemeMode,
	dark: false
});

function apply() {
	theme.dark = theme.mode === 'system' ? media.matches : theme.mode === 'dark';
	document.documentElement.dataset.theme = theme.dark ? 'dark' : 'light';
}

export function setTheme(mode: ThemeMode) {
	theme.mode = mode;
	if (mode === 'system') localStorage.removeItem('theme');
	else localStorage.setItem('theme', mode);
	apply();
}

media.addEventListener('change', apply);
apply();
