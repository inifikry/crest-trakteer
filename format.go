package main

import (
	"fmt"
	"strconv"
	"strings"
)

// formatIDR mengubah 30000 menjadi "30.000" (pemisah ribuan titik,
// tanpa "Rp" di depan, supaya pemanggil bisa menaruh prefix sendiri).
func formatIDR(amount int64) string {
	if amount < 0 {
		return "-" + formatIDR(-amount)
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

// formatTipBody membuat teks kartu Crest, contoh:
// "Budi • 3 Kopi • Rp30.000"
// Pesan supporter ditambah di baris kedua bila ada, dipotong 120 karakter.
func formatTipBody(tip Tip) string {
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
	body := fmt.Sprintf("%s • %d %s • Rp%s", name, quantity, unit, formatIDR(tip.Price))
	if msg := strings.TrimSpace(tip.SupporterMessage); msg != "" {
		msg = strings.ReplaceAll(msg, "\n", " ")
		if len([]rune(msg)) > 120 {
			msg = string([]rune(msg)[:120]) + "…"
		}
		body += "\n" + msg
	}
	return body
}
