package main

import (
	_ "embed"
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

// The phone app's font (SIL Open Font License, fonts/InstrumentSans-LICENSE.txt). What it has no letters
// for, Fyne draws with its own or the system's.
//
//go:embed fonts/InstrumentSans-Regular.ttf
var regularTTF []byte

//go:embed fonts/InstrumentSans-SemiBold.ttf
var semiboldTTF []byte

var (
	regular  = fyne.NewStaticResource("InstrumentSans-Regular.ttf", regularTTF)
	semibold = fyne.NewStaticResource("InstrumentSans-SemiBold.ttf", semiboldTTF)
)

// The colours beside Fyne's own names, after the web app's tokens (web/src/app.css).
const (
	cShell      fyne.ThemeColorName = "kept-shell" // round the page: the side menu
	cPage       fyne.ThemeColorName = "kept-page"
	cCard       fyne.ThemeColorName = "kept-card"
	cHover      fyne.ThemeColorName = "kept-hover"
	cLine       fyne.ThemeColorName = "kept-line"
	cStrong     fyne.ThemeColorName = "kept-line-strong"
	cText       fyne.ThemeColorName = theme.ColorNameForeground
	cMuted      fyne.ThemeColorName = "kept-muted"
	cFaint      fyne.ThemeColorName = "kept-faint"
	cAccent     fyne.ThemeColorName = theme.ColorNamePrimary
	cAccentOver fyne.ThemeColorName = "kept-accent-hover"
	cAccentSoft fyne.ThemeColorName = "kept-accent-soft"
	cOnAccent   fyne.ThemeColorName = theme.ColorNameForegroundOnPrimary
	cGood       fyne.ThemeColorName = theme.ColorNameSuccess
	cGoodSoft   fyne.ThemeColorName = "kept-good-soft"
	cWarn       fyne.ThemeColorName = theme.ColorNameWarning
	cWarnSoft   fyne.ThemeColorName = "kept-warn-soft"
	cBad        fyne.ThemeColorName = theme.ColorNameError
	cBadSoft    fyne.ThemeColorName = "kept-bad-soft"
	cClear      fyne.ThemeColorName = "kept-clear"
)

// colours are each name's, light and dark.
var colours = map[fyne.ThemeColorName][2]uint32{
	cShell:      {0xf6f7f8, 0x1e1f20},
	cPage:       {0xffffff, 0x131314},
	cCard:       {0xffffff, 0x1b1c1e},
	cHover:      {0xeef0f2, 0x2a2b2e},
	cLine:       {0xe3e5e8, 0x2f3134},
	cStrong:     {0xcfd3d8, 0x4a4d52},
	cText:       {0x181b1f, 0xf1f3f4},
	cMuted:      {0x5c636c, 0xc4c7c5},
	cFaint:      {0x878e97, 0x9aa0a6},
	cAccent:     {0x007aff, 0x0a84ff},
	cAccentOver: {0x0068d9, 0x47a3ff},
	cAccentSoft: {0xe6f2ff, 0x103356},
	cOnAccent:   {0xffffff, 0xffffff},
	cGood:       {0x2e7d4f, 0x6fc08d},
	cGoodSoft:   {0xe5f4eb, 0x1c3527},
	cWarn:       {0xa86a12, 0xe0b050},
	cWarnSoft:   {0xfbf1df, 0x3a2f17},
	cBad:        {0xb93a32, 0xe5675e},
	cBadSoft:    {0xfceceb, 0x3d1f1d},

	theme.ColorNameBackground:        {0xffffff, 0x131314},
	theme.ColorNameOverlayBackground: {0xffffff, 0x232427},
	theme.ColorNameMenuBackground:    {0xffffff, 0x232427},
	theme.ColorNameInputBackground:   {0xf6f7f8, 0x232427},
	theme.ColorNameButton:            {0xeef0f2, 0x2a2b2e},
	theme.ColorNameDisabledButton:    {0xf6f7f8, 0x232427},
	theme.ColorNameDisabled:          {0x878e97, 0x9aa0a6},
	theme.ColorNamePlaceHolder:       {0x878e97, 0x9aa0a6},
	theme.ColorNameHyperlink:         {0x007aff, 0x0a84ff},
	theme.ColorNameSeparator:         {0xe3e5e8, 0x2f3134},
	theme.ColorNameInputBorder:       {0xcfd3d8, 0x4a4d52},
	theme.ColorNameSelection:         {0xe6f2ff, 0x103356},
}

// keptTheme is Fyne's own in KeptBox's colours and font, light or dark as the system is, or as the person
// chose: "light", "dark" or "" for the system's.
type keptTheme struct{ look string }

func hex(c uint32) color.NRGBA {
	return color.NRGBA{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c), A: 0xff}
}

func (k keptTheme) variant(v fyne.ThemeVariant) fyne.ThemeVariant {
	switch k.look {
	case "light":
		return theme.VariantLight
	case "dark":
		return theme.VariantDark
	}
	return v
}

func (k keptTheme) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	v = k.variant(v)
	at := 0
	if v == theme.VariantDark {
		at = 1
	}
	if c, ok := colours[n]; ok {
		return hex(c[at])
	}
	over := func(light, dark uint8) color.Color { // a veil: the text's colour, thin
		if at == 1 {
			return color.NRGBA{0xff, 0xff, 0xff, dark}
		}
		return color.NRGBA{0, 0, 0, light}
	}
	switch n {
	case cClear:
		return color.Transparent
	case theme.ColorNameFocus:
		c := hex(colours[cAccent][at])
		c.A = 0x66
		return c
	case theme.ColorNameHover:
		return over(0x0d, 0x14)
	case theme.ColorNamePressed:
		return over(0x1a, 0x26)
	case theme.ColorNameScrollBar:
		return over(0x55, 0x55)
	case theme.ColorNameScrollBarBackground:
		return color.Transparent
	case theme.ColorNameShadow:
		return over(0x22, 0)
	}
	return theme.DefaultTheme().Color(n, v)
}

func (keptTheme) Font(s fyne.TextStyle) fyne.Resource {
	switch {
	case s.Monospace || s.Symbol || s.Italic:
		return theme.DefaultTheme().Font(s)
	case s.Bold:
		return semibold
	}
	return regular
}

func (keptTheme) Icon(n fyne.ThemeIconName) fyne.Resource { return theme.DefaultTheme().Icon(n) }

func (keptTheme) Size(n fyne.ThemeSizeName) float32 {
	switch n {
	case theme.SizeNameInputRadius, theme.SizeNameSelectionRadius, theme.SizeNameButtonRadius:
		return 8
	case theme.SizeNameMenuRadius, theme.SizeNamePopupRadius:
		return 10
	case theme.SizeNameDialogRadius, theme.SizeNameCardRadius:
		return 14
	case theme.SizeNameText:
		return 14
	case theme.SizeNameScrollBar:
		return 10
	case theme.SizeNameScrollBarSmall:
		return 4
	}
	return theme.DefaultTheme().Size(n)
}
