<script lang="ts">
	// Menu untuk pelanggan: scan QR meja (?meja=N) atau link pesan antar. Tanpa login, tanpa aplikasi.
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { api, rp, pesan as pesanGalat, ambil, simpan } from '$lib/api';

	const kode = page.params.kode!;
	const meja = parseInt(page.url.searchParams.get('meja') ?? '0', 10) || 0;
	let toko = $state<any>(null);
	let menu = $state<any[]>([]);
	let galat = $state('');
	let kat = $state('Semua');
	let isi = $state<Record<number, number>>({});
	let form = $state(ambil('dg_pelanggan', { nama: '', hp: '', alamat: '' }));
	let catatan = $state('');
	let bayar = $state('tunai');
	let langkah = $state<'menu' | 'data'>('menu');
	let sibuk = $state(false);

	onMount(async () => {
		try {
			const r = await api(`publik/toko/${kode}/menu`);
			toko = r.toko;
			menu = r.menu;
		} catch (e) {
			galat = pesanGalat(e);
		}
	});

	const kategori = $derived([...new Set(menu.map((m) => m.kategori))]);
	const daftar = $derived(menu.filter((m) => kat === 'Semua' || m.kategori === kat));
	const pilihan = $derived(Object.entries(isi).map(([id, n]) => ({ m: menu.find((x) => x.id === +id), n })).filter((x) => x.m));
	const subtotal = $derived(pilihan.reduce((a, x) => a + x.m.harga * x.n, 0));
	const pajak = $derived(toko ? Math.round((subtotal * toko.pajak_persen) / 100) : 0);
	const ongkir = $derived(meja ? 0 : (toko?.ongkir ?? 0));
	const jumlah = $derived(pilihan.reduce((a, x) => a + x.n, 0));
	const buka = $derived(toko && (meja ? toko.meja_aktif : toko.antar_aktif));

	function ubah(id: number, d: number) {
		const n = (isi[id] ?? 0) + d;
		if (n <= 0) delete isi[id];
		else if (n <= 99) isi[id] = n;
	}

	async function kirim(e: SubmitEvent) {
		e.preventDefault();
		galat = '';
		sibuk = true;
		try {
			simpan('dg_pelanggan', form); // pesan berikutnya tidak perlu mengetik ulang
			const r = await api(`publik/toko/${kode}/pesan`, {
				meja, ...form, catatan, bayar, items: pilihan.map((x) => ({ id: x.m.id, qty: x.n }))
			});
			goto(`/lacak/${r.kode}`);
		} catch (err) {
			galat = pesanGalat(err);
		} finally {
			sibuk = false;
		}
	}
	const label: Record<string, string> = { tunai: '💵 Tunai', qris: 'QRIS', transfer: 'Transfer' };
</script>

<svelte:head><title>{toko ? `Menu ${toko.nama}` : 'Menu'}</title></svelte:head>

<main class="pel">
	{#if !toko}
		<div class="kosong">{#if galat}<b>{galat}</b>Periksa kembali link atau QR-nya.{:else}Memuat menu…{/if}</div>
	{:else}
		<header>
			<h1>{toko.nama}</h1>
			<p class="redup">{meja ? `Meja ${meja}` : '🛵 Pesan antar'}{toko.alamat ? ` · ${toko.alamat}` : ''}</p>
		</header>

		{#if !buka}
			<div class="kosong"><b>{meja ? 'Pesan dari meja sedang tidak aktif' : 'Pesan antar sedang tutup'}</b>Silakan pesan langsung ke kasir.</div>
		{:else if langkah === 'menu'}
			{#if kategori.length > 1}
				<div class="chip" role="radiogroup" aria-label="Kategori">
					{#each ['Semua', ...kategori] as k}
						<button role="radio" aria-checked={kat === k} class:aktif={kat === k} onclick={() => (kat = k)}>{k}</button>
					{/each}
				</div>
			{/if}
			<ul class="menu">
				{#each daftar as m (m.id)}
					<li class="kartu">
						{#if m.gambar}<img src={m.gambar} alt="" loading="lazy" width="88" height="88" />{:else}<span class="ikon" aria-hidden="true">{m.kategori === 'Minuman' ? '🥤' : '🍽️'}</span>{/if}
						<div class="isi"><b>{m.nama}</b><div class="harga">{rp(m.harga)}</div></div>
						{#if isi[m.id]}
							<div class="baris jumlah">
								<button aria-label="Kurangi {m.nama}" onclick={() => ubah(m.id, -1)}>−</button>
								<b>{isi[m.id]}</b>
								<button aria-label="Tambah {m.nama}" onclick={() => ubah(m.id, 1)}>+</button>
							</div>
						{:else}
							<button class="utama" onclick={() => ubah(m.id, 1)}>Tambah</button>
						{/if}
					</li>
				{:else}
					<li class="kosong"><b>Menu sedang kosong</b></li>
				{/each}
			</ul>
			{#if jumlah}
				<div class="bar"><button class="utama besar" onclick={() => (langkah = 'data')}><span>{jumlah} menu</span><b>{rp(subtotal)}</b><span>Lanjut →</span></button></div>
			{/if}
		{:else}
			<form class="kartu tumpuk" onsubmit={kirim}>
				<button type="button" class="datar kecil" onclick={() => (langkah = 'menu')}>← Ubah pesanan</button>
				<div class="ringkas">
					{#each pilihan as x}<div class="antara"><span>{x.n}× {x.m.nama}</span><span>{rp(x.m.harga * x.n)}</span></div>{/each}
					{#if pajak}<div class="antara redup"><span>Pajak</span><span>{rp(pajak)}</span></div>{/if}
					{#if ongkir}<div class="antara redup"><span>Ongkir</span><span>{rp(ongkir)}</span></div>{/if}
					<div class="antara total"><span>Total</span><span>{rp(subtotal + pajak + ongkir)}</span></div>
				</div>
				<div><label for="n">Nama</label><input id="n" bind:value={form.nama} required maxlength="40" autocomplete="name" /></div>
				{#if !meja}
					<div><label for="h">Nomor HP / WhatsApp</label><input id="h" bind:value={form.hp} required type="tel" inputmode="tel" autocomplete="tel" minlength="8" maxlength="20" /></div>
					<div><label for="a">Alamat lengkap</label><textarea id="a" bind:value={form.alamat} required minlength="5" maxlength="200" rows="2" autocomplete="street-address"></textarea></div>
				{/if}
				<div><label for="c">Catatan (opsional)</label><input id="c" bind:value={catatan} maxlength="200" placeholder="mis. tidak pedas" /></div>
				<div>
					<span class="label">Bayar dengan</span>
					<div class="segmen" role="radiogroup" aria-label="Cara bayar">
						{#each toko.bayar as b}<label><input type="radio" bind:group={bayar} value={b} /><span>{label[b]}</span></label>{/each}
					</div>
				</div>
				<div class="galat" role="alert">{galat}</div>
				<button class="utama besar penuh" disabled={sibuk}>{sibuk ? 'Mengirim…' : 'Kirim pesanan'}</button>
			</form>
		{/if}
	{/if}
</main>

<style>
	.pel { max-width: 640px; margin: 0 auto; padding: max(1rem, env(safe-area-inset-top)) 1rem 7rem; }
	header h1 { font-size: 1.6rem; margin: .5rem 0 .1rem; }
	.chip { display: flex; gap: .4rem; overflow-x: auto; padding: .75rem 0; scrollbar-width: none; }
	.chip button { min-height: 40px; border-radius: 99px; white-space: nowrap; }
	.chip .aktif { background: var(--teks); color: var(--bg); }
	.menu { list-style: none; padding: 0; margin: .5rem 0; display: grid; gap: .6rem; }
	.menu li.kartu { display: flex; gap: .75rem; align-items: center; padding: .6rem; }
	.menu img, .ikon { width: 72px; height: 72px; border-radius: var(--r); object-fit: cover; flex: none; display: grid; place-items: center; font-size: 2rem; background: var(--kartu-2); }
	.menu .isi { flex: 1; min-width: 0; }
	.harga { color: var(--aksen); font-weight: 800; }
	.jumlah button { width: 44px; padding: 0; font-size: 1.2rem; }
	.jumlah b { min-width: 2ch; text-align: center; }
	.bar { position: fixed; inset: auto 0 0; padding: .75rem 1rem calc(.75rem + env(safe-area-inset-bottom)); background: color-mix(in oklab, var(--bg) 92%, transparent); backdrop-filter: blur(8px); border-top: 1px solid var(--garis); }
	.besar { width: 100%; min-height: 56px; display: flex; justify-content: space-between; align-items: center; gap: .75rem; font-size: 1.05rem; }
	.penuh { width: 100%; }
	.ringkas { background: var(--kartu-2); border-radius: var(--r); padding: .75rem 1rem; display: grid; gap: .2rem; }
	.total { font-weight: 800; font-size: 1.2rem; border-top: 1px solid var(--garis); padding-top: .4rem; margin-top: .2rem; }
	.label { display: block; font-weight: 600; font-size: .95rem; margin-bottom: .3rem; }
</style>
