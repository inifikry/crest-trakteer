package core

import (
	"fmt"
	"strconv"
	"strings"
)

// FormatIDR mengubah 30000 menjadi "30.000" (pemisah ribuan titik,
// tanpa "Rp" di depan, supaya pemanggil bisa menaruh prefix sendiri).
func FormatIDR(amount int64) string {
	if amount < 0 {
		return "-" + FormatIDR(-amount)
	}
	s := strconv.FormatInt(amount, 10)
	var parts []string
	for len(s) > 3 {
		parts = append([]string{s[len(s)-3:]}, parts...)
		s = s[:len(s)-3]
	}
	parts = append([]string{s}, parts...)
	return strings.Join(parts, ".")
}

// FormatTipBody membuat teks kartu Crest, contoh:
// "Budi • 3 Kopi • Rp30.000: "Semangat terus, bang!""
// Pesan supporter ditaruh di baris yang SAMA dengan ringkasan, karena
// popup live Crest ternyata tidak menampilkan baris kedua body
// (terbukti di rc.5: kartu terkirim dengan body dua baris, tapi
// pesannya tidak terlihat). Pesan dipotong 120 karakter.
// FormatQuantity menampilkan 1 (bukan 1.0) untuk quantity bulat, dan
// 0.9 apa adanya untuk quantity desimal seperti di Trakteer.
func FormatQuantity(q float64) string {
	if q == float64(int64(q)) {
		return strconv.FormatInt(int64(q), 10)
	}
	return strconv.FormatFloat(q, 'f', -1, 64)
}

func FormatTipBody(tip Tip) string {
	quantity := tip.Quantity
	if quantity <= 0 {
		quantity = 1
	}
	unit := tip.Unit
	if unit == "" {
		unit = "Kopi"
	}
	name := tip.SupporterName
	if name == "" {
		name = "Supporter"
	}
	body := fmt.Sprintf("%s • %s %s • Rp%s", name, FormatQuantity(quantity), unit, FormatIDR(tip.Price))
	if msg := strings.TrimSpace(tip.SupporterMessage); msg != "" {
		msg = strings.ReplaceAll(msg, "\n", " ")
		if len([]rune(msg)) > 120 {
			msg = string([]rune(msg)[:120]) + "…"
		}
		body += ": \"" + msg + "\""
	}
	return body
}
