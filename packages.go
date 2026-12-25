package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

var (
	colPrimary = color.NRGBA{0, 106, 96, 255}
	colTonal   = color.NRGBA{204, 232, 226, 255}
	colSurface = color.NRGBA{244, 251, 248, 255}
	colCard    = color.NRGBA{233, 239, 237, 255}
	colDanger  = color.NRGBA{186, 26, 26, 255}
	colWarn    = color.NRGBA{150, 90, 0, 255}
)

// Menghapus package ini bisa membuat HP gagal boot atau tidak bisa dipakai.
var critical = []string{
	"android", "com.android.systemui", "com.android.settings", "com.android.shell",
	"com.android.phone", "com.android.providers.settings", "com.google.android.packageinstaller",
	"com.android.packageinstaller", "com.google.android.gms",
}

var risky = []string{
	"systemui", "provider", "telephony", "telecom", ".phone", ".ims", "bluetooth",
	"inputmethod", "webview", "permissioncontroller", "packageinstaller", "launcher",
	"framework", "com.android.server",
}

var safePrefixes = []string{
	"com.facebook.", "com.google.android.youtube", "com.google.android.apps.tachyon",
	"com.google.android.videos", "com.google.android.apps.youtube.music",
	"com.google.android.apps.magazines", "com.google.android.feedback", "com.vivo.Tips",
	"com.netflix.",
}

func isCritical(id string) bool { return slices.Contains(critical, id) }

// rating: panduan kasar berdasarkan nama package, bukan jaminan.
func rating(id string, system bool) (string, color.Color) {
	contains := func(k string) bool { return strings.Contains(id, k) }
	prefix := func(k string) bool { return strings.HasPrefix(id, k) }
	switch {
	case isCritical(id) || (system && slices.ContainsFunc(risky, contains)):
		return "Tidak aman", colDanger
	case !system || slices.ContainsFunc(safePrefixes, prefix):
		return "Aman", colPrimary
	default:
		return "Hati-hati", colWarn
	}
}

type pkg struct {
	id, name                            string
	system, installed, enabled, selected bool
	icon                                []byte // PNG, boleh kosong
}

type action int

const (
	actDisable action = iota
	actEnable
	actUninstall
	actRestore
	actStop
)

func loadApps() ([]*pkg, error) {
	state, err := runADB("get-state")
	if err != nil {
		return nil, errors.New(state)
	}
	if strings.TrimSpace(state) != "device" {
		return nil, errors.New("HP belum siap")
	}
	dex := filepath.Join(appDir(), "icons.dex")
	if out, err := runADB("push", dex, "/data/local/tmp/debloater.dex"); err != nil {
		return nil, errors.New(out)
	}
	out, err := runADB("shell", "CLASSPATH=/data/local/tmp/debloater.dex app_process /system/bin Icons")
	if err != nil {
		return nil, errors.New(out)
	}
	var apps []*pkg
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimRight(line, " \t\r"), "\t")
		if len(f) < 6 || f[0] != "APP" {
			continue
		}
		p := &pkg{id: f[1], name: f[2], system: f[3] != "0", installed: f[4] != "0", enabled: f[5] != "0"}
		if len(f) > 6 {
			if b, err := base64.StdEncoding.DecodeString(f[6]); err == nil {
				p.icon = b
			}
		}
		apps = append(apps, p)
	}
	if len(apps) == 0 {
		return nil, fmt.Errorf("Gagal membaca aplikasi: %s", out)
	}
	sort.SliceStable(apps, func(i, j int) bool {
		return strings.ToLower(apps[i].name) < strings.ToLower(apps[j].name)
	})
	return apps, nil
}

func applyAction(a action, id string, root bool) string {
	var args []string
	switch a {
	case actDisable:
		args = []string{"shell", "pm", "disable-user", "--user", "0", id}
	case actEnable:
		args = []string{"shell", "pm", "enable", id}
	case actUninstall:
		args = []string{"shell", "pm", "uninstall", "-k", "--user", "0", id}
	case actRestore:
		args = []string{"shell", "cmd", "package", "install-existing", id}
	case actStop:
		args = []string{"shell", "am", "force-stop", id}
	}
	command := strings.Join(args[1:], " ")
	var result, tag string
	if root {
		// Dengan root, "pm disable" juga berhasil pada banyak package yang menolak disable-user.
		command = strings.ReplaceAll(command, "disable-user", "disable")
		result, _ = runADB("shell", "su -c '"+command+"'")
		tag = "[root] "
	} else {
		result, _ = runADB(args...)
	}
	line := fmt.Sprintf("%s%s: %s", tag, command, strings.TrimSpace(result))
	f, err := os.OpenFile(filepath.Join(appDir(), "riwayat.txt"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err == nil {
		defer f.Close()
		fmt.Fprintln(f, line)
	}
	return line
}
