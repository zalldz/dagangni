<script lang="ts">
	import '../app.css';
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { app, muatMe, kirimAntre, muatProduk } from '$lib/app.svelte';
	import Masuk from '$lib/Masuk.svelte';

	let { children } = $props();

	// halaman pelanggan (menu & status pesanan) tidak perlu login
	const publik = $derived(/^\/(pesan|lacak|super)(\/|$)/.test(page.url.pathname)); // super: login sendiri

	onMount(() => {
		if (publik) return;
		muatMe().then(() => app.me && (kirimAntre(), muatProduk().catch(() => {})));
		const online = () => { app.online = true; kirimAntre(); };
		const offline = () => (app.online = false);
		addEventListener('online', online);
		addEventListener('offline', offline);
		const t = setInterval(() => app.antre.length && kirimAntre(), 30_000); // sinyal kembali tanpa event 'online'
		return () => { removeEventListener('online', online); removeEventListener('offline', offline); clearInterval(t); };
	});

	const owner = $derived(app.me?.pengguna.peran === 'owner');
	const menu = $derived([
		{ href: '/', label: 'Kasir', ikon: '🛒' },
		{ href: '/riwayat', label: 'Riwayat', ikon: '🧾' },
		...(owner ? [{ href: '/laporan', label: 'Laporan', ikon: '📊' }, { href: '/kelola', label: 'Kelola', ikon: '⚙️' }] : [])
	]);
	const antreSaya = $derived(app.antre.filter((a) => a.pengguna_id === app.me?.pengguna.id).length);
</script>

{#if publik}
	{@render children()}
{:else if !app.siap}
	<div class="muat" aria-busy="true">Memuat…</div>
{:else if !app.me}
	<Masuk />
{:else}
	<header>
		<div class="isi">
			<b>{app.me.pengguna.nama_toko}</b>
			<span class="redup">· {app.me.pengguna.nama}</span>
		</div>
		{#if !app.online}
			<span class="lencana kuning" role="status">Offline{antreSaya ? ` · ${antreSaya} menunggu` : ''}</span>
		{:else if antreSaya}
			<span class="lencana kuning" role="status">Mengirim {antreSaya}…</span>
		{/if}
	</header>
	<main>{@render children()}</main>
	<nav aria-label="Menu utama">
		{#each menu as m}
			<a href={m.href} aria-current={page.url.pathname === m.href ? 'page' : undefined}>
				<span aria-hidden="true">{m.ikon}</span>{m.label}
			</a>
		{/each}
	</nav>
{/if}

<style>
	.muat { display: grid; place-items: center; min-height: 100dvh; color: var(--redup); }
	header {
		position: sticky; top: 0; z-index: 5; display: flex; align-items: center; gap: .5rem;
		padding: max(.6rem, env(safe-area-inset-top)) 1rem .6rem; background: color-mix(in oklab, var(--bg) 88%, transparent);
		backdrop-filter: blur(10px); border-bottom: 1px solid var(--garis);
	}
	header .isi { flex: 1; min-width: 0; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
	main { max-width: 960px; margin: 0 auto; padding: 1rem 1rem calc(84px + env(safe-area-inset-bottom)); }
	nav {
		position: fixed; inset: auto 0 0; z-index: 5; display: flex; justify-content: center;
		background: var(--kartu); border-top: 1px solid var(--garis); padding-bottom: env(safe-area-inset-bottom);
	}
	nav a {
		flex: 1; max-width: 160px; display: grid; justify-items: center; gap: 2px; padding: .5rem 0 .55rem;
		min-height: 60px; color: var(--redup); text-decoration: none; font-size: .78rem; font-weight: 600;
	}
	nav a span { font-size: 1.35rem; line-height: 1; }
	nav a[aria-current='page'] { color: var(--aksen); }
</style>
