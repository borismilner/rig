package main

// Tray rows change only when their value does (plan/11, Boris 2026-12-03:
// "when I click settings in the systray icon it expands and collapses right
// away"). fyne.io/systray emits LayoutUpdated for every SetTitle, Check,
// Show and the rest, changed or not, and the shell closes an open submenu
// on each one. The polls re-set the same values several times a second, so
// these helpers drop a write that would not change the row.

import (
	"sync"
	"time"

	"fyne.io/systray"
)

type rowState struct {
	title, tooltip         string
	checked, shown, active bool
	set                    uint8 // which of the fields above have been written
}

const (
	bitTitle uint8 = 1 << iota
	bitTooltip
	bitChecked
	bitShown
	bitActive
)

var (
	rowsMu sync.Mutex
	rows   = map[*systray.MenuItem]*rowState{}
)

// rowChange records v for one field and reports whether it differs from
// what the row last showed.
func rowChange[T comparable](it *systray.MenuItem, bit uint8, field func(*rowState) *T, v T) bool {
	rowsMu.Lock()
	defer rowsMu.Unlock()
	st := rows[it]
	if st == nil {
		st = &rowState{}
		rows[it] = st
	}
	p := field(st)
	if st.set&bit != 0 && *p == v {
		return false
	}
	*p, st.set = v, st.set|bit
	return true
}

func rowTitle(it *systray.MenuItem, s string) {
	if rowChange(it, bitTitle, func(r *rowState) *string { return &r.title }, s) {
		it.SetTitle(s)
	}
}

func rowTooltip(it *systray.MenuItem, s string) {
	if rowChange(it, bitTooltip, func(r *rowState) *string { return &r.tooltip }, s) {
		it.SetTooltip(s)
	}
}

func rowChecked(it *systray.MenuItem, on bool) {
	if rowChange(it, bitChecked, func(r *rowState) *bool { return &r.checked }, on) {
		if on {
			it.Check()
		} else {
			it.Uncheck()
		}
	}
}

func rowShown(it *systray.MenuItem, on bool) {
	if rowChange(it, bitShown, func(r *rowState) *bool { return &r.shown }, on) {
		if on {
			it.Show()
		} else {
			it.Hide()
		}
	}
}

func rowEnabled(it *systray.MenuItem, on bool) {
	if rowChange(it, bitActive, func(r *rowState) *bool { return &r.active }, on) {
		if on {
			it.Enable()
		} else {
			it.Disable()
		}
	}
}

// builtLabel is when this binary was built, local and 24-hour, for a version
// row (plan/11, Boris 2026-12-03: "versions should at least show when they
// were last built"). Empty for an unstamped build.
func builtLabel(stamp string) string {
	t, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		return ""
	}
	return ", built " + t.Local().Format("02/01 15:04")
}
