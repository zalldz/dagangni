package app

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

func uang(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// bungkus memecah teks per kata agar muat w kolom.
func bungkus(s string, w int) []string {
	var out []string
	baris := ""
	for _, k := range strings.Fields(s) {
		for utf8.RuneCountInString(k) > w { // kata lebih panjang dari kertas
			out, k = append(out, string([]rune(k)[:w])), string([]rune(k)[w:])
		}
		switch {
		case baris == "":
			baris = k
		case utf8.RuneCountInString(baris)+1+utf8.RuneCountInString(k) <= w:
			baris += " " + k
		default:
			out, baris = append(out, baris), k
		}
	}
	if baris != "" {
		out = append(out, baris)
	}
	return out
}

func tengah(s string, w int) string {
	n := utf8.RuneCountInString(s)
	if n >= w {
		return s
	}
	return strings.Repeat(" ", (w-n)/2) + s
}

func kiriKanan(kiri, kanan string, w int) string {
	nk, nn := utf8.RuneCountInString(kiri), utf8.RuneCountInString(kanan)
	if nk+nn+1 > w {
		kiri = string([]rune(kiri)[:max(w-nn-1, 0)])
		nk = utf8.RuneCountInString(kiri)
	}
	return kiri + strings.Repeat(" ", max(w-nk-nn, 1)) + kanan
}

var namaMetode = map[string]string{"tunai": "Tunai", "qris": "QRIS", "transfer": "Transfer"}

// Struk teks polos selebar t.LebarStruk karakter (32 = kertas 58mm, 48 = 80mm).
func Struk(o *Pesanan, t Toko, loc *time.Location) string {
	w := t.LebarStruk
	garis := strings.Repeat("-", w)
	var out []string
	for _, x := range bungkus(strings.ToUpper(t.Nama), w) {
		out = append(out, tengah(x, w))
	}
	for _, x := range bungkus(t.Alamat, w) {
		out = append(out, tengah(x, w))
	}
	out = append(out, garis, kiriKanan("#"+strconv.FormatInt(o.ID, 10), o.Waktu.In(loc).Format("02/01/06 15:04"), w), "Kasir: "+o.Kasir, garis)
	if o.Status == "batal" {
		out = append(out, tengah("*** DIBATALKAN ***", w), garis)
	}
	for _, it := range o.Items {
		out = append(out, bungkus(it.Nama, w)...)
		out = append(out, kiriKanan("  "+strconv.Itoa(it.Qty)+" x "+uang(it.Harga), uang(int64(it.Qty)*it.Harga), w))
	}
	out = append(out, garis)
	if o.Diskon != 0 || o.Pajak != 0 || o.Ongkir != 0 {
		out = append(out, kiriKanan("Subtotal", uang(o.Subtotal), w))
	}
	if o.Diskon != 0 {
		out = append(out, kiriKanan("Diskon", "-"+uang(o.Diskon), w))
	}
	if o.Pajak != 0 {
		out = append(out, kiriKanan("Pajak", uang(o.Pajak), w))
	}
	if o.Ongkir != 0 {
		out = append(out, kiriKanan("Ongkir", uang(o.Ongkir), w))
	}
	out = append(out, kiriKanan("TOTAL", uang(o.Total), w), kiriKanan("Bayar ("+namaMetode[o.Metode]+")", uang(o.Bayar), w))
	if o.Kembali != 0 {
		out = append(out, kiriKanan("Kembali", uang(o.Kembali), w))
	}
	out = append(out, garis)
	for _, x := range bungkus(t.Footer, w) {
		out = append(out, tengah(x, w))
	}
	return strings.Join(out, "\n")
}

// ESCPOS: init + teks + spasi + potong kertas. Huruf di luar ASCII jadi '?' (printer termal murah tidak punya font UTF-8).
func ESCPOS(teks string) []byte {
	b := []byte{0x1b, '@'}
	for _, r := range teks {
		if r < 128 {
			b = append(b, byte(r))
		} else {
			b = append(b, '?')
		}
	}
	return append(b, '\n', '\n', '\n', '\n', 0x1d, 'V', 0x41, 0x10)
}
