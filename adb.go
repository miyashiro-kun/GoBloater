package main

import (
	"bytes"
	_ "embed"
	"os"
	"os/exec"
	"path/filepath"
)

//go:embed assets/adb.exe
var adbExe []byte

//go:embed assets/AdbWinApi.dll
var adbAPI []byte

//go:embed assets/AdbWinUsbApi.dll
var adbUSBAPI []byte

//go:embed assets/NOTICE.txt
var notice []byte

//go:embed assets/classes.dex
var iconsDex []byte

func appDir() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base = "."
	}
	return filepath.Join(base, "AndroidDebloater")
}

func setupADB() {
	_ = os.MkdirAll(appDir(), 0o755)
	files := map[string][]byte{
		"adb.exe":          adbExe,
		"AdbWinApi.dll":    adbAPI,
		"AdbWinUsbApi.dll": adbUSBAPI,
		"NOTICE.txt":       notice,
		"icons.dex":        iconsDex,
	}
	for name, data := range files {
		// gagal tanpa efek samping kalau adb sedang berjalan
		_ = os.WriteFile(filepath.Join(appDir(), name), data, 0o755)
	}
}

// runADB mengembalikan gabungan stdout+stderr, juga saat perintah gagal.
func runADB(args ...string) (string, error) {
	cmd := exec.Command(filepath.Join(appDir(), "adb.exe"), args...)
	hideWindow(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	text := stdout.String() + stderr.String()
	if err != nil && text == "" {
		text = err.Error()
	}
	return text, err
}
