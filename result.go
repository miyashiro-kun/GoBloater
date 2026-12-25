package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type result struct {
	id, output, reason string
	ok                 bool
}

// Pesan ADB/Android yang dikenal, diterjemahkan ke penyebab dan saran.
var reasons = []struct{ pattern, text string }{
	{"unauthorized", "HP belum mengizinkan komputer ini. Buka kunci HP lalu tekan \"Izinkan\" pada dialog USB debugging."},
	{"no devices", "HP tidak terdeteksi. Cek kabel data, driver USB, dan aktifkan USB debugging."},
	{"device offline", "HP offline. Cabut lalu pasang lagi kabel USB."},
	{"more than one device", "Ada lebih dari satu perangkat terhubung. Sisakan satu HP saja (tutup juga emulator)."},
	{"not found: device", "HP terputus saat proses berjalan."},
	{"delete_failed_device_policy_manager", "Aplikasi ini admin perangkat. Matikan dulu di Pengaturan > Keamanan > Aplikasi admin perangkat."},
	{"delete_failed_user_restricted", "Uninstall dibatasi oleh kebijakan HP (misalnya HP kantor atau profil terbatas)."},
	{"delete_failed_owner_blocked", "Uninstall diblokir oleh pemilik perangkat (HP dikelola kantor)."},
	{"delete_failed_internal_error", "Android menolak uninstall. Coba Nonaktifkan saja."},
	{"protected package", "Package dilindungi oleh pabrikan HP dan tidak boleh diubah tanpa root."},
	{"cannot disable", "Android melarang aplikasi ini dinonaktifkan."},
	{"securityexception", "Izin ditolak Android atau pabrikan HP. Coba Mode root, atau aktifkan \"USB debugging (Pengaturan keamanan)\" bila ada."},
	{"not installed for", "Aplikasi sudah tidak terpasang untuk pengguna ini."},
	{"namenotfoundexception", "Package tidak ada di HP, jadi tidak bisa dipulihkan."},
	{"unknown package", "Package tidak ditemukan di HP."},
	{"permission denied", "Izin ditolak. Untuk Mode root, izinkan Shell di aplikasi root."},
}

func explain(output string) string {
	low := strings.ToLower(output)
	for _, r := range reasons {
		if strings.Contains(low, r.pattern) {
			return r.text
		}
	}
	return "Penyebab tidak dikenali, lihat pesan asli dari HP."
}

// succeeded menilai teks keluaran, karena pm bisa keluar dengan kode 0 walau gagal.
func succeeded(a action, output string, err error) bool {
	low := strings.ToLower(output)
	if err != nil || strings.Contains(low, "exception") || strings.Contains(low, "failure") || strings.Contains(low, "error:") {
		return false
	}
	switch a {
	case actDisable, actEnable:
		return strings.Contains(low, "new state")
	case actUninstall:
		return strings.Contains(low, "success")
	case actRestore:
		return strings.Contains(low, "installed for user")
	}
	return true // force-stop tidak mencetak apa pun kalau berhasil
}

// verify mencocokkan hasil dengan status aplikasi yang dibaca ulang dari HP.
func verify(a action, r *result, apps []*pkg) {
	if a == actStop {
		return
	}
	var p *pkg
	for _, x := range apps {
		if x.ID == r.id {
			p = x
		}
	}
	var done bool
	switch a {
	case actDisable:
		done = p != nil && p.Installed && !p.Enabled
	case actEnable:
		done = p != nil && p.Installed && p.Enabled
	case actUninstall:
		done = p == nil || !p.Installed
	case actRestore:
		done = p != nil && p.Installed
	}
	if r.ok && !done {
		r.reason = "Perintah diterima, tapi status di HP tidak berubah. Kemungkinan dikembalikan atau dikunci oleh sistem HP."
	}
	r.ok = done
}

func (r result) format(a action, name string) string {
	mark := "✔ BERHASIL"
	if !r.ok {
		mark = "✖ GAGAL"
	}
	line := fmt.Sprintf("%s - %s: %s (%s)", mark, actionNames[a], name, r.id)
	if !r.ok {
		reason := r.reason
		if reason == "" {
			reason = explain(r.output)
		}
		line += "\n    Alasan: " + reason
		if out := strings.TrimSpace(r.output); out != "" {
			// stack trace Java bisa panjang, ambil beberapa baris pertama
			parts := strings.Split(out, "\n")
			parts = parts[:min(len(parts), 3)]
			line += "\n    Pesan dari HP: " + strings.Join(parts, " | ")
		}
	}
	return line
}

func historyPath() string { return filepath.Join(appDir(), "riwayat.txt") }

func writeHistory(text string) {
	f, err := os.OpenFile(historyPath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "[%s] %s\n", time.Now().Format("2006-01-02 15:04:05"), text)
}
