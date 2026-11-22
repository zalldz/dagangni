import adapter from '@sveltejs/adapter-static';
import { vitePreprocess } from '@sveltejs/vite-plugin-svelte';

/** SPA: semua halaman dirender di HP, hasil build dibundel ke binary Go (backend/web/dist). */
export default {
	preprocess: vitePreprocess({ script: true }), // TS lengkap lewat esbuild (penghapus tipe bawaan Svelte melewatkan parameter opsional)
	kit: {
		adapter: adapter({ pages: '../backend/web/dist', assets: '../backend/web/dist', fallback: 'index.html', strict: false }),
		csp: {
			mode: 'hash',
			directives: {
				'default-src': ['self'],
				'script-src': ['self'],
				'style-src': ['self', 'unsafe-inline'],
				'img-src': ['self', 'data:', 'blob:'],
				'connect-src': ['self'],
				'object-src': ['none'],
				'base-uri': ['self'],
				'form-action': ['self'],
				'frame-ancestors': ['none']
			}
		}
	}
};
