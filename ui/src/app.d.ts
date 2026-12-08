// See https://svelte.dev/docs/kit/types#app.d.ts
// for information about these interfaces
declare global {
	namespace App {
		// interface Error {}
		// interface Locals {}
		// interface PageData {}
		interface PageState {
			// open is the page shown over the domain field.
			open?: string;
		}
		// interface Platform {}
	}
}

export {};
