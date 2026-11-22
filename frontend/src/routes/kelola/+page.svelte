<script lang="ts">
	import { onMount } from 'svelte';
	import { app, muatMe, muatProduk, type Produk, type Shift } from '$lib/app.svelte';
	import { api, rp, pesan, angka, tanggalJam } from '$lib/api';
	import Lembar from '$lib/Lembar.svelte';
	import { kecilkan } from '$lib/cetak';

	let tab = $state('produk');
	let galat = $state('');
	let produk = $state<Produk[]>([]);
	let kasir = $state<any[]>([]);
	let shift = $state<Shift[]>([]);
	let audit = $state<any[]>([]);
	let toko = $state<any>(null);

	async function muat() {
		galat = '';
		try {
			if (tab === 'produk') produk = (await api('produk?semua=1')).produk;
			if (tab === 'kasir') kasir = (await api('kasir')).kasir;
			if (tab === 'shift') shift = (await api('shift')).shift;
			if (tab === 'toko') [toko, tg] = await Promise.all([api('toko'), api('telegram')]);
			if (tab === 'audit') audit = (await api('audit')).audit;
		} catch (e) {
			galat = pesan(e);
		}
	}
	onMount(muat);

	// ---- produk ----
	let lp = $state(false);
	let fp = $state({ id: 0, nama: '', harga: '', kategori: '', aktif: true, stok: 0, ubahStok: '' });
	let gp = $state('');
	function bukaProduk(p?: Produk) {
		gp = '';
		fotoPesan = '';
		fp = p
			? { id: p.id, nama: p.nama, harga: p.harga.toLocaleString('id-ID'), kategori: p.kategori, aktif: p.aktif, stok: p.stok, ubahStok: '' }
			: { id: 0, nama: '', harga: '', kategori: '', aktif: true, stok: 0, ubahStok: '' };
		lp = true;
	}
	async function simpanProduk(e: SubmitEvent) {
		e.preventDefault();
		gp = '';
		try {
			const ubah = parseInt(fp.ubahStok, 10) || 0;
			if (fp.id) {
				await api('produk', { id: fp.id, nama: fp.nama, harga: angka(fp.harga), kategori: fp.kategori, aktif: fp.aktif });
				if (ubah) await api(`produk/${fp.id}/stok`, { tambah: ubah });
			} else {
				await api('produk', { nama: fp.nama, harga: angka(fp.harga), kategori: fp.kategori, aktif: fp.aktif, stok: ubah > 0 ? ubah : 0 });
			}
			lp = false;
			await Promise.all([muat(), muatProduk()]);
		} catch (err) {
			gp = pesan(err);
		}
	}
	let fotoPesan = $state('');
	async function unggahFoto(e: Event & { currentTarget: HTMLInputElement }) {
		const f = e.currentTarget.files?.[0];
		e.currentTarget.value = '';
		if (!f) return;
		fotoPesan = 'Mengunggah…';
		try {
			await api(`produk/${fp.id}/foto`, { gambar: await kecilkan(f, 600, 0.8) });
			fotoPesan = 'Foto tersimpan ✓';
			await Promise.all([muat(), muatProduk()]);
		} catch (err) {
			fotoPesan = pesan(err);
		}
	}
	async function hapusFoto() {
		await api(`produk/${fp.id}/foto`, { hapus: true });
		fotoPesan = 'Foto dihapus';
		await Promise.all([muat(), muatProduk()]);
	}
	const fotoSaatIni = $derived(produk.find((p) => p.id === fp.id)?.gambar);

	async function hapusProduk() {
		if (!confirm(`Hapus "${fp.nama}"? Riwayat penjualan tetap tersimpan.`)) return;
		try {
			await api(`produk/${fp.id}/hapus`, {});
			lp = false;
			await Promise.all([muat(), muatProduk()]);
		} catch (err) {
			gp = pesan(err);
		}
	}

	// ---- kasir ----
	let lk = $state(false);
	let fk = $state({ nama: '', pin: '' });
	let gk = $state('');
	async function tambahKasir(e: SubmitEvent) {
		e.preventDefault();
		gk = '';
		try {
			await api('kasir', fk);
			lk = false;
			fk = { nama: '', pin: '' };
			await muat();
		} catch (err) {
			gk = pesan(err);
		}
	}
	async function ubahKasir(k: any, data: object) {
		galat = '';
		try {
			await api(`kasir/${k.id}`, data);
			await muat();
		} catch (err) {
			galat = pesan(err);
		}
	}
	function gantiPin(k: any) {
		const pin = prompt(`PIN baru untuk ${k.nama} (${k.peran === 'owner' ? '6-8' : '4-8'} angka)`);
		if (pin) ubahKasir(k, { pin }).then(() => !galat && alert(`PIN ${k.nama} sudah diganti. Semua HP yang memakai akun ini harus masuk ulang.`));
	}

	// ---- shift ----
	let ls = $state(false);
	let fs = $state({ id: 0, kasir: '', modal: '', kas: '', tutup: false });
	let gs = $state('');
	function bukaShift(s: Shift) {
		gs = '';
		fs = { id: s.id, kasir: s.kasir, modal: s.modal.toLocaleString('id-ID'), kas: s.kas_hitung?.toLocaleString('id-ID') ?? '', tutup: !!s.tutup };
		ls = true;
	}
	async function koreksiShift(e: SubmitEvent) {
		e.preventDefault();
		gs = '';
		try {
			await api(`shift/${fs.id}/koreksi`, { modal: angka(fs.modal), ...(fs.tutup ? { kas: angka(fs.kas) } : {}) });
			ls = false;
			await muat();
		} catch (err) {
			gs = pesan(err);
		}
	}

	// ---- toko ----
	let simpanOk = $state(false);
	async function simpanToko(e: SubmitEvent) {
		e.preventDefault();
		galat = '';
		simpanOk = false;
		try {
			await api('toko', { ...toko, pajak_persen: +toko.pajak_persen || 0, diskon_maks: +toko.diskon_maks || 0, lebar_struk: +toko.lebar_struk, ongkir: angka(toko.ongkir) });
			simpanOk = true;
			await muatMe();
		} catch (err) {
			galat = pesan(err);
		}
	}
	const rupiahKetik = (v: string) => (angka(v) ? angka(v).toLocaleString('id-ID') : '');

	let tg = $state<{ aktif: boolean; terhubung: boolean } | null>(null);
	let tgLink = $state('');
	async function hubungkanTG() {
		try {
			tgLink = (await api('telegram/kode', {})).link;
			open(tgLink, '_blank', 'noopener');
		} catch (err) {
			galat = pesan(err);
		}
	}
	async function putusTG() {
		if (!confirm('Putuskan Telegram? Rekap & kabar tidak dikirim lagi.')) return;
		await api('telegram/putus', {});
		tg = await api('telegram');
	}

	let qrisPesan = $state('');
	async function unggahQRIS(e: Event & { currentTarget: HTMLInputElement }) {
		const f = e.currentTarget.files?.[0];
		e.currentTarget.value = '';
		if (!f) return;
		qrisPesan = 'Membaca QRIS…';
		try {
			await api('toko/qris', { gambar: await kecilkan(f, 1400, 0.92) });
			qrisPesan = 'QRIS tersimpan ✓ Kasir sekarang bisa menampilkan QR dengan nominal otomatis.';
			toko = await api('toko');
			await muatMe();
		} catch (err) {
			qrisPesan = pesan(err);
		}
	}
	async function hapusQRIS() {
		if (!confirm('Hapus QRIS toko?')) return;
		await api('toko/qris', { hapus: true });
		toko = await api('toko');
		await muatMe();
	}
</script>

{#if app.me?.pengguna.peran !== 'owner'}
	<div class="kosong"><b>Khusus pemilik toko</b></div>
{:else}
	<div class="tab" role="radiogroup" aria-label="Bagian">
		{#each [['produk', 'Produk'], ['kasir', 'Kasir'], ['shift', 'Shift'], ['toko', 'Toko'], ['audit', 'Riwayat ubah']] as [v, t]}
			<button role="radio" aria-checked={tab === v} class:aktif={tab === v} onclick={() => { tab = v; muat(); }}>{t}</button>
		{/each}
	</div>
	<div class="galat" role="alert">{galat}</div>

	{#if tab === 'produk'}
		<div class="antara kepala"><h2>Produk</h2><button class="utama" onclick={() => bukaProduk()}>＋ Produk</button></div>
		{#each produk as p (p.id)}
			<button class="baris-k" class:mati={!p.aktif} onclick={() => bukaProduk(p)}>
				<span aria-hidden="true">{p.kategori === 'Minuman' ? '🥤' : '🍽️'}</span>
				<span class="isi"><b>{p.nama}</b><span class="redup">{rp(p.harga)} · {p.kategori}{p.aktif ? '' : ' · tidak dijual'}</span></span>
				<span class="lencana" class:merah={p.stok <= 0} class:kuning={p.stok > 0 && p.stok <= 5}>Stok {p.stok}</span>
			</button>
		{:else}
			<div class="kosong"><b>Belum ada produk</b>Tekan “＋ Produk” untuk menambah yang pertama.</div>
		{/each}
	{:else if tab === 'kasir'}
		<div class="antara kepala"><h2>Kasir</h2><button class="utama" onclick={() => { gk = ''; lk = true; }}>＋ Kasir</button></div>
		<p class="bantuan">Kasir masuk dengan kode toko <b>{app.me.pengguna.kode_toko}</b>, nama, dan PIN masing-masing.</p>
		{#each kasir as k (k.id)}
			<div class="baris-k statis">
				<span class="isi"><b>{k.nama}</b><span class="redup">{k.peran === 'owner' ? 'Pemilik' : 'Kasir'}{k.aktif ? '' : ' · nonaktif'}</span></span>
				<button class="kecil" onclick={() => gantiPin(k)}>Ganti PIN</button>
				{#if k.peran !== 'owner'}<button class="kecil" onclick={() => ubahKasir(k, { aktif: !k.aktif })}>{k.aktif ? 'Nonaktifkan' : 'Aktifkan'}</button>{/if}
			</div>
		{/each}
	{:else if tab === 'shift'}
		<h2>Shift kasir</h2>
		<p class="bantuan">Seharusnya di laci = modal + penjualan tunai + uang masuk − belanja. QRIS & transfer tidak masuk laci.</p>
		{#each shift as s (s.id)}
			<button class="kartu shift" onclick={() => bukaShift(s)}>
				<div class="antara"><b>{s.kasir}</b><span class="redup">{tanggalJam(s.buka)} – {s.tutup ? tanggalJam(s.tutup) : 'masih buka'}</span></div>
				<div class="rinci">
					<span>Modal {rp(s.modal)}</span><span>+ Tunai {rp(s.tunai)}</span>
					{#if s.masuk}<span>+ Masuk {rp(s.masuk)}</span>{/if}{#if s.keluar}<span>− Belanja {rp(s.keluar)}</span>{/if}
				</div>
				<div class="antara">
					<span>Seharusnya <b>{rp(s.kas_sistem)}</b>{#if s.kas_hitung !== null} · dihitung <b>{rp(s.kas_hitung)}</b>{/if}</span>
					{#if s.selisih !== null}<span class="lencana" class:hijau={s.selisih === 0} class:merah={s.selisih < 0} class:kuning={s.selisih > 0}>{s.selisih > 0 ? '+' : ''}{rp(s.selisih)}</span>{/if}
				</div>
			</button>
		{:else}
			<div class="kosong"><b>Belum ada shift</b>Kasir membuka shift dari layar Kasir.</div>
		{/each}
	{:else if tab === 'toko' && toko}
		<form class="kartu" onsubmit={simpanToko}>
			<div class="isian">
				<span class="label-kecil">Kode toko (untuk masuk)</span>
				<div class="kode">{toko.kode}</div>
			</div>
			<div class="isian"><label for="tn">Nama toko</label><input id="tn" bind:value={toko.nama} required maxlength="40" /></div>
			<div class="isian">
				<label for="tz">Zona waktu</label>
				<select id="tz" bind:value={toko.zona}>
					<option value="Asia/Jakarta">WIB (Jawa, Sumatra, Kalbar, Kalteng)</option>
					<option value="Asia/Makassar">WITA (Bali, NTB, NTT, Sulawesi, Kalsel, Kaltim)</option>
					<option value="Asia/Jayapura">WIT (Maluku, Papua)</option>
				</select>
				<div class="bantuan">Menentukan kapan tutup buku harian.</div>
			</div>
			<div class="isian"><label for="ta">Alamat (tampil di struk)</label><input id="ta" bind:value={toko.alamat} maxlength="120" /></div>
			<div class="isian"><label for="tf">Catatan bawah struk</label><input id="tf" bind:value={toko.footer} maxlength="80" /></div>
			<div class="isian">
				<span class="label">Kertas printer</span>
				<div class="segmen" role="radiogroup" aria-label="Kertas printer">
					<label><input type="radio" bind:group={toko.lebar_struk} value={32} /><span>58 mm (kecil)</span></label>
					<label><input type="radio" bind:group={toko.lebar_struk} value={48} /><span>80 mm (besar)</span></label>
				</div>
			</div>
			<div class="isian"><label for="tr">Rekening untuk transfer</label><input id="tr" bind:value={toko.rekening} maxlength="120" placeholder="mis. BCA 1234567 a.n. Zalld" /></div>
			<fieldset class="isian">
				<legend class="label">Pesanan dari pelanggan</legend>
				<label class="saklar"><input type="checkbox" bind:checked={toko.meja_aktif} /> Pesan dari meja (pelanggan scan QR di meja)</label>
				<label class="saklar"><input type="checkbox" bind:checked={toko.antar_aktif} /> Pesan antar (lewat link)</label>
				{#if toko.antar_aktif}
					<label for="to">Ongkir</label>
					<input id="to" inputmode="numeric" value={toko.ongkir ? Number(toko.ongkir).toLocaleString('id-ID') : ''} oninput={(e) => (toko.ongkir = angka(e.currentTarget.value))} placeholder="0" />
					<div class="bantuan">Link pesan antar: <b class="pilih">{location.origin}/pesan/{toko.kode}</b> — bagikan lewat WhatsApp/Instagram.</div>
				{/if}
				{#if toko.meja_aktif}<a class="tombol-file" href="/cetak-qr">🖨 Cetak QR untuk meja</a>{/if}
			</fieldset>
			<div class="isian"><label for="tp">Pajak (%)</label><input id="tp" inputmode="decimal" bind:value={toko.pajak_persen} /><div class="bantuan">Isi 0 bila tidak memungut pajak.</div></div>
			<div class="isian"><label for="td">Batas diskon kasir (%)</label><input id="td" inputmode="decimal" bind:value={toko.diskon_maks} /><div class="bantuan">Di atas batas ini kasir perlu PIN pemilik.</div></div>
			{#if simpanOk}<p class="lencana hijau" role="status">Tersimpan ✓</p>{/if}
			<button class="utama">Simpan</button>
		</form>
		<section class="kartu qris-atur">
			<h3>Telegram</h3>
			{#if !tg?.aktif}
				<p class="redup">Bot Telegram belum diaktifkan di server.</p>
			{:else if tg.terhubung}
				<p><span class="lencana hijau">Terhubung ✓</span> Rekap tiap malam, kabar pesanan & keamanan dikirim ke Telegram kamu. Lupa PIN? Ketik <b>/pin 123456</b> di chat bot.</p>
				<button class="bahaya kecil" onclick={putusTG}>Putuskan</button>
			{:else}
				<p class="redup">Dapat rekap tiap malam, kabar pesanan pelanggan, peringatan stok, dan bisa ganti PIN kalau lupa.</p>
				<button class="utama" onclick={hubungkanTG}>Hubungkan Telegram</button>
				{#if tgLink}<p class="bantuan">Telegram tidak terbuka? <a href={tgLink} target="_blank" rel="noopener">Ketuk di sini</a>, lalu tekan <b>Start</b>. Setelah itu muat ulang halaman ini. Berlaku 15 menit.</p>{/if}
			{/if}
		</section>
		<section class="kartu qris-atur">
			<h3>QRIS toko</h3>
			{#if toko.ada_qris}
				<p><span class="lencana hijau">Aktif ✓</span> Saat kasir memilih QRIS, QR dengan nominal otomatis muncul di layar.</p>
			{:else}
				<p class="redup">Foto stiker/kertas QRIS toko kamu (dari bank/e-wallet). Setelah itu pelanggan tidak perlu mengetik nominal.</p>
			{/if}
			<label class="tombol-file">
				📷 {toko.ada_qris ? 'Ganti foto QRIS' : 'Foto / pilih gambar QRIS'}
				<input type="file" accept="image/*" class="visually-hidden" onchange={unggahQRIS} />
			</label>
			{#if toko.ada_qris}<button class="bahaya kecil" onclick={hapusQRIS}>Hapus QRIS</button>{/if}
			{#if qrisPesan}<p role="status">{qrisPesan}</p>{/if}
		</section>
	{:else if tab === 'audit'}
		<h2>Riwayat perubahan</h2>
		{#each audit as a}
			<div class="baris-k statis"><span class="isi"><b>{a.aksi}</b><span>{a.detail}</span><span class="redup">{tanggalJam(a.waktu)} · {a.pengguna}</span></span></div>
		{:else}<div class="kosong"><b>Belum ada perubahan</b></div>{/each}
	{/if}
{/if}

<Lembar bind:buka={lp} judul={fp.id ? 'Ubah produk' : 'Produk baru'}>
	<form onsubmit={simpanProduk}>
		<div class="isian"><label for="pn">Nama</label><input id="pn" bind:value={fp.nama} required maxlength="40" enterkeyhint="next" /></div>
		<div class="isian"><label for="ph">Harga</label><input id="ph" inputmode="numeric" required value={fp.harga} oninput={(e) => (fp.harga = rupiahKetik(e.currentTarget.value))} placeholder="0" /></div>
		<div class="isian">
			<span class="label">Kategori</span>
			<div class="segmen" role="radiogroup" aria-label="Kategori">
				{#if !fp.id}<label><input type="radio" bind:group={fp.kategori} value="" /><span>Otomatis</span></label>{/if}
				<label><input type="radio" bind:group={fp.kategori} value="Makanan" /><span>🍽️ Makanan</span></label>
				<label><input type="radio" bind:group={fp.kategori} value="Minuman" /><span>🥤 Minuman</span></label>
			</div>
		</div>
		<div class="isian">
			<label for="ps">{fp.id ? `Stok sekarang ${fp.stok} — tambah / kurangi` : 'Stok awal'}</label>
			<input id="ps" inputmode="numeric" bind:value={fp.ubahStok} placeholder={fp.id ? 'mis. 10 atau -2' : '0'} />
		</div>
		{#if fp.id}
			<div class="isian foto-atur">
				{#if fotoSaatIni}<img src={fotoSaatIni} alt="Foto {fp.nama}" width="72" height="72" />{/if}
				<label class="tombol-file">📷 {fotoSaatIni ? 'Ganti foto' : 'Tambah foto'}<input type="file" accept="image/*" class="visually-hidden" onchange={unggahFoto} /></label>
				{#if fotoSaatIni}<button type="button" class="kecil datar" onclick={hapusFoto}>Hapus foto</button>{/if}
				{#if fotoPesan}<span role="status" class="bantuan">{fotoPesan}</span>{/if}
			</div>
		{/if}
		<label class="saklar"><input type="checkbox" bind:checked={fp.aktif} /> Dijual (tampil di kasir)</label>
		<div class="galat" role="alert">{gp}</div>
		<div class="kaki">
			{#if fp.id}<button type="button" class="bahaya" onclick={hapusProduk}>Hapus</button>{/if}
			<button class="utama">Simpan</button>
		</div>
	</form>
</Lembar>

<Lembar bind:buka={lk} judul="Kasir baru">
	<form onsubmit={tambahKasir}>
		<div class="isian"><label for="kn">Nama</label><input id="kn" bind:value={fk.nama} required maxlength="30" /></div>
		<div class="isian"><label for="kp">PIN (4–8 angka)</label><input id="kp" bind:value={fk.pin} required inputmode="numeric" pattern="[0-9]*" minlength="4" maxlength="8" autocomplete="off" /><div class="bantuan">Berikan PIN ini ke kasir. Lebih aman 6 angka.</div></div>
		<div class="galat" role="alert">{gk}</div>
		<button class="utama penuh">Tambah kasir</button>
	</form>
</Lembar>

<Lembar bind:buka={ls} judul="Koreksi shift {fs.kasir}">
	<form onsubmit={koreksiShift}>
		<div class="isian"><label for="sm">Modal awal</label><input id="sm" inputmode="numeric" required value={fs.modal} oninput={(e) => (fs.modal = rupiahKetik(e.currentTarget.value))} /></div>
		{#if fs.tutup}<div class="isian"><label for="sk">Uang dihitung saat tutup</label><input id="sk" inputmode="numeric" required value={fs.kas} oninput={(e) => (fs.kas = rupiahKetik(e.currentTarget.value))} /></div>{/if}
		<p class="bantuan">Perubahan tercatat di Riwayat ubah.</p>
		<div class="galat" role="alert">{gs}</div>
		<button class="utama penuh">Simpan koreksi</button>
	</form>
</Lembar>

<style>
	.tab { display: flex; gap: .4rem; overflow-x: auto; margin-bottom: 1rem; scrollbar-width: none; }
	.tab button { min-height: 42px; border-radius: 99px; white-space: nowrap; }
	.tab .aktif { background: var(--teks); color: var(--bg); border-color: var(--teks); }
	.kepala { margin-bottom: .75rem; }
	.kepala h2 { margin: 0; }
	.baris-k { width: 100%; display: flex; gap: .75rem; align-items: center; text-align: left; padding: .75rem 1rem; margin-bottom: .5rem; border-radius: var(--r); background: var(--kartu); border: 1px solid var(--garis); font-weight: 400; }
	.baris-k .isi { flex: 1; min-width: 0; display: grid; }
	.baris-k.mati { opacity: .6; }
	.statis { cursor: default; }
	.shift { width: 100%; text-align: left; display: grid; gap: .4rem; margin-bottom: .6rem; font-weight: 400; }
	.rinci { display: flex; flex-wrap: wrap; gap: .25rem 1rem; color: var(--redup); font-size: .92rem; }
	.kode { font-size: 1.3rem; font-weight: 800; color: var(--aksen); user-select: all; }
	.label { display: block; font-weight: 600; font-size: .95rem; margin-bottom: .3rem; }
	.saklar { display: flex; gap: .6rem; align-items: center; min-height: 48px; font-weight: 600; }
	.saklar input { width: 22px; min-height: 22px; height: 22px; }
	.penuh { width: 100%; }
	fieldset { border: 1px solid var(--garis); border-radius: var(--r); padding: .75rem 1rem; }
	.pilih { user-select: all; word-break: break-all; }
	.foto-atur { display: flex; flex-wrap: wrap; gap: .5rem; align-items: center; }
	.foto-atur img { border-radius: var(--r); object-fit: cover; }
	a.tombol-file { text-decoration: none; color: var(--teks); margin-top: .5rem; }
	.qris-atur { margin-top: 1rem; display: grid; gap: .6rem; justify-items: start; }
	.tombol-file { display: inline-grid; place-items: center; min-height: 48px; padding: 0 1rem; border-radius: var(--r); border: 1px solid var(--garis); background: var(--kartu); cursor: pointer; margin: 0; }
	.tombol-file:focus-within { outline: 3px solid var(--aksen); }
</style>
