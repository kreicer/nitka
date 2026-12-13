import { get, type User } from './api';

export const session = $state({
	loaded: false,
	needsSetup: false,
	user: null as User | null,
	// The wiki requires two-factor sign-in and this user has it off.
	twoFactorDue: false,
	// Anyone may read the wiki without signing in.
	public: false,
	searchOpen: false,
	newPageOpen: false,
	panelOpen: false,
	// Bumped after changes so the panel reloads pages.
	changes: 0
});

export async function loadSession() {
	const s = await get<{ needs_setup: boolean; user: User | null; two_factor_due?: boolean; public: boolean }>('/auth/state');
	session.needsSetup = s.needs_setup;
	session.user = s.user;
	session.twoFactorDue = !!s.two_factor_due;
	session.public = s.public;
	session.loaded = true;
}
