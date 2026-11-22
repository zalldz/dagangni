package app

import (
	"bytes"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"sort"
	"strconv"
	"strings"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	_ "golang.org/x/image/webp"
)

// QRIS statis → dinamis: nominal (tag 54) disisipkan, CRC dihitung ulang. Pembayaran tetap dikonfirmasi kasir.

func crc16(s string) string {
	crc := uint16(0xFFFF)
	for i := 0; i < len(s); i++ {
		crc ^= uint16(s[i]) << 8
		for j := 0; j < 8; j++ {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return fmt.Sprintf("%04X", crc)
}

type tlv struct{ tag, nilai string }

func pecahTLV(s string) ([]tlv, error) {
	var out []tlv
	for i := 0; i < len(s); {
		if i+4 > len(s) {
			return nil, gagal("QRIS rusak")
		}
		n, err := strconv.Atoi(s[i+2 : i+4])
		if err != nil || i+4+n > len(s) {
			return nil, gagal("QRIS rusak")
		}
		out = append(out, tlv{s[i : i+2], s[i+4 : i+4+n]})
		i += 4 + n
	}
	return out, nil
}

// cekQRIS memastikan teks QRIS statis utuh (CRC cocok).
func cekQRIS(s string) error {
	s = strings.TrimSpace(s)
	if len(s) < 12 || !strings.HasPrefix(s, "000201") || s[len(s)-8:len(s)-4] != "6304" || crc16(s[:len(s)-4]) != strings.ToUpper(s[len(s)-4:]) {
		return gagal("QRIS tidak valid. Pakai foto QRIS toko yang jelas dan utuh")
	}
	_, err := pecahTLV(s[:len(s)-8])
	return err
}

func QRISDinamis(statis string, nominal int64) (string, error) {
	statis = strings.TrimSpace(statis)
	if err := cekQRIS(statis); err != nil {
		return "", err
	}
	if nominal <= 0 {
		return "", gagal("Nominal harus lebih dari 0")
	}
	tags, _ := pecahTLV(statis[:len(statis)-8])
	var hasil []tlv
	for _, t := range tags {
		switch t.tag {
		case "01":
			hasil = append(hasil, tlv{"01", "12"}) // 11 = statis, 12 = dinamis
		case "54":
		default:
			hasil = append(hasil, t)
		}
	}
	hasil = append(hasil, tlv{"54", strconv.FormatInt(nominal, 10)})
	sort.SliceStable(hasil, func(i, j int) bool { return hasil[i].tag < hasil[j].tag }) // tag 54 di antara 53 dan 55+
	var b strings.Builder
	for _, t := range hasil {
		fmt.Fprintf(&b, "%s%02d%s", t.tag, len(t.nilai), t.nilai)
	}
	b.WriteString("6304")
	return b.String() + crc16(b.String()), nil
}

// bacaQRIS: teks QRIS dari foto/screenshot (jpeg/png/webp).
func bacaQRIS(data []byte) (string, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return "", gagal("File bukan gambar")
	}
	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return "", gagal("Gambar tidak bisa dibaca")
	}
	hints := map[gozxing.DecodeHintType]interface{}{gozxing.DecodeHintType_TRY_HARDER: true}
	res, err := qrcode.NewQRCodeReader().Decode(bmp, hints)
	if err != nil {
		return "", gagal("QR tidak terbaca. Foto ulang QRIS lebih dekat, terang, dan tidak miring")
	}
	if err := cekQRIS(res.GetText()); err != nil {
		return "", err
	}
	return res.GetText(), nil
}
