<script lang="ts">
	import { onMount } from 'svelte';
	import { app, hapusGagal, kirimAntre } from '$lib/app.svelte';
	import { api, rp, pesan, jam, tanggalJam, Offline } from '$lib/api';
	import Lembar from '$lib/Lembar.svelte';
	import { cetakBrowser, cetakRawBT } from '$lib/cetak';

	let daftar = $state<any[]>([]);
	let galat = $state('');
	let tgl = $state(''); // kosong = hari ini
	let pilih = $state<any>(null);
	let lembar = $state(false);
	let metodeBaru = $state('tunai');
	const owner = $derived(app.me!.pengguna.peran === 'owner');
	const antreSaya = $derived(app.antre.filter((a) => a.pengguna_id === app.me!.pengguna.id));
	const omzet = $derived(daftar.filter((o) => o.status === 'selesai').reduce((a, o) => a + o.total, 0));

	async function muat() {
		galat = '';
		try {
			daftar = (await api('pesanan' + (tgl ? `?tanggal=${tgl}` : ''))).pesanan;
		} catch (e) {
			galat = e instanceof Offline ? 'Sedang offline — riwayat tampil lagi saat internet kembali.' : pesan(e);
		}
	}
	onMount(muat);
	const hariIni = () => new Date().toLocaleDateString('sv-SE'); // YYYY-MM-DD lokal
	function geser(n: number) {
		const d = new Date((tgl || hariIni()) + 'T12:00:00');
		d.setDate(d.getDate() + n);
		tgl = d.toLocaleDateString('sv-SE');
		muat();
	}

	function buka(o: any) {
		pilih = o;
		metodeBaru = o.metode;
		galat = '';
		lembar = true;
	}
	async function aksi(jalan: () => Promise<unknown>) {
		try {
			await jalan();
			lembar = false;
			await muat();
		} catch (e) {
			galat = pesan(e);
		}
	}
	const label: Record<string, string> = { tunai: 'Tunai', qris: 'QRIS', transfer: 'Transfer' };
</script>

<div class="antara kepala">
	<h2>{!tgl || tgl === hariIni() ? 'Hari ini' : tgl}</h2>
	<span class="redup">{daftar.filter((o) => o.status === 'selesai').length} transaksi · <b>{rp(omzet)}</b></span>
</div>

<div class="baris tgl">
	<button class="kecil" onclick={() => geser(-1)} aria-label="Hari sebelumnya">◀</button>
	<input type="date" class="isi" value={tgl || hariIni()} max={hariIni()} onchange={(e) => { tgl = e.currentTarget.value; muat(); }} />
	<button class="kecil" onclick={() => geser(1)} disabled={!tgl || tgl >= hariIni()} aria-label="Hari berikutnya">▶</button>
</div>

{#if antreSaya.length}
	<section class="kartu kuning tumpuk">
		<div class="antara"><b>Menunggu dikirim ({antreSaya.length})</b><button class="kecil" onclick={() => kirimAntre().then(muat)}>Kirim sekarang</button></div>
		{#each antreSaya as a}
			<div class="antara"><span>{jam(a.waktu)} · {a.ringkas}</span><b>{rp(a.total)}</b></div>
		{/each}
	</section>
{/if}

{#if app.gagal.length}
	<section class="kartu merah tumpuk">
		<b>Transaksi offline yang ditolak server</b>
		<p class="bantuan">Biasanya karena stok habis atau produk sudah dinonaktifkan. Catat manual bila uangnya sudah diterima.</p>
		{#each app.gagal as g}
			<div class="antara"><span>{tanggalJam(g.waktu)} · {g.ringkas} — <i>{g.error}</i></span><button class="kecil" onclick={() => hapusGagal(g.kunci)}>Sudah dicatat</button></div>
		{/each}
	</section>
{/if}

<div class="galat" role="alert">{lembar ? '' : galat}</div>

{#if daftar.length}
	<ul class="daftar">
		{#each daftar as o (o.id)}
			<li>
				<button class="baris-o" class:batal={o.status === 'batal'} onclick={() => buka(o)}>
					<span class="isi">
						<b>#{o.id} · {jam(o.waktu)}</b>
						<span class="redup">{o.kasir} · {label[o.metode]}{o.disetujui ? ` · diskon disetujui ${o.disetujui}` : ''}</span>
					</span>
					{#if o.status === 'batal'}<span class="lencana merah">Batal</span>{/if}
					<b class="jml">{rp(o.total)}</b>
				</button>
			</li>
		{/each}
	</ul>
{:else if !galat}
	<div class="kosong"><b>Belum ada transaksi</b>Tidak ada transaksi di tanggal ini.</div>
{/if}

<Lembar bind:buka={lembar} judul={pilih ? `Transaksi #${pilih.id}` : ''}>
	{#if pilih}
		<div class="tumpuk">
			<p class="redup">{tanggalJam(pilih.waktu)} · {pilih.kasir} · {label[pilih.metode]}</p>
			<div class="ringkas">
				<div class="antara"><span>Subtotal</span><span>{rp(pilih.subtotal)}</span></div>
				{#if pilih.diskon}<div class="antara"><span>Diskon</span><span>−{rp(pilih.diskon)}</span></div>{/if}
				{#if pilih.pajak}<div class="antara"><span>Pajak</span><span>{rp(pilih.pajak)}</span></div>{/if}
				<div class="antara"><b>Total</b><b>{rp(pilih.total)}</b></div>
				{#if pilih.metode === 'tunai'}<div class="antara redup"><span>Diterima / kembali</span><span>{rp(pilih.bayar)} / {rp(pilih.kembali)}</span></div>{/if}
			</div>
			<div class="baris">
				<button class="isi" onclick={() => cetakBrowser(pilih.id).catch((e) => (galat = pesan(e)))}>🖨 Cetak struk</button>
				<button class="isi" onclick={() => cetakRawBT(pilih.id).catch((e) => (galat = pesan(e)))}>Printer Bluetooth</button>
			</div>
			{#if owner && pilih.status === 'selesai'}
				<div>
					<label for="m">Kasir salah pilih metode bayar?</label>
					<div class="baris">
						<select id="m" class="isi" bind:value={metodeBaru}>
							<option value="tunai">Tunai</option><option value="qris">QRIS</option><option value="transfer">Transfer</option>
						</select>
						<button disabled={metodeBaru === pilih.metode} onclick={() => aksi(() => api(`pesanan/${pilih.id}/metode`, { metode: metodeBaru }))}>Simpan</button>
					</div>
				</div>
				<div class="galat" role="alert">{galat}</div>
				<button class="bahaya" onclick={() => confirm(`Batalkan transaksi #${pilih.id}? Stok dikembalikan.`) && aksi(() => api(`pesanan/${pilih.id}/batal`, {}))}>Batalkan transaksi</button>
			{/if}
		</div>
	{/if}
</Lembar>

<style>
	.kepala { margin-bottom: .75rem; }
	.tgl { margin-bottom: .75rem; }
	.kepala h2 { margin: 0; }
	section { margin-bottom: 1rem; }
	section.kuning { background: var(--kuning-lembut); }
	section.merah { background: var(--merah-lembut); }
	.daftar { list-style: none; padding: 0; margin: 0; display: grid; gap: .5rem; }
	.baris-o { width: 100%; display: flex; gap: .75rem; align-items: center; text-align: left; padding: .75rem 1rem; border-radius: var(--r); font-weight: 400; }
	.baris-o .isi { flex: 1; min-width: 0; display: grid; }
	.baris-o.batal .jml { text-decoration: line-through; color: var(--redup); }
	.jml { white-space: nowrap; }
	.ringkas { background: var(--kartu-2); border-radius: var(--r); padding: .75rem 1rem; display: grid; gap: .2rem; }
	.bahaya { width: 100%; }
</style>
