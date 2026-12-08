import { get, type User } from './api';

export const session = $state({
	loaded: false,
	needsSetup: false,
	user: null as User | null,
	searchOpen: false,
	newPageOpen: false,
	panelOpen: false,
	// Bumped after changes so the panel reloads pages.
	changes: 0
});

export async function loadSession() {
	const s = await get<{ needs_setup: boolean; user: User | null }>('/auth/state');
	session.needsSetup = s.needs_setup;
	session.user = s.user;
	session.loaded = true;
}
