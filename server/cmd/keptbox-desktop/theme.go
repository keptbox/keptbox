package main

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

// keptTheme is Fyne's own, in KeptBox's colours (web/src/app.css): neutral greys and the one accent,
// light or dark as the system is.
type keptTheme struct{}

func hex(c uint32) color.NRGBA {
	return color.NRGBA{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c), A: 0xff}
}

func (keptTheme) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	dark := v == theme.VariantDark
	pick := func(light, darkc uint32) color.Color {
		if dark {
			return hex(darkc)
		}
		return hex(light)
	}
	switch n {
	case theme.ColorNamePrimary, theme.ColorNameFocus, theme.ColorNameHyperlink:
		return pick(0x2f5bd0, 0x7ea3f5)
	case theme.ColorNameBackground:
		return pick(0xffffff, 0x121416)
	case theme.ColorNameForeground:
		return pick(0x181b1f, 0xe6e8eb)
	case theme.ColorNameSeparator:
		return pick(0xe3e5e8, 0x2a2e33)
	case theme.ColorNameInputBorder:
		return pick(0xcfd3d8, 0x3a3f45)
	case theme.ColorNameError:
		return pick(0xb93a32, 0xe5675e)
	case theme.ColorNameForegroundOnPrimary:
		return pick(0xffffff, 0x0b1430)
	case theme.ColorNameSelection:
		return pick(0xe6ecfa, 0x1b2747)
	}
	return theme.DefaultTheme().Color(n, v)
}

func (keptTheme) Font(s fyne.TextStyle) fyne.Resource     { return theme.DefaultTheme().Font(s) }
func (keptTheme) Icon(n fyne.ThemeIconName) fyne.Resource { return theme.DefaultTheme().Icon(n) }
func (keptTheme) Size(n fyne.ThemeSizeName) float32 {
	switch n {
	case theme.SizeNameInputRadius, theme.SizeNameSelectionRadius:
		return 8
	case theme.SizeNameText:
		return 14
	}
	return theme.DefaultTheme().Size(n)
}
