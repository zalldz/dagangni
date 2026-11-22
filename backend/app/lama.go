package app

import (
	"net/http"
	"strconv"
	"strings"
)

// Alamat lama laporin tetap hidup setelah pindah: QR meja yang sudah ditempel, link pesan antar yang sudah
// dibagikan, dan bookmark kasir diarahkan ke halaman Dagangni toko hasil impor (LAPORIN_KODE).

// swPembersih menggantikan service worker laporin di HP kasir: buang cache lama, lepas diri, muat ulang ke Dagangni.
const swPembersih = `self.addEventListener('install', () => self.skipWaiting());
self.addEventListener('activate', (e) => e.waitUntil((async () => {
	for (const k of await caches.keys()) await caches.delete(k);
	await self.registration.unregister();
	for (const c of await self.clients.matchAll({ type: 'window' })) c.navigate('/');
})()));`

func (s *Server) pasangAlamatLama(m *http.ServeMux, kode string) {
	alih := func(tujuan func(r *http.Request) string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, tujuan(r), http.StatusFound) }
	}
	// bookmark kasir lama: kode toko ikut, jadi kasir tidak perlu mengetiknya
	m.HandleFunc("GET /pos/{$}", alih(func(*http.Request) string { return "/?toko=" + kode }))
	m.HandleFunc("GET /pos", alih(func(*http.Request) string { return "/?toko=" + kode }))
	m.HandleFunc("GET /pos/antar", alih(func(*http.Request) string { return "/pesan/" + kode }))
	m.HandleFunc("GET /pos/meja/{no}", alih(func(r *http.Request) string {
		if n, err := strconv.Atoi(r.PathValue("no")); err == nil && n > 0 && n < 1000 {
			return "/pesan/" + kode + "?meja=" + strconv.Itoa(n)
		}
		return "/pesan/" + kode
	}))
	// status pesanan antar lama (kode diimpor dengan awalan kode toko)
	m.HandleFunc("GET /pos/pesanan/{kode}", alih(func(r *http.Request) string {
		return "/lacak/" + kode + "-" + strings.ToLower(r.PathValue("kode"))
	}))
	m.HandleFunc("GET /pos/sw.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Service-Worker-Allowed", "/pos/")
		_, _ = w.Write([]byte(swPembersih))
	})
	// sisa alamat /pos/... lainnya (aset, API lama dari halaman laporin yang masih terbuka): ke beranda
	m.HandleFunc("/pos/", alih(func(*http.Request) string { return "/" }))
}
