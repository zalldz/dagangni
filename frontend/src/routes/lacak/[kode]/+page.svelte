<script lang="ts">
	// Status pesanan untuk pelanggan; diperbarui otomatis.
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { api, rp, pesan, jam } from '$lib/api';

	const kode = page.params.kode!;
	let p = $state<any>(null);
	let toko = $state<any>(null);
	let galat = $state('');

	async function muat() {
		try {
			const r = await api(`publik/pesanan/${kode}`);
			p = r.pesanan;
			toko = r.toko;
			galat = '';
		} catch (e) {
			galat = pesan(e);
		}
	}
	onMount(() => {
		muat();
		const t = setInterval(() => p?.status !== 'selesai' && p?.status !== 'batal' && muat(), 10_000);
		return () => clearInterval(t);
	});
	const langkah = $derived(p?.meja ? ['baru', 'diproses', 'selesai'] : ['baru', 'diproses', 'diantar', 'selesai']);
	const teks: Record<string, string> = { baru: 'Terkirim', diproses: 'Sedang disiapkan', diantar: 'Sedang diantar', selesai: 'Selesai', batal: 'Dibatalkan' };
</script>

<svelte:head><title>Pesanan {toko?.nama ?? ''}</title></svelte:head>

<main class="lacak">
	{#if !p}
		<div class="kosong">{galat ? galat : 'Memuat…'}</div>
	{:else}
		<h1>{toko.nama}</h1>
		<p class="redup">{p.meja ? `Meja ${p.meja}` : 'Pesan antar'} · {p.nama} · {jam(p.waktu)}</p>

		{#if p.status === 'batal'}
			<div class="kartu batal"><b>Pesanan dibatalkan toko.</b> Hubungi toko bila ada pertanyaan.</div>
		{:else}
			<ol class="langkah" aria-label="Status pesanan">
				{#each langkah as l, i}
					<li class:sudah={langkah.indexOf(p.status) >= i} aria-current={p.status === l ? 'step' : undefined}>{teks[l]}</li>
				{/each}
			</ol>
		{/if}

		<section class="kartu">
			{#each p.items as it}<div class="antara"><span>{it.qty}× {it.nama}</span><span>{rp(it.harga * it.qty)}</span></div>{/each}
			{#if p.ongkir}<div class="antara redup"><span>Ongkir</span><span>{rp(p.ongkir)}</span></div>{/if}
			<div class="antara total"><span>Total</span><span>{rp(p.total)}</span></div>
		</section>

		{#if p.status !== 'batal' && p.status !== 'selesai'}
			{#if p.bayar === 'qris'}
				<figure class="qris">
					<img src="/api/publik/pesanan/{kode}/qris.png" alt="QRIS pembayaran {rp(p.total)}" width="260" height="260" />
					<figcaption>Scan dengan aplikasi bank / e-wallet. Nominal sudah terisi.</figcaption>
				</figure>
			{:else if p.bayar === 'transfer'}
				<div class="kartu"><b>Transfer {rp(p.total)}</b> ke {toko.rekening}</div>
			{:else}
				<p class="redup">Bayar tunai {p.meja ? 'ke kasir' : 'ke kurir saat pesanan sampai'}.</p>
			{/if}
		{/if}
		<p class="bantuan">Halaman ini diperbarui otomatis. Simpan link ini untuk cek status.</p>
	{/if}
</main>

<style>
	.lacak { max-width: 560px; margin: 0 auto; padding: max(1.5rem, env(safe-area-inset-top)) 1rem 2rem; display: grid; gap: .9rem; }
	h1 { margin: 0; font-size: 1.5rem; }
	.langkah { list-style: none; padding: 0; margin: 0; display: flex; gap: .3rem; }
	.langkah li { flex: 1; text-align: center; font-size: .82rem; font-weight: 700; padding: .6rem .25rem; border-radius: var(--r); background: var(--kartu-2); color: var(--redup); }
	.langkah li.sudah { background: var(--hijau-lembut); color: var(--hijau); }
	.langkah li[aria-current='step'] { outline: 2px solid var(--hijau); }
	section { display: grid; gap: .25rem; }
	.total { font-weight: 800; font-size: 1.2rem; border-top: 1px solid var(--garis); padding-top: .4rem; }
	.batal { background: var(--merah-lembut); }
	.qris { margin: 0; text-align: center; background: #fff; color: #222; border-radius: var(--r); padding: .75rem; }
	.qris img { width: min(260px, 70vw); height: auto; image-rendering: pixelated; }
</style>
