<script lang="ts">
	// Lembar QR meja untuk dicetak & ditempel di meja. Pelanggan scan → menu toko dengan nomor meja.
	import { app } from '$lib/app.svelte';
	let jumlah = $state(8);
	const meja = $derived(Array.from({ length: Math.min(Math.max(jumlah, 1), 60) }, (_, i) => i + 1));
</script>

{#if app.me?.pengguna.peran === 'owner'}
	<div class="atur">
		<a href="/kelola">← Kembali</a>
		<label for="j">Jumlah meja</label>
		<input id="j" type="number" min="1" max="60" inputmode="numeric" bind:value={jumlah} />
		<button class="utama" onclick={() => print()}>🖨 Cetak</button>
	</div>
	<div class="lembar">
		{#each meja as n}
			<figure>
				<b>{app.me.pengguna.nama_toko}</b>
				<img src="/api/meja/qr.png?meja={n}" alt="QR meja {n}" width="180" height="180" />
				<figcaption>Meja {n}<small>Scan untuk lihat menu & pesan</small></figcaption>
			</figure>
		{/each}
	</div>
{/if}

<style>
	.atur { display: flex; flex-wrap: wrap; gap: .6rem; align-items: end; margin-bottom: 1rem; }
	.atur input { width: 110px; }
	.atur label { margin: 0; align-self: center; }
	.lembar { display: grid; grid-template-columns: repeat(auto-fill, minmax(200px, 1fr)); gap: .75rem; }
	figure { margin: 0; background: #fff; color: #111; border: 2px dashed #999; border-radius: 12px; padding: .75rem; text-align: center; break-inside: avoid; }
	figure img { width: 100%; max-width: 180px; height: auto; image-rendering: pixelated; }
	figcaption { font-size: 1.4rem; font-weight: 800; display: grid; }
	figcaption small { font-size: .8rem; font-weight: 500; }
	@media print {
		.atur, :global(header), :global(nav) { display: none !important; }
		:global(main) { padding: 0 !important; max-width: none !important; }
		.lembar { grid-template-columns: repeat(3, 1fr); }
	}
</style>
