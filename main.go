package main

import (
	"fmt"
	"image/color"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

type appTheme struct{ fyne.Theme }

func (t appTheme) Color(n fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	switch n {
	case theme.ColorNameBackground:
		return colSurface
	case theme.ColorNamePrimary:
		return colPrimary
	case theme.ColorNameButton:
		return colTonal
	case theme.ColorNameOverlayBackground, theme.ColorNameMenuBackground:
		return colCard
	}
	return t.Theme.Color(n, theme.VariantLight)
}

var filters = []string{"Semua", "Pengguna", "Sistem", "Nonaktif", "Dicopot"}

type row struct {
	bg     *canvas.Rectangle
	check  *widget.Check
	icon   *canvas.Image
	name   *widget.Label
	id     *widget.Label
	state  *widget.Label
	rating *canvas.Text
	menu   *widget.Button
}

type ui struct {
	win     fyne.Window
	apps    []*pkg
	visible []*pkg
	query   string
	filter  string
	busy    bool
	rows    map[fyne.CanvasObject]*row

	list     *widget.List
	status   *widget.Label
	count    *widget.Label
	reload   *widget.Button
	root     *widget.Check
	activity *widget.Activity
	actions  []*widget.Button
}

func (u *ui) matches(p *pkg) bool {
	q := strings.ToLower(u.query)
	if !strings.Contains(strings.ToLower(p.name), q) && !strings.Contains(strings.ToLower(p.id), q) {
		return false
	}
	switch u.filter {
	case "Pengguna":
		return !p.system
	case "Sistem":
		return p.system
	case "Nonaktif":
		return p.installed && !p.enabled
	case "Dicopot":
		return !p.installed
	}
	return true
}

func (u *ui) refilter() {
	u.visible = u.visible[:0]
	for _, p := range u.apps {
		if u.matches(p) {
			u.visible = append(u.visible, p)
		}
	}
	u.list.Refresh()
}

func (u *ui) selected() []string {
	var ids []string
	for _, p := range u.apps {
		if p.selected {
			ids = append(ids, p.id)
		}
	}
	return ids
}

func setEnabled(w fyne.Disableable, on bool) {
	if on {
		w.Enable()
	} else {
		w.Disable()
	}
}

func (u *ui) updateControls() {
	n := len(u.selected())
	u.count.SetText(fmt.Sprintf("%d dipilih", n))
	for _, b := range u.actions {
		setEnabled(b, n > 0 && !u.busy)
	}
	setEnabled(u.reload, !u.busy)
	setEnabled(u.root, !u.busy)
	if u.busy {
		u.activity.Show()
		u.activity.Start()
	} else {
		u.activity.Stop()
		u.activity.Hide()
	}
}

// work menjalankan tindakan (boleh kosong) lalu memuat ulang daftar di latar belakang.
func (u *ui) work(a action, ids []string) {
	u.busy = true
	u.status.SetText("Memproses, tunggu sebentar...")
	u.updateControls()
	u.list.Refresh()
	root := u.root.Checked

	go func() {
		var log []string
		if len(ids) > 0 {
			allowed := true
			if root {
				out, err := runADB("shell", "su -c id")
				allowed = err == nil && strings.Contains(out, "uid=0")
			}
			if allowed {
				for _, id := range ids {
					log = append(log, applyAction(a, id, root))
				}
			} else {
				log = []string{"Akses root tidak tersedia. Pastikan HP sudah root dan izinkan Shell di aplikasi root."}
			}
		}
		apps, err := loadApps()
		if err != nil {
			log = append(log, err.Error())
		}
		fyne.Do(func() {
			if err == nil {
				u.apps = apps
			}
			u.busy = false
			text := strings.Join(log, "\n")
			if text == "" {
				text = "Siap."
			}
			u.status.SetText(text)
			u.updateControls()
			u.refilter()
		})
	}()
}

func (u *ui) confirm(a action, ids []string) {
	titles := map[action]string{
		actDisable: "Disable", actUninstall: "Uninstall", actEnable: "Re-enable",
		actRestore: "Install kembali", actStop: "Paksa berhenti",
	}
	names := widget.NewLabelWithStyle(strings.Join(ids, "\n"), fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
	scroll := container.NewVScroll(names)
	scroll.SetMinSize(fyne.NewSize(420, 200))
	head := widget.NewLabel(fmt.Sprintf("Tindakan: %s\nSalah pilih app sistem bisa membuat HP bermasalah. Lanjutkan untuk:", titles[a]))
	head.Wrapping = fyne.TextWrapWord
	dialog.ShowCustomConfirm("Konfirmasi", "Lanjutkan", "Batal",
		container.NewBorder(head, nil, nil, nil, scroll),
		func(ok bool) {
			if ok {
				u.work(a, ids)
			}
		}, u.win)
}

func (u *ui) newRow() fyne.CanvasObject {
	r := &row{
		bg:     canvas.NewRectangle(colCard),
		check:  widget.NewCheck("", nil),
		icon:   canvas.NewImageFromResource(theme.FileApplicationIcon()),
		name:   widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		id:     widget.NewLabel(""),
		state:  widget.NewLabel(""),
		rating: canvas.NewText("Tidak aman", colPrimary),
		menu:   widget.NewButton("Menu", nil),
	}
	r.bg.CornerRadius = 16
	r.icon.FillMode = canvas.ImageFillContain
	r.icon.SetMinSize(fyne.NewSize(40, 40))
	r.name.Truncation = fyne.TextTruncateEllipsis
	r.id.Truncation = fyne.TextTruncateEllipsis
	r.rating.TextStyle = fyne.TextStyle{Bold: true}

	left := container.NewHBox(container.NewCenter(r.check), container.NewCenter(r.icon))
	right := container.NewHBox(r.state, container.NewCenter(r.rating), container.NewCenter(r.menu))
	content := container.NewBorder(nil, nil, left, right, container.NewVBox(r.name, r.id))
	obj := container.NewStack(r.bg, container.NewPadded(content))
	u.rows[obj] = r
	return obj
}

func (u *ui) updateRow(i widget.ListItemID, obj fyne.CanvasObject) {
	if i >= len(u.visible) {
		return
	}
	p, r := u.visible[i], u.rows[obj]
	crit := isCritical(p.id)

	paint := func() {
		if p.selected {
			r.bg.FillColor = colTonal
		} else {
			r.bg.FillColor = colCard
		}
		r.bg.Refresh()
	}
	paint()

	// lepas callback lama dulu karena baris dipakai ulang
	r.check.OnChanged = nil
	r.check.SetChecked(p.selected)
	r.check.OnChanged = func(on bool) {
		p.selected = on
		paint()
		u.updateControls()
	}
	setEnabled(r.check, !crit)

	r.icon.Resource = theme.FileApplicationIcon()
	if len(p.icon) > 0 {
		r.icon.Resource = fyne.NewStaticResource(p.id+".png", p.icon)
	}
	r.icon.Refresh()

	r.name.SetText(p.name)
	r.id.SetText(p.id)

	switch {
	case !p.installed:
		r.state.SetText("Dicopot")
	case !p.enabled:
		r.state.SetText("Nonaktif")
	case p.system:
		r.state.SetText("Sistem")
	default:
		r.state.SetText("Pengguna")
	}

	r.rating.Text, r.rating.Color = rating(p.id, p.system)
	r.rating.Refresh()

	if crit {
		r.menu.Hide()
		return
	}
	r.menu.Show()
	setEnabled(r.menu, !u.busy)
	r.menu.OnTapped = func() {
		item := func(label string, a action) *fyne.MenuItem {
			return fyne.NewMenuItem(label, func() { u.confirm(a, []string{p.id}) })
		}
		menu := fyne.NewMenu("",
			item("Disable", actDisable), item("Uninstall", actUninstall),
			item("Re-enable", actEnable), item("Install kembali", actRestore))
		pos := fyne.CurrentApp().Driver().AbsolutePositionForObject(r.menu)
		widget.ShowPopUpMenuAtPosition(menu, u.win.Canvas(), pos.AddXY(0, r.menu.Size().Height))
	}
}

func (u *ui) build() fyne.CanvasObject {
	u.list = widget.NewList(func() int { return len(u.visible) }, u.newRow, u.updateRow)
	u.list.OnSelected = func(i widget.ListItemID) { u.list.Unselect(i) }

	u.reload = widget.NewButton("Muat ulang", func() { u.work(actDisable, nil) })
	u.root = widget.NewCheck("Mode root", nil)
	u.activity = widget.NewActivity()

	search := widget.NewEntry()
	search.SetPlaceHolder("Cari nama atau package")
	search.OnChanged = func(s string) {
		u.query = s
		u.refilter()
	}

	tabs := widget.NewRadioGroup(filters, nil)
	tabs.Horizontal = true
	tabs.Required = true
	tabs.Selected = u.filter
	tabs.OnChanged = func(s string) {
		u.filter = s
		u.refilter()
	}

	title := widget.NewLabelWithStyle("Android Debloater", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	top := container.NewVBox(container.NewHBox(title, u.reload, u.root, u.activity), search, tabs)

	u.count = widget.NewLabel("")
	bar := container.NewHBox(u.count)
	for _, b := range []struct {
		a     action
		label string
	}{
		{actDisable, "Nonaktifkan"}, {actUninstall, "Copot"}, {actEnable, "Aktifkan"},
		{actRestore, "Pulihkan"}, {actStop, "Paksa berhenti"},
	} {
		btn := widget.NewButton(b.label, func() { u.confirm(b.a, u.selected()) })
		u.actions = append(u.actions, btn)
		bar.Add(btn)
	}

	u.status = widget.NewLabel("")
	u.status.Wrapping = fyne.TextWrapWord
	statusScroll := container.NewVScroll(u.status)
	statusScroll.SetMinSize(fyne.NewSize(0, 60))

	return container.NewBorder(top, container.NewVBox(bar, statusScroll), nil, nil, u.list)
}

func main() {
	setupADB()
	a := app.New()
	a.Settings().SetTheme(appTheme{theme.DefaultTheme()})

	u := &ui{win: a.NewWindow("Android Debloater"), filter: filters[0], rows: map[fyne.CanvasObject]*row{}}
	u.win.SetContent(u.build())
	u.win.Resize(fyne.NewSize(820, 680))
	a.Lifecycle().SetOnStarted(func() { u.work(actDisable, nil) })
	u.win.ShowAndRun()
}
