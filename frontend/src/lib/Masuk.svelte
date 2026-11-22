<script lang="ts">
	import { api, ambil, simpan, pesan } from './api';
	import { muatMe } from './app.svelte';

	// ?toko=<kode> dari link/bookmark toko (mis. alamat lama laporin): kode toko langsung terisi
	const dariLink = new URLSearchParams(location.search).get('toko')?.trim().toLowerCase() ?? '';
	if (dariLink) simpan('dg_kode', dariLink);
	// selalu mulai dari Masuk: daftar toko baru hanya lewat tautan kecil (supaya kasir tidak membuat toko tanpa sengaja)
	let mode = $state<'masuk' | 'daftar'>('masuk');
	let kode = $state(ambil('dg_kode', ''));
	let gantiToko = $state(!ambil('dg_kode', ''));
	let nama = $state('');
	let pin = $state('');
	let namaToko = $state('');
	let pin2 = $state('');
	let galat = $state('');
	let sibuk = $state(false);
	let kodeBaru = $state('');
	// nama yang pernah login di HP ini: cukup ketuk, tidak perlu mengetik
	const terakhir: string[] = ambil('dg_nama', []);

	async function masuk(e: SubmitEvent) {
		e.preventDefault();
		galat = '';
		sibuk = true;
		try {
			await api('login', { kode_toko: kode.trim(), nama: nama.trim(), pin });
			simpan('dg_nama', [nama.trim(), ...terakhir.filter((n) => n.toLowerCase() !== nama.trim().toLowerCase())].slice(0, 6));
			await muatMe();
		} catch (err) {
			galat = pesan(err);
			pin = '';
		} finally {
			sibuk = false;
		}
	}

	async function daftar(e: SubmitEvent) {
		e.preventDefault();
		galat = '';
		if (pin !== pin2) {
			galat = 'Kedua PIN tidak sama';
			return;
		}
		sibuk = true;
		try {
			const r = await api<{ kode_toko: string }>('daftar', { nama_toko: namaToko.trim(), nama: nama.trim(), pin });
			simpan('dg_nama', [nama.trim()]);
			kodeBaru = r.kode_toko;
		} catch (err) {
			galat = pesan(err);
		} finally {
			sibuk = false;
		}
	}
</script>

<main class="masuk">
	<div class="merek">
		<img src="/ikon.svg" alt="" width="56" height="56" />
		<h1>Dagangni</h1>
		<p class="redup">Kasir warung yang gampang.</p>
	</div>

	{#if kodeBaru}
		<div class="kartu tumpuk">
			<h2>Toko siap dipakai 🎉</h2>
			<p>Kode toko kamu:</p>
			<p class="kode">{kodeBaru}</p>
			<p class="redup">Catat kode ini. Kasir memakainya saat pertama kali masuk di HP mereka. HP ini sudah langsung masuk.</p>
			<button class="utama" onclick={() => muatMe()}>Mulai jualan</button>
		</div>
	{:else}
		<div class="kartu">
			{#if mode === 'daftar'}<p class="peringatan">Ini untuk <b>membuat toko baru</b>. Kasir cukup <b>masuk</b> dengan kode toko dari pemilik.</p>{/if}
			{#if mode === 'masuk'}
				<form onsubmit={masuk}>
					{#if gantiToko}
						<div class="isian">
							<label for="kode">Kode toko</label>
							<input id="kode" bind:value={kode} required autocomplete="organization" autocapitalize="none" autocorrect="off" spellcheck="false" enterkeyhint="next" aria-describedby="kode-b" />
							<div class="bantuan" id="kode-b">Minta ke pemilik toko, mis. <b>bakso-pak-budi</b></div>
						</div>
					{:else}
						<div class="antara toko">
							<span>Toko <b>{kode}</b></span>
							<button type="button" class="datar kecil" onclick={() => (gantiToko = true)}>Ganti toko</button>
						</div>
					{/if}
					<div class="isian">
						<label for="nama">Nama</label>
						{#if terakhir.length}
							<div class="pilih-nama">
								{#each terakhir as n}
									<button type="button" class="kecil" class:aktif={n === nama} onclick={() => { nama = n; document.getElementById('pin')?.focus(); }}>{n}</button>
								{/each}
							</div>
						{/if}
						<input id="nama" bind:value={nama} required autocomplete="username" autocapitalize="none" autocorrect="off" spellcheck="false" enterkeyhint="next" />
					</div>
					<div class="isian">
						<label for="pin">PIN</label>
						<input id="pin" class="pin" type="password" bind:value={pin} required inputmode="numeric" pattern="[0-9]*" autocomplete="current-password" enterkeyhint="go" />
					</div>
					<div class="galat" role="alert">{galat}</div>
					<button class="utama penuh" disabled={sibuk}>{sibuk ? 'Memeriksa…' : 'Masuk'}</button>
				</form>
				<p class="lain">Pemilik usaha dan belum punya toko di Dagangni?<br /><button type="button" class="datar kecil" onclick={() => { galat = ''; mode = 'daftar'; }}>Daftarkan toko baru →</button></p>
			{:else}
				<form onsubmit={daftar}>
					<div class="isian">
						<label for="toko">Nama toko</label>
						<input id="toko" bind:value={namaToko} required maxlength="40" autocomplete="organization" enterkeyhint="next" placeholder="mis. Bakso Pak Budi" />
					</div>
					<div class="isian">
						<label for="nama2">Nama kamu</label>
						<input id="nama2" bind:value={nama} required maxlength="30" autocomplete="name" enterkeyhint="next" />
					</div>
					<div class="isian">
						<label for="pinb">PIN pemilik (6–8 angka)</label>
						<input id="pinb" class="pin" type="password" bind:value={pin} required inputmode="numeric" pattern="[0-9]{'{'}6,8{'}'}" minlength="6" maxlength="8" autocomplete="new-password" enterkeyhint="next" aria-describedby="pin-b" />
						<div class="bantuan" id="pin-b">Jangan pakai tanggal lahir atau 123456.</div>
					</div>
					<div class="isian">
						<label for="pin2">Ulangi PIN</label>
						<input id="pin2" class="pin" type="password" bind:value={pin2} required inputmode="numeric" pattern="[0-9]*" autocomplete="new-password" enterkeyhint="done" />
					</div>
					<div class="galat" role="alert">{galat}</div>
					<button class="utama penuh" disabled={sibuk}>{sibuk ? 'Membuat toko…' : 'Buat toko'}</button>
				</form>
				<p class="lain"><button type="button" class="datar kecil" onclick={() => { galat = ''; mode = 'masuk'; }}>← Sudah punya toko? Masuk</button></p>
			{/if}
		</div>
	{/if}
</main>

<style>
	.masuk { max-width: 440px; margin: 0 auto; padding: max(2rem, env(safe-area-inset-top)) 1rem 2rem; display: grid; gap: 1rem; }
	.merek { text-align: center; }
	.merek h1 { font-size: 1.9rem; margin: .5rem 0 .1rem; letter-spacing: -.02em; }
	.penuh { width: 100%; font-size: 1.05rem; }
	.pin { font-size: 1.4rem; letter-spacing: .35em; text-align: center; }
	.toko { background: var(--kartu-2); border-radius: var(--r); padding: .25rem .25rem .25rem .85rem; margin-bottom: 1rem; }
	.pilih-nama { display: flex; flex-wrap: wrap; gap: .4rem; margin-bottom: .5rem; }
	.pilih-nama .aktif { border-color: var(--aksen); color: var(--aksen); background: var(--aksen-lembut); }
	.lain { text-align: center; margin: 1rem 0 0; color: var(--redup); font-size: .9rem; }
	.lain button { color: var(--aksen); }
	.peringatan { background: var(--kuning-lembut); padding: .6rem .8rem; border-radius: var(--r); font-size: .92rem; }
	.kode { font-size: 1.6rem; font-weight: 800; color: var(--aksen); background: var(--aksen-lembut); padding: .6rem; border-radius: var(--r); text-align: center; user-select: all; }
</style>
