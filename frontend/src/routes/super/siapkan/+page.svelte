<script lang="ts">
	// Penyiapan akun superadmin dari link sekali pakai (dibuat di server): pindai QR 2FA, buat password.
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { api, pesan } from '$lib/api';

	const token = page.url.searchParams.get('token') ?? '';
	let info = $state<{ nama: string; rahasia: string; qr: string } | null>(null);
	let galat = $state('');
	let pw = $state('');
	let pw2 = $state('');
	let kode = $state('');
	let sibuk = $state(false);

	onMount(async () => {
		try {
			info = await api(`super/siapkan?token=${encodeURIComponent(token)}`);
		} catch (e) {
			galat = pesan(e);
		}
	});

	async function simpan(e: SubmitEvent) {
		e.preventDefault();
		galat = '';
		if (pw !== pw2) return void (galat = 'Kedua password tidak sama');
		sibuk = true;
		try {
			await api('super/siapkan', { token, password: pw, kode });
			goto('/super');
		} catch (err) {
			galat = pesan(err);
			kode = '';
		} finally {
			sibuk = false;
		}
	}
</script>

<svelte:head><title>Penyiapan superadmin · Dagangni</title><meta name="robots" content="noindex" /></svelte:head>

<main class="sa">
	<h1>Penyiapan superadmin</h1>
	{#if !info}
		<p class="galat" role="alert">{galat || 'Memuat…'}</p>
	{:else}
		<form class="kartu tumpuk" onsubmit={simpan}>
			<p>Akun: <b>{info.nama}</b></p>
			<ol class="langkah">
				<li>
					Buka aplikasi authenticator (Google Authenticator, Microsoft Authenticator, Authy) → tambah akun → <b>pindai QR</b>:
					<img src={info.qr} alt="QR 2FA" width="220" height="220" />
					<details><summary>Tidak bisa memindai? Ketik kunci ini</summary><code class="kunci">{info.rahasia}</code></details>
				</li>
				<li>
					<label for="pw">Buat password (min. 12 huruf, boleh kalimat)</label>
					<input id="pw" type="password" bind:value={pw} required minlength="12" autocomplete="new-password" />
					<label for="pw2" class="atas">Ulangi password</label>
					<input id="pw2" type="password" bind:value={pw2} required autocomplete="new-password" />
				</li>
				<li>
					<label for="k">Kode 6 angka dari aplikasi authenticator</label>
					<input id="k" bind:value={kode} required inputmode="numeric" pattern="[0-9]{'{'}6{'}'}" maxlength="6" autocomplete="one-time-code" class="kode" />
				</li>
			</ol>
			<div class="galat" role="alert">{galat}</div>
			<button class="utama" disabled={sibuk}>{sibuk ? 'Menyimpan…' : 'Selesai & masuk'}</button>
			<p class="bantuan">Simpan aplikasi authenticator baik-baik. Kalau HP hilang, penyiapan ulang hanya bisa dari server.</p>
		</form>
	{/if}
</main>

<style>
	.sa { max-width: 520px; margin: 0 auto; padding: 2rem 1rem; }
	.langkah { padding-left: 1.2rem; display: grid; gap: 1rem; }
	.langkah img { display: block; margin: .5rem 0; background: #fff; padding: 8px; border-radius: 8px; image-rendering: pixelated; }
	.kunci { display: block; word-break: break-all; user-select: all; background: var(--kartu-2); padding: .5rem; border-radius: 8px; margin-top: .4rem; }
	.atas { margin-top: .6rem; }
	.kode { font-size: 1.5rem; letter-spacing: .3em; text-align: center; }
</style>
