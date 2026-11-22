declare global {
	namespace App {}
}
declare module 'svelte/elements' {
	interface HTMLDialogAttributes {
		closedby?: 'any' | 'closerequest' | 'none';
	}
}
export {};
