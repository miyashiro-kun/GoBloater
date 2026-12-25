package main

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

//go:embed ui.html
var page []byte

var actions = map[string]action{
	"disable": actDisable, "enable": actEnable, "uninstall": actUninstall,
	"restore": actRestore, "stop": actStop,
}

type request struct {
	Action string   `json:"action"` // kosong = hanya muat ulang
	IDs    []string `json:"ids"`
	Root   bool     `json:"root"`
}

type response struct {
	Apps   []*pkg `json:"apps"` // null kalau gagal dimuat
	Status string `json:"status"`
}

var mu sync.Mutex // satu pekerjaan adb dalam satu waktu

func run(req request) response {
	mu.Lock()
	defer mu.Unlock()

	var lines []string
	if a, ok := actions[req.Action]; ok {
		allowed := true
		if req.Root {
			out, err := runADB("shell", "su -c id")
			allowed = err == nil && strings.Contains(out, "uid=0")
		}
		if allowed {
			for _, id := range req.IDs {
				if !validID.MatchString(id) || isCritical(id) {
					lines = append(lines, "Ditolak: "+id)
					continue
				}
				lines = append(lines, applyAction(a, id, req.Root))
			}
		} else {
			lines = append(lines, "Akses root tidak tersedia. Pastikan HP sudah root dan izinkan Shell di aplikasi root.")
		}
	}
	apps, err := loadApps()
	if err != nil {
		lines = append(lines, err.Error())
	}
	status := strings.Join(lines, "\n")
	if status == "" {
		status = "Siap."
	}
	return response{Apps: apps, Status: status}
}

// fatal menulis pesan ke berkas karena build windowsgui tidak punya konsol.
func fatal(err error) {
	_ = os.WriteFile("debloater-error.txt", []byte(err.Error()), 0o644)
	log.Fatal(err)
}

func main() {
	setupADB()

	secret := make([]byte, 16)
	if _, err := rand.Read(secret); err != nil {
		fatal(err)
	}
	token := hex.EncodeToString(secret)

	// hanya bisa diakses dari komputer ini
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fatal(err)
	}

	// api hanya menerima POST yang membawa token milik halaman ini
	api := func(handler http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.Header.Get("X-Token") != token {
				http.Error(w, "ditolak", http.StatusForbidden)
				return
			}
			handler(w, r)
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(page)
	})
	mux.HandleFunc("/run", api(func(w http.ResponseWriter, r *http.Request) {
		var req request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(run(req))
	}))
	mux.HandleFunc("/quit", api(func(http.ResponseWriter, *http.Request) {
		go func() {
			time.Sleep(300 * time.Millisecond)
			mu.Lock() // tunggu pekerjaan adb selesai
			os.Exit(0)
		}()
	}))

	url := "http://" + listener.Addr().String() + "/#" + token
	if err := exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start(); err != nil {
		fatal(err)
	}
	fatal(http.Serve(listener, mux))
}
