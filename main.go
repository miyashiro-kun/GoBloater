package main

import (
	"bytes"
	"fmt"
	"image/png"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
)

var filters = []string{"Semua", "Pengguna", "Sistem", "Aktif", "Nonaktif", "Dicopot"}

var actionNames = map[action]string{
	actDisable: "Nonaktifkan", actUninstall: "Copot", actEnable: "Aktifkan",
	actRestore: "Pulihkan", actStop: "Paksa berhenti",
}

// statusOf menentukan tanda status sebuah aplikasi.
func statusOf(p *pkg) string {
	switch {
	case !p.Installed:
		return "✖ DICOPOT"
	case !p.Enabled:
		return "⛔ NONAKTIF"
	}
	return "✔ Aktif"
}

type model struct {
	walk.TableModelBase
	rows     []*pkg
	onChange func()
}

func (m *model) RowCount() int { return len(m.rows) }

func (m *model) Value(row, col int) interface{} {
	p := m.rows[row]
	switch col {
	case 0:
		return p.Name
	case 1:
		return statusOf(p)
	case 2:
		if p.System {
			return "Sistem"
		}
		return "Pengguna"
	case 3:
		return p.Rating
	}
	return p.ID
}

func (m *model) Checked(row int) bool { return m.rows[row].Checked }

func (m *model) SetChecked(row int, checked bool) error {
	p := m.rows[row]
	p.Checked = checked && !p.Critical // aplikasi penting tidak bisa dipilih
	m.onChange()
	return nil
}

type ui struct {
	win     *walk.MainWindow
	table   *walk.TableView
	search  *walk.LineEdit
	filter  *walk.ComboBox
	root    *walk.CheckBox
	reload  *walk.PushButton
	buttons [5]*walk.PushButton
	count   *walk.Label
	summary *walk.Label
	log     *walk.TextEdit

	apps  []*pkg
	model *model
	icons map[string]*walk.Bitmap
	busy  bool
}

func (u *ui) matches(p *pkg) bool {
	q := strings.ToLower(u.search.Text())
	if !strings.Contains(strings.ToLower(p.Name), q) && !strings.Contains(strings.ToLower(p.ID), q) {
		return false
	}
	switch u.filter.Text() {
	case "Pengguna":
		return !p.System
	case "Sistem":
		return p.System
	case "Aktif":
		return p.Installed && p.Enabled
	case "Nonaktif":
		return p.Installed && !p.Enabled
	case "Dicopot":
		return !p.Installed
	}
	return true
}

func (u *ui) refilter() {
	u.model.rows = u.model.rows[:0]
	for _, p := range u.apps {
		if u.matches(p) {
			u.model.rows = append(u.model.rows, p)
		}
	}
	u.model.PublishRowsReset()
	u.update()
}

func (u *ui) checked() []string {
	var ids []string
	for _, p := range u.apps {
		if p.Checked {
			ids = append(ids, p.ID)
		}
	}
	return ids
}

// update menyegarkan jumlah dan status tombol.
func (u *ui) update() {
	var active, disabled, removed int
	for _, p := range u.apps {
		switch {
		case !p.Installed:
			removed++
		case !p.Enabled:
			disabled++
		default:
			active++
		}
	}
	u.summary.SetText(fmt.Sprintf("Aktif: %d   |   Nonaktif: %d   |   Dicopot: %d", active, disabled, removed))
	n := len(u.checked())
	u.count.SetText(fmt.Sprintf("%d dipilih", n))
	for _, b := range u.buttons {
		b.SetEnabled(n > 0 && !u.busy)
	}
	u.reload.SetEnabled(!u.busy)
	u.root.SetEnabled(!u.busy)
}

// addLog menambahkan baris ke kotak log dan ke riwayat.txt.
func (u *ui) addLog(text string) {
	writeHistory(text)
	text = fmt.Sprintf("[%s] %s\n", time.Now().Format("15:04:05"), strings.ReplaceAll(text, "\r", ""))
	u.log.AppendText(strings.ReplaceAll(text, "\n", "\r\n"))
}

// work menjalankan tindakan (boleh kosong) lalu memuat ulang daftar di latar belakang.
func (u *ui) work(a action, ids []string) {
	u.busy = true
	u.update()
	root := u.root.Checked()
	names := map[string]string{}
	for _, p := range u.apps {
		names[p.ID] = p.Name
	}
	if len(ids) > 0 {
		u.addLog(fmt.Sprintf("Memproses %s untuk %d aplikasi...", actionNames[a], len(ids)))
	} else {
		u.addLog("Memuat daftar aplikasi dari HP...")
	}

	go func() {
		var results []result
		rootOK := true
		var rootOut string
		if len(ids) > 0 && root {
			out, err := runADB("shell", "su -c id")
			rootOK, rootOut = err == nil && strings.Contains(out, "uid=0"), out
		}
		for _, id := range ids {
			r := result{id: id}
			switch {
			case !validID.MatchString(id) || isCritical(id):
				r.reason = "Ditolak aplikasi ini demi keamanan HP."
			case !rootOK:
				r.output = rootOut
				r.reason = "Akses root tidak tersedia. Pastikan HP sudah root dan izinkan Shell, atau matikan Mode root."
			default:
				out, err := applyAction(a, id, root)
				r.output, r.ok = out, succeeded(a, out, err)
			}
			results = append(results, r)
		}
		apps, loadErr := loadApps()

		u.win.Synchronize(func() {
			u.busy = false
			if loadErr == nil {
				u.apps = apps
			}
			var ok int
			for _, r := range results {
				if loadErr == nil && r.reason == "" {
					verify(a, &r, apps)
				}
				if r.ok {
					ok++
				}
				name := names[r.id]
				if name == "" {
					name = r.id
				}
				u.addLog(r.format(a, name))
			}
			if len(results) > 0 {
				u.addLog(fmt.Sprintf("Selesai: %d berhasil, %d gagal.", ok, len(results)-ok))
			}
			if loadErr != nil {
				u.addLog(fmt.Sprintf("✖ GAGAL memuat daftar aplikasi\n    Alasan: %s\n    Pesan: %s",
					explain(loadErr.Error()), strings.TrimSpace(loadErr.Error())))
				if len(results) > 0 {
					u.addLog("Status di daftar belum diperbarui, jadi hasil di atas belum diverifikasi.")
				}
			} else if len(results) == 0 {
				u.addLog(fmt.Sprintf("✔ BERHASIL memuat %d aplikasi.", len(apps)))
			}
			u.refilter()
		})
	}()
}

func (u *ui) confirm(a action, ids []string) {
	if u.busy || len(ids) == 0 {
		return
	}
	list := ids
	more := ""
	if len(list) > 20 {
		list = list[:20]
		more = fmt.Sprintf("\n... dan %d lainnya", len(ids)-20)
	}
	msg := fmt.Sprintf("Tindakan: %s (%d aplikasi)\nSalah pilih app sistem bisa membuat HP bermasalah. Lanjutkan untuk:\n\n%s%s",
		actionNames[a], len(ids), strings.Join(list, "\n"), more)
	if walk.MsgBox(u.win, "Konfirmasi", msg, walk.MsgBoxYesNo|walk.MsgBoxIconWarning|walk.MsgBoxDefButton2) == walk.DlgCmdYes {
		u.work(a, slices.Clone(ids))
	}
}

// current menjalankan tindakan pada baris yang diklik kanan.
func (u *ui) current(a action) {
	i := u.table.CurrentIndex()
	if i < 0 || i >= len(u.model.rows) || u.model.rows[i].Critical {
		return
	}
	u.confirm(a, []string{u.model.rows[i].ID})
}

func (u *ui) icon(p *pkg) *walk.Bitmap {
	if b, ok := u.icons[p.ID]; ok {
		return b
	}
	var bmp *walk.Bitmap
	if img, err := png.Decode(bytes.NewReader(p.Icon)); err == nil {
		bmp, _ = walk.NewBitmapFromImageForDPI(img, 96)
	}
	u.icons[p.ID] = bmp
	return bmp
}

func (u *ui) style(s *walk.CellStyle) {
	i := s.Row()
	if i < 0 || i >= len(u.model.rows) {
		return
	}
	p := u.model.rows[i]

	// warna baris: merah muda = dicopot, kuning = nonaktif
	switch {
	case !p.Installed:
		s.BackgroundColor = walk.RGB(255, 218, 214)
	case !p.Enabled:
		s.BackgroundColor = walk.RGB(255, 236, 179)
	}

	switch s.Col() {
	case 0:
		if b := u.icon(p); b != nil {
			s.Image = b
		}
	case 3:
		switch p.Rating {
		case "Tidak aman":
			s.TextColor = walk.RGB(186, 26, 26)
		case "Aman":
			s.TextColor = walk.RGB(0, 106, 96)
		default:
			s.TextColor = walk.RGB(150, 90, 0)
		}
	}
}

func (u *ui) button(i int, a action) Widget {
	return PushButton{
		AssignTo:  &u.buttons[i],
		Text:      actionNames[a],
		OnClicked: func() { u.confirm(a, u.checked()) },
	}
}

func (u *ui) menu(a action) MenuItem {
	return Action{Text: actionNames[a], OnTriggered: func() { u.current(a) }}
}

func (u *ui) create() error {
	ready := false
	onFilter := func() {
		if ready {
			u.refilter()
		}
	}
	err := MainWindow{
		AssignTo: &u.win,
		Title:    "Android Debloater",
		MinSize:  Size{Width: 700, Height: 450},
		Size:     Size{Width: 940, Height: 680},
		Layout:   VBox{},
		Children: []Widget{
			Composite{
				Layout: HBox{MarginsZero: true},
				Children: []Widget{
					PushButton{AssignTo: &u.reload, Text: "Muat ulang", OnClicked: func() { u.work(actDisable, nil) }},
					CheckBox{AssignTo: &u.root, Text: "Mode root"},
					HSpacer{},
					Label{AssignTo: &u.summary},
				},
			},
			Composite{
				Layout: HBox{MarginsZero: true},
				Children: []Widget{
					Label{Text: "Cari:"},
					LineEdit{AssignTo: &u.search, OnTextChanged: onFilter},
					Label{Text: "Tampilkan:"},
					ComboBox{AssignTo: &u.filter, Model: filters, CurrentIndex: 0, OnCurrentIndexChanged: onFilter},
				},
			},
			TableView{
				AssignTo:   &u.table,
				Model:      u.model,
				CheckBoxes: true,
				Columns: []TableViewColumn{
					{Title: "Aplikasi", Width: 230},
					{Title: "Status", Width: 110},
					{Title: "Jenis", Width: 80},
					{Title: "Keamanan", Width: 90},
					{Title: "Package", Width: 360},
				},
				StyleCell: u.style,
				ContextMenuItems: []MenuItem{
					u.menu(actDisable), u.menu(actUninstall), u.menu(actEnable),
					u.menu(actRestore), u.menu(actStop),
				},
			},
			Composite{
				Layout: HBox{MarginsZero: true},
				Children: []Widget{
					Label{AssignTo: &u.count},
					HSpacer{},
					u.button(0, actDisable), u.button(1, actUninstall), u.button(2, actEnable),
					u.button(3, actRestore), u.button(4, actStop),
				},
			},
			Composite{
				Layout: HBox{MarginsZero: true},
				Children: []Widget{
					Label{Text: "Log:"},
					HSpacer{},
					PushButton{Text: "Buka riwayat", OnClicked: func() {
						if err := exec.Command("notepad", historyPath()).Start(); err != nil {
							u.addLog("✖ GAGAL membuka riwayat: " + err.Error())
						}
					}},
				},
			},
			TextEdit{AssignTo: &u.log, ReadOnly: true, VScroll: true, MaxLength: 1 << 24, MinSize: Size{Height: 160}, MaxSize: Size{Height: 160}},
		},
	}.Create()
	ready = err == nil
	return err
}

func main() {
	setupADB()
	u := &ui{model: &model{}, icons: map[string]*walk.Bitmap{}}
	u.model.onChange = func() { u.update() }
	if err := u.create(); err != nil {
		walk.MsgBox(nil, "Android Debloater", err.Error(), walk.MsgBoxIconError)
		return
	}
	u.work(actDisable, nil)
	u.win.Run()
}
