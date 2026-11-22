<script lang="ts">
	// Dialog modal bawaan browser: fokus terkunci, Esc & tombol kembali HP menutup. Di HP tampil sebagai lembar dari bawah.
	import type { Snippet } from 'svelte';
	let { buka = $bindable(false), judul, children }: { buka: boolean; judul: string; children: Snippet } = $props();
	let el: HTMLDialogElement;
	const id = 'j' + Math.random().toString(36).slice(2, 8);
	$effect(() => {
		if (buka && !el.open) el.showModal();
		else if (!buka && el.open) el.close();
	});
</script>

<dialog bind:this={el} aria-labelledby={id} onclose={() => (buka = false)} closedby="any">
	{#if buka}
		<div class="dalam">
			<div class="antara kepala">
				<h2 {id}>{judul}</h2>
				<button type="button" class="datar kecil" aria-label="Tutup" onclick={() => (buka = false)}>✕</button>
			</div>
			{@render children()}
		</div>
	{/if}
</dialog>

<style>
	.kepala { margin-bottom: .75rem; }
	.kepala h2 { margin: 0; }
</style>
