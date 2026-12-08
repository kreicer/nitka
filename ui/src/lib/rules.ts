export type Rule = { text: string; ok: boolean };

// The same limits the server checks; the server stays the authority.
const loginChars = /^[\p{L}\p{N}._-]+$/u;
const chars = (s: string) => [...s].length;

export function loginRules(login: string): Rule[] {
	const v = login.trim();
	return [
		{ text: 'Letters, digits, dot, hyphen or underscore; no spaces', ok: v === '' || loginChars.test(v) },
		{ text: 'From 3 to 64 characters', ok: chars(v) >= 3 && chars(v) <= 64 }
	];
}

export function passwordRules(password: string, confirm?: string): Rule[] {
	const rules = [
		{ text: 'From 12 to 72 characters', ok: chars(password) >= 12 && chars(password) <= 72 },
		{ text: 'Only Latin letters, digits, signs and spaces', ok: /^[ -~]*$/.test(password) },
		{ text: 'At least one Latin letter', ok: /[A-Za-z]/.test(password) },
		{ text: 'At least one digit', ok: /[0-9]/.test(password) },
		{ text: 'At least one sign, such as ! ? - _ #', ok: /[!-/:-@[-`{-~]/.test(password) }
	];
	if (confirm !== undefined) rules.push({ text: 'Both new passwords match', ok: confirm === password && password !== '' });
	return rules;
}

export function keyNameRules(name: string, taken: string[]): Rule[] {
	const v = name.trim();
	return [
		{ text: 'From 1 to 64 characters, any letters and signs', ok: chars(v) >= 1 && chars(v) <= 64 },
		{ text: 'Not used by another of your keys', ok: !taken.includes(v) }
	];
}

export const valid = (rules: Rule[]) => rules.every((r) => r.ok);
