/// <reference types="@sveltejs/kit" />
/// <reference no-default-lib="true"/>
/// <reference lib="esnext" />
/// <reference lib="webworker" />
// Cangkang aplikasi disimpan di HP: kasir tetap bisa membuka Dagangni saat internet mati.
// /api tidak pernah di-cache (data toko selalu segar; offline ditangani antrean di aplikasi).
import { build, files, version } from '$service-worker';

const sw = self as unknown as ServiceWorkerGlobalScope;
const CACHE = `dagangni-${version}`;
const ASET = [...build, ...files, '/'];

sw.addEventListener('install', (e) => {
	e.waitUntil(caches.open(CACHE).then((c) => c.addAll(ASET)).then(() => sw.skipWaiting()));
});
sw.addEventListener('activate', (e) => {
	e.waitUntil(
		caches.keys().then((ks) => Promise.all(ks.filter((k) => k !== CACHE).map((k) => caches.delete(k)))).then(() => sw.clients.claim())
	);
});
sw.addEventListener('fetch', (e) => {
	const url = new URL(e.request.url);
	if (e.request.method !== 'GET' || url.origin !== location.origin || url.pathname.startsWith('/api/')) return;
	if (ASET.includes(url.pathname)) {
		e.respondWith(caches.match(url.pathname).then((r) => r ?? fetch(e.request)));
		return;
	}
	if (e.request.mode === 'navigate') {
		// halaman: coba jaringan dulu (versi terbaru), kalau gagal pakai cangkang dari cache
		e.respondWith(fetch(e.request).catch(async () => (await caches.match('/')) ?? Response.error()));
	}
});
