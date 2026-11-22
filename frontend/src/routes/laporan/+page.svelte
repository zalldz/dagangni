<script lang="ts">
	import { onMount } from 'svelte';
	import { app } from '$lib/app.svelte';
	import { api, rp, pesan, tanggalJam } from '$lib/api';

	let hari = $state('1');
	let l = $state<any>(null);
	let kas = $state<any[]>([]);
	let galat = $state('');

	async function muat() {
		galat = '';
		try {
			[l, kas] = await Promise.all([api(`laporan?hari=${hari}`), api(`kas?hari=${hari}`).then((r) => r.kas)]);
		} catch (e) {
			galat = pesan(e);
		}
	}
	onMount(muat);

	async function hapus(k: any) {
		if (!confirm(`Hapus catatan "${k.keterangan}" ${rp(k.jumlah)}?`)) return;
		try {
			await api(`kas/${k.id}/hapus`, {});
			await muat();
		} catch (e) {
			galat = pesan(e);
		}
	}
	const label: Record<string, string> = { tunai: 'Tunai', qris: 'QRIS', transfer: 'Transfer' };
	const maksHari = $derived(Math.max(1, ...(l?.per_hari ?? []).map((d: any) => d.omzet)));
	const tgl = (s: string) => new Date(s + 'T00:00').toLocaleDateString('id-ID', { day: 'numeric', month: 'short' });
</script>

{#if app.me?.pengguna.peran !== 'owner'}
	<div class="kosong"><b>Khusus pemilik toko</b></div>
{:else}
	<div class="segmen" role="radiogroup" aria-label="Rentang">
		{#each [['1', 'Hari ini'], ['7', '7 hari'], ['30', '30 hari']] as [v, t]}
			<label><input type="radio" bind:group={hari} value={v} onchange={muat} /><span>{t}</span></label>
		{/each}
	</div>

	<div class="galat" role="alert">{galat}</div>

	{#if l}
		<div class="angka">
			<div class="kartu"><div class="label-kecil">Omzet</div><div class="nilai">{rp(l.omzet)}</div><div class="redup">{l.transaksi} transaksi</div></div>
			<div class="kartu"><div class="label-kecil">Pengeluaran</div><div class="nilai">{rp(l.pengeluaran)}</div>{#if l.uang_masuk_lain}<div class="redup">+{rp(l.uang_masuk_lain)} masuk lain</div>{/if}</div>
			<div class="kartu sorot"><div class="label-kecil">Uang bersih</div><div class="nilai">{rp(l.bersih)}</div><div class="redup">omzet + masuk − keluar</div></div>
		</div>

		{#if l.per_hari.length > 1}
			<section class="kartu">
				<h3>Omzet per hari</h3>
				<ol class="batang">
					{#each l.per_hari as d}
						<li title="{tgl(d.nama)}: {rp(d.omzet)}">
							<span class="nilai-b">{(d.omzet / 1000).toLocaleString('id-ID', { maximumFractionDigits: 0 })}rb</span>
							<span class="b" style="height: {Math.max(4, (d.omzet / maksHari) * 100)}%"></span>
							<span class="tgl">{tgl(d.nama)}</span>
						</li>
					{/each}
				</ol>
			</section>
		{/if}

		<div class="dua">
			<section class="kartu">
				<h3>Per metode bayar</h3>
				{#each l.per_metode as m}<div class="antara baris-l"><span>{label[m.nama] ?? m.nama} <span class="redup">({m.jumlah}×)</span></span><b>{rp(m.omzet)}</b></div>{:else}<p class="redup">Belum ada.</p>{/each}
				{#if l.per_kasir.length > 1}
					<h3 class="sub">Per kasir</h3>
					{#each l.per_kasir as k}<div class="antara baris-l"><span>{k.nama} <span class="redup">({k.jumlah}×)</span></span><b>{rp(k.omzet)}</b></div>{/each}
				{/if}
			</section>
			<section class="kartu">
				<h3>Terlaris</h3>
				{#each l.terlaris as t, i}<div class="antara baris-l"><span>{i + 1}. {t.nama}</span><span><b>{t.jumlah}</b> <span class="redup">terjual</span></span></div>{:else}<p class="redup">Belum ada.</p>{/each}
			</section>
		</div>

		{#if l.menipis.length}
			<section class="kartu peringatan">
				<h3>⚠️ Stok menipis</h3>
				{#each l.menipis as m}<div class="antara baris-l"><span>{m.nama}</span><b>{m.jumlah === 0 ? 'Habis' : `sisa ${m.jumlah}`}</b></div>{/each}
				<a href="/kelola">Tambah stok →</a>
			</section>
		{/if}

		<section class="kartu">
			<h3>Catatan uang manual</h3>
			<p class="bantuan">Belanja & uang masuk di luar penjualan. Catat baru lewat tombol <b>Catat belanja</b> di layar Kasir.</p>
			{#each kas as k (k.id)}
				<div class="baris baris-l">
					<div class="isi"><b>{k.jenis === 'keluar' ? '−' : '+'} {k.keterangan}</b><div class="redup">{tanggalJam(k.waktu)} · {k.oleh}{k.dari_laci ? ' · dari laci' : ''}</div></div>
					<b>{rp(k.jumlah)}</b>
					<button class="kecil bahaya" aria-label="Hapus {k.keterangan}" onclick={() => hapus(k)}>Hapus</button>
				</div>
			{:else}<p class="redup">Tidak ada.</p>{/each}
		</section>

		<section class="kartu">
			<h3>Unduh untuk Excel</h3>
			<div class="baris unduh">
				<a class="tombol" href="/api/ekspor.csv?hari={hari}" download>⬇ Transaksi</a>
				<a class="tombol" href="/api/ekspor.csv?hari={hari}&jenis=item" download>⬇ Rincian produk</a>
			</div>
		</section>
	{/if}
{/if}

<style>
	.angka { display: grid; grid-template-columns: repeat(auto-fit, minmax(180px, 1fr)); gap: .6rem; margin: 1rem 0; }
	.angka .nilai { font-size: 1.5rem; font-weight: 800; margin: .15rem 0; }
	.sorot { background: var(--aksen-lembut); border-color: transparent; }
	section { margin-bottom: .75rem; }
	.dua { display: grid; grid-template-columns: repeat(auto-fit, minmax(280px, 1fr)); gap: .75rem; }
	.dua section { margin: 0 0 .75rem; }
	.sub { margin-top: 1rem; }
	.baris-l { padding: .45rem 0; border-bottom: 1px solid var(--garis); }
	.baris-l:last-of-type { border-bottom: 0; }
	.peringatan { background: var(--kuning-lembut); }
	.batang { list-style: none; padding: 0; margin: 0; display: flex; align-items: flex-end; gap: 4px; height: 160px; overflow-x: auto; }
	.batang li { flex: 1 0 28px; display: flex; flex-direction: column; align-items: center; justify-content: flex-end; height: 100%; gap: 2px; }
	.batang .b { width: 70%; background: var(--aksen); border-radius: 4px 4px 0 0; }
	.batang .tgl, .batang .nilai-b { font-size: .68rem; color: var(--redup); white-space: nowrap; }
	.unduh { flex-wrap: wrap; }
	.tombol { display: inline-grid; place-items: center; min-height: 48px; padding: 0 1rem; border-radius: var(--r); border: 1px solid var(--garis); text-decoration: none; font-weight: 600; color: var(--teks); }
</style>
