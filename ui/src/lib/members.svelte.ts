import { get, type Member } from './api';

// Members of the wiki by login, loaded once for user cards.
export const people = $state<{ byLogin: Record<string, Member> }>({ byLogin: {} });

let loading: Promise<void> | null = null;

export function loadPeople(fresh = false): Promise<void> {
	if (!loading || fresh) {
		loading = get<{ members: Member[] }>('/members')
			.then((r) => {
				people.byLogin = Object.fromEntries(r.members.map((m) => [m.login, m]));
			})
			.catch(() => {
				loading = null;
			});
	}
	return loading;
}
