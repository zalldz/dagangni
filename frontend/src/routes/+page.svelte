<script lang="ts">
	import { app, bayar as kirimBayar, hitung, muatMe, muatProduk } from '$lib/app.svelte';
	import { api, rp, pesan, angka, ambil, simpan } from '$lib/api';
	import Lembar from '$lib/Lembar.svelte';
	import { cetakBrowser, cetakRawBT } from '$lib/cetak';
	import { onMount } from 'svelte';
	import { jam } from '$lib/api';

	// ---- pesanan dari pelanggan (QR meja / pesan antar) ----
	let masuk = $state<any[]>([]);
	let pilihMasuk = $state<any>(null);
	let lembarMasuk = $state(false);
	let masukID = $state(0); // pesanan pelanggan yang sedang dibayar di kasir
	const aktif = $derived(masuk.filter((m) => ['baru', 'diproses', 'diantar'].includes(m.status)));
	async function muatMasuk() {
		try {
			const lama = masuk.filter((m) => m.status === 'baru').length;
			masuk = (await api('masuk')).masuk;
			if (masuk.filter((m) => m.status === 'baru').length > lama) navigator.vibrate?.([120, 80, 120]);
		} catch {
			/* offline: coba lagi nanti */
		}
	}
	onMount(() => {
		muatMasuk();
		const t = setInterval(muatMasuk, 15_000);
		return () => clearInterval(t);
	});
	async function ubahMasuk(status: string) {
		try {
			await api(`masuk/${pilihMasuk.id}`, { status });
			lembarMasuk = false;
			await muatMasuk();
		} catch (e) {
			alert(pesan(e));
		}
	}
	function keKasir(m: any) {
		const k: Record<number, number> = {};
		for (const it of m.items) if (app.produk.some((p) => p.id === it.id)) k[it.id] = it.qty;
		keranjang = k;
		masukID = m.id;
		metode = m.bayar;
		lembarMasuk = false;
		bukaBayar();
	}

	// keranjang disimpan di HP: halaman tertutup tidak sengaja, isi tetap ada
	let keranjang = $state<Record<number, number>>(ambil('dg_keranjang', {}));
	$effect(() => simpan('dg_keranjang', keranjang));

	let cari = $state('');
	let kat = $state('Semua');
	let lembarBayar = $state(false);
	let lembarSelesai = $state(false);
	let lembarShift = $state(false);
	let lembarBelanja = $state(false);
	let hasil = $state<{ pesanan?: any; antre?: boolean; total: number; kembali: number } | null>(null);

	let metode = $state<'tunai' | 'qris' | 'transfer'>('tunai');
	let diterima = $state('');
	let pakaiDiskon = $state(false);
	let diskonTipe = $state<'persen' | 'nominal'>('persen');
	let diskonNilai = $state('');
	let pinPemilik = $state('');
	let galat = $state('');
	let sibuk = $state(false);

	const toko = $derived(app.me!.toko);
	const owner = $derived(app.me!.pengguna.peran === 'owner');
	const kategori = $derived([...new Set(app.produk.map((p) => p.kategori))]);
	const daftar = $derived(
		app.produk.filter((p) => (kat === 'Semua' || p.kategori === kat) && p.nama.toLowerCase().includes(cari.trim().toLowerCase()))
	);
	const isi = $derived(
		Object.entries(keranjang)
			.map(([id, qty]) => ({ p: app.produk.find((x) => x.id === +id), qty }))
			.filter((x): x is { p: NonNullable<typeof x.p>; qty: number } => !!x.p)
	);
	const jumlahItem = $derived(isi.reduce((a, x) => a + x.qty, 0));
	const subtotal = $derived(isi.reduce((a, x) => a + x.p.harga * x.qty, 0));
	const ongkirMasuk = $derived(masukID ? (masuk.find((m) => m.id === masukID)?.ongkir ?? 0) : 0);
	const h0 = $derived(hitung(subtotal, diskonTipe, pakaiDiskon ? (diskonTipe === 'persen' ? parseFloat(diskonNilai) || 0 : angka(diskonNilai)) : 0, toko.pajak_persen));
	const h = $derived({ ...h0, total: h0.total + ongkirMasuk });
	const perluPin = $derived(!owner && h.persen > toko.diskon_maks + 1e-9);
	const uang = $derived(angka(diterima));
	const kembali = $derived(uang - h.total);
	const cepat = $derived([...new Set([h.total, ...[10000, 20000, 50000, 100000].filter((n) => n > h.total)])].slice(0, 4));

	$effect(() => { if (!(kategori as string[]).includes(kat)) kat = 'Semua'; });

	function tambah(id: number, n = 1) {
		const p = app.produk.find((x) => x.id === id)!;
		const baru = (keranjang[id] ?? 0) + n;
		if (baru <= 0) delete keranjang[id];
		else if (baru <= p.stok) keranjang[id] = baru;
		navigator.vibrate?.(8);
	}

	function bukaBayar() {
		galat = '';
		diterima = '';
		pinPemilik = '';
		lembarBayar = true;
	}

	async function selesaikan(e: SubmitEvent) {
		e.preventDefault();
		galat = '';
		if (metode === 'tunai' && uang < h.total) {
			galat = 'Uang diterima kurang dari total';
			return;
		}
		sibuk = true;
		const body: Record<string, unknown> = {
			items: isi.map((x) => ({ id: x.p.id, qty: x.qty })),
			metode,
			bayar: metode === 'tunai' ? uang : 0,
			diskon_tipe: diskonTipe,
			diskon_nilai: pakaiDiskon ? (diskonTipe === 'persen' ? parseFloat(diskonNilai) || 0 : angka(diskonNilai)) : 0
		};
		if (perluPin) body.pin_pemilik = pinPemilik;
		if (masukID) body.masuk_id = masukID;
		try {
			const ringkas = isi.map((x) => `${x.qty}× ${x.p.nama}`).join(', ');
			const r = await kirimBayar(body, h.total, ringkas);
			hasil = { ...r, total: r.pesanan?.total ?? h.total, kembali: r.pesanan?.kembali ?? (metode === 'tunai' ? kembali : 0) };
			keranjang = {};
			if (masukID) { masukID = 0; muatMasuk(); }
			pakaiDiskon = false;
			diskonNilai = '';
			lembarBayar = false;
			lembarSelesai = true;
		} catch (err) {
			galat = pesan(err);
			muatProduk().catch(() => {});
		} finally {
			sibuk = false;
		}
	}

	// ---- shift & belanja ----
	let uangShift = $state('');
	let ket = $state('');
	let jml = $state('');
	let jenisKas = $state<'keluar' | 'masuk'>('keluar');
	let galat2 = $state('');
	let hasilTutup = $state<any>(null);

	async function aksiShift(e: SubmitEvent) {
		e.preventDefault();
		galat2 = '';
		try {
			if (app.me!.shift) hasilTutup = await api('shift/tutup', { kas: angka(uangShift) });
			else { await api('shift/buka', { modal: angka(uangShift) }); lembarShift = false; }
			uangShift = '';
			await muatMe();
		} catch (err) {
			galat2 = pesan(err);
		}
	}
	async function catatKas(e: SubmitEvent) {
		e.preventDefault();
		galat2 = '';
		try {
			await api('kas', { jenis: jenisKas, keterangan: ket, jumlah: angka(jml) });
			ket = jml = '';
			lembarBelanja = false;
			await muatMe();
		} catch (err) {
			galat2 = pesan(err);
		}
	}
	const rupiahKetik = (v: string) => (angka(v) ? angka(v).toLocaleString('id-ID') : '');
</script>

<div class="alat">
	<button class="kecil" onclick={() => { galat2 = ''; hasilTutup = null; lembarShift = true; }}>
		{app.me!.shift ? '🟢 Shift buka' : 'Buka shift'}
	</button>
	<button class="kecil" onclick={() => { galat2 = ''; lembarBelanja = true; }}>Catat belanja</button>
</div>

{#if aktif.length}
	<section class="masuk kartu" aria-live="polite">
		<b>📥 Pesanan masuk ({aktif.length})</b>
		{#each aktif as m (m.id)}
			<button class="baris-m" onclick={() => { pilihMasuk = m; lembarMasuk = true; }}>
				<span class="isi"><b>{m.meja ? `Meja ${m.meja}` : '🛵 Antar'} · {m.nama}</b><span class="redup">{jam(m.waktu)} · {m.items.map((i: any) => `${i.qty}× ${i.nama}`).join(', ')}</span></span>
				<span class="lencana" class:kuning={m.status === 'baru'} class:hijau={m.status !== 'baru'}>{({ baru: 'Baru', diproses: 'Disiapkan', diantar: 'Diantar' } as any)[m.status]}</span>
			</button>
		{/each}
	</section>
{/if}

<input type="search" bind:value={cari} placeholder="🔍 Cari produk" aria-label="Cari produk" autocomplete="off" autocorrect="off" spellcheck="false" />

{#if kategori.length > 1}
	<div class="chip" role="radiogroup" aria-label="Kategori">
		{#each ['Semua', ...kategori] as k}
			<button role="radio" aria-checked={kat === k} class:aktif={kat === k} onclick={() => (kat = k)}>{k}</button>
		{/each}
	</div>
{/if}

{#if !app.produk.length}
	<div class="kosong">
		<b>Belum ada produk</b>
		{#if owner}<a href="/kelola">Tambah produk di menu Kelola</a>{:else}Minta pemilik menambahkan produk.{/if}
	</div>
{:else if !daftar.length}
	<div class="kosong"><b>Tidak ketemu</b>Coba kata lain.</div>
{/if}

<ul class="grid">
	{#each daftar as p (p.id)}
		{@const qty = keranjang[p.id] ?? 0}
		<li>
			<button class="produk" class:dipilih={qty} disabled={p.stok <= 0} onclick={() => tambah(p.id)} aria-label="{p.nama}, {rp(p.harga)}{qty ? `, di keranjang ${qty}` : ''}">
				{#if p.gambar}<img class="foto" src={p.gambar} alt="" loading="lazy" width="56" height="56" />{:else}<span class="ikon" aria-hidden="true">{p.kategori === 'Minuman' ? '🥤' : '🍽️'}</span>{/if}
				<span class="nama">{p.nama}</span>
				<span class="harga">{rp(p.harga)}</span>
				<span class="stok">
					{#if p.stok <= 0}<span class="lencana merah">Habis</span>{:else if p.stok <= 5}<span class="lencana kuning">Sisa {p.stok}</span>{:else}<span class="redup">Stok {p.stok}</span>{/if}
				</span>
				{#if qty}<span class="qty">{qty}</span>{/if}
			</button>
		</li>
	{/each}
</ul>

{#if jumlahItem}
	<div class="bar-bayar">
		<button class="datar kecil" onclick={() => (keranjang = {})}>Kosongkan</button>
		<button class="utama besar" onclick={bukaBayar}>
			<span>{jumlahItem} item</span><b>{rp(h.total)}</b><span>Bayar →</span>
		</button>
	</div>
{/if}

<Lembar bind:buka={lembarBayar} judul="Pembayaran">
	<form onsubmit={selesaikan} class="tumpuk">
		<ul class="item">
			{#each isi as x (x.p.id)}
				<li class="baris">
					<div class="isi"><b>{x.p.nama}</b><div class="redup">{rp(x.p.harga)}</div></div>
					<button type="button" class="kecil" aria-label="Kurangi {x.p.nama}" onclick={() => tambah(x.p.id, -1)}>−</button>
					<b class="n">{x.qty}</b>
					<button type="button" class="kecil" aria-label="Tambah {x.p.nama}" onclick={() => tambah(x.p.id, 1)} disabled={x.qty >= x.p.stok}>+</button>
				</li>
			{/each}
		</ul>

		<details bind:open={pakaiDiskon}>
			<summary>Beri diskon</summary>
			<div class="baris diskon">
				<div class="segmen">
					<label><input type="radio" bind:group={diskonTipe} value="persen" /><span>%</span></label>
					<label><input type="radio" bind:group={diskonTipe} value="nominal" /><span>Rp</span></label>
				</div>
				<input class="isi" aria-label="Besar diskon" inputmode="numeric" bind:value={diskonNilai} placeholder="0" />
			</div>
			{#if perluPin}
				<div class="isian">
					<label for="pinp">Diskon di atas {toko.diskon_maks}% — minta PIN pemilik</label>
					<input id="pinp" type="password" inputmode="numeric" autocomplete="off" bind:value={pinPemilik} required />
				</div>
			{/if}
		</details>

		<div class="ringkas">
			{#if h.diskon || h.pajak || ongkirMasuk}<div class="antara"><span>Subtotal</span><span>{rp(subtotal)}</span></div>{/if}
			{#if h.diskon}<div class="antara"><span>Diskon</span><span>−{rp(h.diskon)}</span></div>{/if}
			{#if h.pajak}<div class="antara"><span>Pajak {toko.pajak_persen}%</span><span>{rp(h.pajak)}</span></div>{/if}
			{#if ongkirMasuk}<div class="antara"><span>Ongkir</span><span>{rp(ongkirMasuk)}</span></div>{/if}
			<div class="antara total"><span>Total</span><span>{rp(h.total)}</span></div>
		</div>

		<div class="segmen" role="radiogroup" aria-label="Metode bayar">
			<label><input type="radio" bind:group={metode} value="tunai" /><span>💵 Tunai</span></label>
			<label><input type="radio" bind:group={metode} value="qris" /><span>QRIS</span></label>
			<label><input type="radio" bind:group={metode} value="transfer" /><span>Transfer</span></label>
		</div>

		{#if metode === 'tunai'}
			<div>
				<label for="terima">Uang diterima</label>
				<input id="terima" class="uang" inputmode="numeric" autocomplete="off" value={diterima} oninput={(e) => (diterima = rupiahKetik(e.currentTarget.value))} placeholder="0" enterkeyhint="done" />
				<div class="cepat">
					{#each cepat as n}
						<button type="button" class="kecil" onclick={() => (diterima = n.toLocaleString('id-ID'))}>{n === h.total ? 'Uang pas' : rp(n)}</button>
					{/each}
				</div>
				{#if uang}
					<p class="kembali" class:kurang={kembali < 0} aria-live="polite">{kembali < 0 ? `Kurang ${rp(-kembali)}` : `Kembalian ${rp(kembali)}`}</p>
				{/if}
			</div>
		{:else if metode === 'qris' && toko.ada_qris && app.online}
			<figure class="qris">
				<img src="/api/qris.png?nominal={h.total}" alt="QRIS pembayaran {rp(h.total)}" width="260" height="260" />
				<figcaption>Minta pelanggan scan. Nominal <b>{rp(h.total)}</b> sudah terisi. Tekan Selesai setelah pembayaran masuk.</figcaption>
			</figure>
		{:else}
			<p class="redup">
				{#if metode === 'qris' && !toko.ada_qris}QRIS toko belum diatur{owner ? ' (Kelola → Toko)' : ''}. Pakai QRIS cetak di meja.
				{:else if metode === 'qris'}Sedang offline: pakai QRIS cetak di meja, pelanggan mengetik nominal {rp(h.total)}.
				{:else}Transfer ke: <b>{toko.rekening || 'rekening toko'}</b>.{/if}
				Pastikan pembayaran sudah masuk sebelum menekan Selesai.
			</p>
		{/if}

		<div class="galat" role="alert">{galat}</div>
		<button class="utama besar penuh" disabled={sibuk}>{sibuk ? 'Menyimpan…' : `Selesai · ${rp(h.total)}`}</button>
	</form>
</Lembar>

<Lembar bind:buka={lembarMasuk} judul={pilihMasuk ? (pilihMasuk.meja ? `Meja ${pilihMasuk.meja}` : 'Pesan antar') : ''}>
	{#if pilihMasuk}
		{@const m = pilihMasuk}
		<div class="tumpuk">
			<p><b>{m.nama}</b>{#if m.hp} · <a href="tel:{m.hp}">{m.hp}</a>{/if}<br /><span class="redup">{jam(m.waktu)} · bayar {m.bayar.toUpperCase()}</span></p>
			{#if m.alamat}<p class="kartu-2">📍 {m.alamat}</p>{/if}
			{#if m.catatan}<p class="kartu-2">📝 {m.catatan}</p>{/if}
			<div class="ringkas">
				{#each m.items as it}<div class="antara"><span>{it.qty}× {it.nama}</span><span>{rp(it.qty * it.harga)}</span></div>{/each}
				{#if m.ongkir}<div class="antara"><span>Ongkir</span><span>{rp(m.ongkir)}</span></div>{/if}
				<div class="antara total"><span>Total</span><span>{rp(m.total)}</span></div>
			</div>
			{#if m.status === 'baru'}
				<div class="kaki"><button class="bahaya" onclick={() => confirm('Tolak pesanan ini?') && ubahMasuk('batal')}>Tolak</button><button class="utama" onclick={() => ubahMasuk('diproses')}>Terima & siapkan</button></div>
			{:else}
				<button class="utama besar penuh" onclick={() => keKasir(m)}>Terima pembayaran di kasir →</button>
				<div class="kaki">
					{#if m.status === 'diproses' && !m.meja}<button onclick={() => ubahMasuk('diantar')}>🛵 Sedang diantar</button>{/if}
					<button class="bahaya" onclick={() => confirm('Batalkan pesanan ini?') && ubahMasuk('batal')}>Batalkan</button>
				</div>
			{/if}
		</div>
	{/if}
</Lembar>

<Lembar bind:buka={lembarSelesai} judul={hasil?.antre ? 'Tersimpan di HP' : 'Lunas ✓'}>
	{#if hasil}
		<div class="tumpuk selesai">
			<div class="angka-besar">{rp(hasil.total)}</div>
			{#if hasil.kembali > 0}<p class="kembali besar">Kembalian {rp(hasil.kembali)}</p>{/if}
			{#if hasil.antre}<p class="lencana kuning">Sedang offline. Transaksi dikirim otomatis begitu internet kembali.</p>{/if}
			{#if hasil.pesanan}
				<div class="baris cetak">
					<button class="isi" onclick={() => cetakBrowser(hasil!.pesanan.id).catch((e) => alert(pesan(e)))}>🖨 Cetak struk</button>
					<button class="isi" onclick={() => cetakRawBT(hasil!.pesanan.id).catch((e) => alert(pesan(e)))}>Printer Bluetooth</button>
				</div>
			{/if}
			<button class="utama besar penuh" onclick={() => (lembarSelesai = false)}>Transaksi baru</button>
		</div>
	{/if}
</Lembar>

<Lembar bind:buka={lembarShift} judul={hasilTutup ? 'Shift ditutup' : app.me!.shift ? 'Tutup shift' : 'Buka shift'}>
	{#if hasilTutup}
		<div class="ringkas tumpuk">
			<div class="antara"><span>Modal</span><span>{rp(hasilTutup.modal)}</span></div>
			<div class="antara"><span>+ Penjualan tunai</span><span>{rp(hasilTutup.tunai)}</span></div>
			{#if hasilTutup.masuk}<div class="antara"><span>+ Uang masuk</span><span>{rp(hasilTutup.masuk)}</span></div>{/if}
			{#if hasilTutup.keluar}<div class="antara"><span>− Belanja</span><span>{rp(hasilTutup.keluar)}</span></div>{/if}
			<div class="antara total"><span>Seharusnya di laci</span><span>{rp(hasilTutup.kas_sistem)}</span></div>
			<div class="antara"><span>Dihitung</span><span>{rp(hasilTutup.kas_hitung)}</span></div>
			<div class="antara"><b>Selisih</b><b class:merah={hasilTutup.selisih < 0} class:hijau={hasilTutup.selisih >= 0}>{hasilTutup.selisih > 0 ? '+' : ''}{rp(hasilTutup.selisih)}</b></div>
			<button class="utama penuh" onclick={() => (lembarShift = false)}>Selesai</button>
		</div>
	{:else}
		<form onsubmit={aksiShift} class="tumpuk">
			{#if app.me!.shift}
				{@const s = app.me!.shift}
				<p class="redup">Hitung semua uang tunai di laci, termasuk modal awal.</p>
				<div class="ringkas">
					<div class="antara"><span>Modal</span><span>{rp(s.modal)}</span></div>
					<div class="antara"><span>+ Penjualan tunai</span><span>{rp(s.tunai)}</span></div>
					{#if s.masuk}<div class="antara"><span>+ Uang masuk</span><span>{rp(s.masuk)}</span></div>{/if}
					{#if s.keluar}<div class="antara"><span>− Belanja</span><span>{rp(s.keluar)}</span></div>{/if}
					<div class="antara total"><span>Seharusnya</span><span>{rp(s.kas_sistem)}</span></div>
				</div>
				<label for="us">Uang di laci sekarang</label>
			{:else}
				<p class="redup">Opsional. Dipakai untuk mencocokkan uang di laci saat tutup.</p>
				<label for="us">Modal awal di laci</label>
			{/if}
			<input id="us" class="uang" inputmode="numeric" required value={uangShift} oninput={(e) => (uangShift = rupiahKetik(e.currentTarget.value))} placeholder="0" />
			<div class="galat" role="alert">{galat2}</div>
			<button class="utama penuh">{app.me!.shift ? 'Tutup shift' : 'Mulai shift'}</button>
		</form>
	{/if}
</Lembar>

<Lembar bind:buka={lembarBelanja} judul="Catat uang">
	<form onsubmit={catatKas} class="tumpuk">
		<div class="segmen" role="radiogroup" aria-label="Jenis">
			<label><input type="radio" bind:group={jenisKas} value="keluar" /><span>Uang keluar (belanja)</span></label>
			<label><input type="radio" bind:group={jenisKas} value="masuk" /><span>Uang masuk</span></label>
		</div>
		<div>
			<label for="ket">Untuk apa?</label>
			<input id="ket" bind:value={ket} required maxlength="80" placeholder="mis. beli es batu" enterkeyhint="next" />
		</div>
		<div>
			<label for="jml">Jumlah</label>
			<input id="jml" class="uang" inputmode="numeric" required value={jml} oninput={(e) => (jml = rupiahKetik(e.currentTarget.value))} placeholder="0" enterkeyhint="done" />
		</div>
		{#if app.me!.shift}<p class="bantuan">Tercatat di shift kamu: {jenisKas === 'keluar' ? 'mengurangi' : 'menambah'} uang yang seharusnya ada di laci.</p>{/if}
		<div class="galat" role="alert">{galat2}</div>
		<button class="utama penuh">Simpan</button>
	</form>
</Lembar>

<style>
	.masuk { margin-bottom: .75rem; background: var(--kuning-lembut); display: grid; gap: .4rem; }
	.baris-m { display: flex; gap: .6rem; align-items: center; text-align: left; width: 100%; font-weight: 400; }
	.baris-m .isi { flex: 1; min-width: 0; display: grid; }
	.baris-m .redup { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
	.kartu-2 { background: var(--kartu-2); padding: .6rem .8rem; border-radius: var(--r); margin: 0; }
	.produk .foto { width: 56px; height: 56px; object-fit: cover; border-radius: 10px; }
	.alat { display: flex; gap: .5rem; margin-bottom: .75rem; flex-wrap: wrap; }
	.chip { display: flex; gap: .4rem; overflow-x: auto; padding: .75rem 0 .25rem; scrollbar-width: none; }
	.chip button { min-height: 40px; border-radius: 99px; padding: .3rem 1rem; white-space: nowrap; }
	.chip .aktif { background: var(--teks); color: var(--bg); border-color: var(--teks); }
	.grid { list-style: none; padding: 0; margin: .75rem 0 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); gap: .6rem; }
	.produk {
		position: relative; width: 100%; height: 100%; display: grid; gap: .15rem; text-align: left; align-content: start;
		padding: .8rem; border-radius: var(--r-besar); background: var(--kartu); box-shadow: var(--bayang); min-height: 120px;
	}
	.produk.dipilih { border-color: var(--aksen); box-shadow: 0 0 0 2px var(--aksen); }
	.produk .ikon { font-size: 1.5rem; }
	.produk .nama { font-weight: 700; line-height: 1.25; }
	.produk .harga { color: var(--aksen); font-weight: 800; }
	.produk .stok { font-size: .82rem; font-weight: 500; }
	.produk .qty {
		position: absolute; top: .5rem; right: .5rem; min-width: 30px; height: 30px; padding: 0 .4rem; border-radius: 99px;
		background: var(--aksen); color: var(--aksen-teks); display: grid; place-items: center; font-weight: 800;
	}
	.bar-bayar {
		position: fixed; inset: auto 0 calc(60px + env(safe-area-inset-bottom)); z-index: 4; display: flex; gap: .5rem; align-items: center;
		padding: .6rem 1rem; background: color-mix(in oklab, var(--bg) 92%, transparent); backdrop-filter: blur(8px); border-top: 1px solid var(--garis);
	}
	.bar-bayar .besar { flex: 1; display: flex; justify-content: space-between; align-items: center; gap: .75rem; }
	.besar { min-height: 56px; font-size: 1.05rem; }
	.besar b { font-size: 1.15rem; }
	.penuh { width: 100%; }
	.item { list-style: none; padding: 0; margin: 0; }
	.item li { padding: .4rem 0; border-bottom: 1px solid var(--garis); }
	.item .n { min-width: 2ch; text-align: center; }
	.item button { width: 44px; padding: 0; font-size: 1.2rem; }
	summary { cursor: pointer; font-weight: 600; color: var(--aksen); min-height: 44px; display: flex; align-items: center; }
	.diskon { margin: .25rem 0 .75rem; }
	.diskon .segmen { flex: 0 0 120px; }
	.ringkas { background: var(--kartu-2); border-radius: var(--r); padding: .75rem 1rem; }
	.ringkas > div { padding: .15rem 0; }
	.total { font-size: 1.3rem; font-weight: 800; }
	.ringkas > div + .total { border-top: 1px solid var(--garis); margin-top: .35rem; padding-top: .5rem; }
	.uang { font-size: 1.5rem; font-weight: 700; }
	.cepat { display: flex; flex-wrap: wrap; gap: .4rem; margin-top: .5rem; }
	.kembali { font-size: 1.3rem; font-weight: 800; color: var(--hijau); margin: .5rem 0 0; }
	.kembali.kurang { color: var(--merah); }
	.kembali.besar { font-size: 1.6rem; }
	.selesai { text-align: center; }
	.qris { margin: 0; text-align: center; background: #fff; color: #222; border-radius: var(--r); padding: .75rem; }
	.qris img { width: min(260px, 70vw); height: auto; image-rendering: pixelated; }
	.qris figcaption { font-size: .9rem; }
	.merah { color: var(--merah); }
	.hijau { color: var(--hijau); }
</style>
