package main

import (
	"testing"

	"fyne.io/systray"
)

func TestTrayRowWritesOnlyChanges(t *testing.T) {
	it := new(systray.MenuItem)
	title := func(r *rowState) *string { return &r.title }
	if !rowChange(it, bitTitle, title, "Rig") {
		t.Fatal("the first write was dropped")
	}
	if rowChange(it, bitTitle, title, "Rig") {
		t.Fatal("an unchanged title was written again; each write closes an open submenu")
	}
	if !rowChange(it, bitTitle, title, "Rig 2") {
		t.Fatal("a changed title was dropped")
	}
	on := func(r *rowState) *bool { return &r.checked }
	if !rowChange(it, bitChecked, on, false) {
		t.Fatal("the first check write was dropped although false is the zero value")
	}
}
