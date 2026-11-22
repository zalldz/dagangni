<script lang="ts">
	// Panel superadmin: semua toko & penggunanya. Aksi berbahaya minta kode 2FA baru.
	import { onMount } from 'svelte';
	import { api, pesan, tanggalJam, GagalApi } from '$lib/api';
	import Lembar from '$lib/Lembar.svelte';

	let aku = $state<string | null>(null);
	let siap = $state(false);
	let tab = $state<'toko' | 'log'>('toko');
	let toko = $state<any[]>([]);
	let log = $state<any[]>([]);
	let galat = $state('');
	let f = $state({ nama: '', password: '', kode: '' });

	async function muat() {
		galat = '';
		try {
			if (tab === 'toko') toko = (await api('super/toko')).toko;
			else log = (await api('super/audit')).audit;
		} catch (e) {
			if (e instanceof GagalApi && e.status === 401) aku = null;
			galat = pesan(e);
		}
	}
	onMount(async () => {
		try {
			aku = (await api('super/aku')).nama;
			await muat();
		} catch {
			aku = null;
		}
		siap = true;
	});

	async function masuk(e: SubmitEvent) {
		e.preventDefault();
		galat = '';
		try {
			aku = (await api('super/masuk', { nama: f.nama, password: f.password, kode: f.kode })).nama;
			f = { nama: '', password: '', kode: '' };
			await muat();
		} catch (err) {
			galat = pesan(err);
			f.kode = '';
		}
	}
	async function keluar() {
		await api('super/keluar', {});
		aku = null;
	}

	// ---- detail toko ----
	let lembar = $state(false);
	let pilih = $state<any>(null);
	let pengguna = $state<any[]>([]);
	let g2 = $state('');
	let pinBaru = $state('');
	let konfirmasi = $state('');
	let kode2fa = $state('');
	let tanya = $state<null | { judul: string; jalan: () => Promise<void>; butuhKode?: boolean }>(null);

	async function buka(t: any) {
		pilih = t;
		g2 = pinBaru = konfirmasi = kode2fa = '';
		tanya = null;
		lembar = true;
		pengguna = (await api(`super/toko/${t.id}/pengguna`)).pengguna;
	}
	async function aksiToko(aksi: string) {
		await api(`super/toko/${pilih.id}`, { aksi, konfirmasi, kode_2fa: kode2fa });
		if (aksi === 'hapus') lembar = false;
		else pilih = { ...pilih, aktif: aksi === 'aktifkan' };
		await muat();
	}
	async function aksiPengguna(p: any, aksi: string) {
		const r = await api(`super/pengguna/${p.id}`, { aksi, kode_2fa: kode2fa });
		if (r.pin_baru) pinBaru = `PIN baru ${p.nama}: ${r.pin_baru} — berikan ke orangnya, tidak ditampilkan lagi.`;
		pengguna = (await api(`super/toko/${pilih.id}/pengguna`)).pengguna;
		await muat();
	}
	async function jalankan() {
		g2 = '';
		try {
			await tanya!.jalan();
			tanya = null;
			kode2fa = konfirmasi = '';
		} catch (e) {
			g2 = pesan(e);
			kode2fa = '';
		}
	}
	const minta = (judul: string, jalan: () => Promise<void>, butuhKode = true) => {
		g2 = '';
		kode2fa = konfirmasi = '';
		tanya = { judul, jalan, butuhKode };
	};
</script>

<svelte:head><title>Superadmin · Dagangni</title><meta name="robots" content="noindex" /></svelte:head>

<main class="sa">
	{#if !siap}
		<p class="redup">Memuat…</p>
	{:else if !aku}
		<h1>Superadmin</h1>
		<form class="kartu tumpuk" onsubmit={masuk}>
			<div><label for="n">Nama</label><input id="n" bind:value={f.nama} required autocomplete="username" autocapitalize="none" autocorrect="off" spellcheck="false" /></div>
			<div><label for="p">Password</label><input id="p" type="password" bind:value={f.password} required autocomplete="current-password" /></div>
			<div><label for="k">Kode 2FA (6 angka)</label><input id="k" bind:value={f.kode} required inputmode="numeric" maxlength="6" autocomplete="one-time-code" class="kode" /></div>
			<div class="galat" role="alert">{galat}</div>
			<button class="utama">Masuk</button>
		</form>
	{:else}
		<div class="antara kepala">
			<h1>Superadmin</h1>
			<span class="redup">{aku} · <button class="datar kecil" onclick={keluar}>Keluar</button></span>
		</div>
		<div class="segmen" role="radiogroup" aria-label="Bagian">
			<label><input type="radio" bind:group={tab} value="toko" onchange={muat} /><span>Toko ({toko.length})</span></label>
			<label><input type="radio" bind:group={tab} value="log" onchange={muat} /><span>Log superadmin</span></label>
		</div>
		<div class="galat" role="alert">{galat}</div>

		{#if tab === 'toko'}
			<ul class="daftar">
				{#each toko as t (t.id)}
					<li>
						<button class="kartu baris-t" onclick={() => buka(t)}>
							<span class="isi">
								<b>{t.nama}</b> {#if !t.aktif}<span class="lencana merah">Dibekukan</span>{/if}
								<span class="redup">{t.kode} · dibuat {tanggalJam(t.dibuat)}</span>
								<span class="redup">{t.pengguna} pengguna · {t.produk} produk · {t.transaksi} transaksi{t.terakhir ? ` · terakhir ${tanggalJam(t.terakhir)}` : ''}{t.telegram ? ' · Telegram' : ''}</span>
							</span>
							{#if t.transaksi === 0 && t.produk === 0}<span class="lencana kuning">Kosong</span>{/if}
						</button>
					</li>
				{/each}
			</ul>
		{:else}
			{#each log as a}
				<div class="log"><b>{a.aksi}</b> {a.detail}<div class="redup">{tanggalJam(a.waktu)} · {a.superadmin} · IP {a.ip}</div></div>
			{:else}<p class="redup">Belum ada.</p>{/each}
		{/if}
	{/if}
</main>

<Lembar bind:buka={lembar} judul={pilih ? pilih.nama : ''}>
	{#if pilih}
		<div class="tumpuk">
			<p class="redup">{pilih.kode} · {pilih.transaksi} transaksi · {pilih.produk} produk</p>
			{#if pinBaru}<p class="lencana hijau pin" role="status">{pinBaru}</p>{/if}

			<h3>Pengguna</h3>
			{#each pengguna as p (p.id)}
				<div class="peng">
					<div><b>{p.nama}</b> <span class="redup">{p.peran === 'owner' ? 'Pemilik' : 'Kasir'}{p.aktif ? '' : ' · nonaktif'} · {p.riwayat} riwayat</span></div>
					<div class="baris aksi">
						<button class="kecil" onclick={() => minta(`${p.aktif ? 'Nonaktifkan' : 'Aktifkan'} ${p.nama}?`, () => aksiPengguna(p, p.aktif ? 'nonaktifkan' : 'aktifkan'), false)}>{p.aktif ? 'Nonaktifkan' : 'Aktifkan'}</button>
						<button class="kecil" onclick={() => minta(`Buat PIN baru untuk ${p.nama}?`, () => aksiPengguna(p, 'reset_pin'))}>Reset PIN</button>
						<button class="kecil bahaya" onclick={() => minta(`Hapus pengguna ${p.nama}?`, () => aksiPengguna(p, 'hapus'))}>Hapus</button>
					</div>
				</div>
			{/each}

			<h3>Toko</h3>
			<div class="baris aksi">
				<button onclick={() => minta(pilih.aktif ? `Bekukan ${pilih.nama}? Semua HP toko ini keluar, data tetap ada.` : `Aktifkan lagi ${pilih.nama}?`, () => aksiToko(pilih.aktif ? 'bekukan' : 'aktifkan'), false)}>{pilih.aktif ? 'Bekukan toko' : 'Aktifkan toko'}</button>
				<button class="bahaya" onclick={() => minta(`Hapus ${pilih.nama} beserta SEMUA datanya (${pilih.transaksi} transaksi)? Tidak bisa dibatalkan.`, () => aksiToko('hapus'))}>Hapus toko</button>
			</div>

			{#if tanya}
				<div class="konfirm tumpuk" role="alertdialog" aria-label="Konfirmasi">
					<b>{tanya.judul}</b>
					{#if tanya.judul.startsWith('Hapus ' + pilih.nama)}
						<div><label for="kf">Ketik kode toko <code>{pilih.kode}</code></label><input id="kf" bind:value={konfirmasi} autocomplete="off" autocapitalize="none" spellcheck="false" /></div>
					{/if}
					{#if tanya.butuhKode}
						<div><label for="k2">Kode 2FA baru (6 angka)</label><input id="k2" bind:value={kode2fa} inputmode="numeric" maxlength="6" autocomplete="one-time-code" class="kode" /></div>
					{/if}
					<div class="galat" role="alert">{g2}</div>
					<div class="kaki"><button onclick={() => (tanya = null)}>Batal</button><button class="utama" onclick={jalankan}>Ya, lanjutkan</button></div>
				</div>
			{/if}
		</div>
	{/if}
</Lembar>

<style>
	.sa { max-width: 760px; margin: 0 auto; padding: 1.5rem 1rem 3rem; display: grid; gap: 1rem; }
	.kepala h1 { margin: 0; }
	.daftar { list-style: none; padding: 0; margin: 0; display: grid; gap: .5rem; }
	.baris-t { width: 100%; display: flex; gap: .75rem; align-items: center; text-align: left; font-weight: 400; }
	.baris-t .isi { flex: 1; display: grid; gap: .1rem; }
	.log { padding: .6rem 0; border-bottom: 1px solid var(--garis); }
	.peng { padding: .5rem 0; border-bottom: 1px solid var(--garis); }
	.aksi { flex-wrap: wrap; margin-top: .35rem; }
	.konfirm { background: var(--merah-lembut); padding: .9rem; border-radius: var(--r); }
	.kode { font-size: 1.4rem; letter-spacing: .3em; text-align: center; }
	.pin { display: block; padding: .6rem; font-size: 1rem; }
	h3 { margin-top: .5rem; }
</style>
