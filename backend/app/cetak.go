package app

import (
	"net/http"
	"strconv"

	qr "github.com/skip2/go-qrcode"
)

func (s *Server) strukPesanan(r *http.Request) (string, error) {
	id, err := idPath(r)
	if err != nil {
		return "", err
	}
	p := penggunaDari(r)
	o, err := s.ambilPesanan(r.Context(), p.TokoID, id)
	if err != nil {
		return "", err
	}
	t, err := s.ambilToko(r.Context(), p.TokoID)
	if err != nil {
		return "", err
	}
	return Struk(o, t, t.lokasi()), nil
}

// struk: teks untuk ditampilkan / dicetak lewat browser.
func (s *Server) struk(w http.ResponseWriter, r *http.Request) {
	teks, err := s.strukPesanan(r)
	if err != nil {
		s.salah(w, err)
		return
	}
	tulis(w, 200, map[string]string{"teks": teks})
}

// strukBin: byte ESC/POS untuk printer termal (dikirim HP ke aplikasi RawBT: Bluetooth atau LAN).
func (s *Server) strukBin(w http.ResponseWriter, r *http.Request) {
	teks, err := s.strukPesanan(r)
	if err != nil {
		s.salah(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	_, _ = w.Write(ESCPOS(teks))
}

func tulisPNG(w http.ResponseWriter, isi string) {
	png, err := qr.Encode(isi, qr.Medium, 512)
	if err != nil {
		http.Error(w, "QR gagal dibuat", 500)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(png)
}

// qrisPNG: QR pembayaran dengan nominal terisi (pelanggan tidak perlu mengetik jumlah).
func (s *Server) qrisPNG(w http.ResponseWriter, r *http.Request) {
	nominal, _ := strconv.ParseInt(r.URL.Query().Get("nominal"), 10, 64)
	t, err := s.ambilToko(r.Context(), penggunaDari(r).TokoID)
	if err != nil {
		s.salah(w, err)
		return
	}
	if !t.AdaQRIS {
		tulis(w, 404, map[string]string{"error": "QRIS toko belum diatur"})
		return
	}
	isi, err := QRISDinamis(t.QRIS, nominal)
	if err != nil {
		s.salah(w, err)
		return
	}
	tulisPNG(w, isi)
}
