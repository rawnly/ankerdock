package main

import (
	"github.com/egoist/mygo/plugins/sfsymbols"
	"github.com/egoist/mygo/ui"
)

func svgIcon(shapes string) *ui.SVG {
	return ui.MustParseSVG([]byte(
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round">` + shapes + `</svg>`,
	))
}

// SVG fallbacks for the SF Symbols, for other systems and headless tests.
var (
	svgRefresh = svgIcon(`<path d="M13 8a5 5 0 1 1-1.46-3.54"/><path d="M13 2.5v2.8h-2.8"/>`)
	svgDisplay = svgIcon(`<rect x="2" y="3" width="12" height="8" rx="1.2"/><path d="M6 13.5h4M8 11v2.5"/>`)
	svgPort    = svgIcon(`<rect x="4" y="2.5" width="8" height="6" rx="1"/><path d="M6 8.5v3a2 2 0 0 0 4 0v-3M8 13.5V15"/>`)
	svgNetwork = svgIcon(`<rect x="3" y="3" width="10" height="7" rx="1"/><path d="M6 10v2.5h4V10M6 5.5v1.5M8 5.5v1.5M10 5.5v1.5"/>`)
	svgCard    = svgIcon(`<path d="M4 2.5h6l2.5 2.5v8.5H4z"/><path d="M6.5 2.5v2.5M8.5 2.5v2.5"/>`)
	svgPhoto   = svgIcon(`<rect x="2" y="3" width="12" height="10" rx="1.5"/><circle cx="5.5" cy="6.5" r="1.2"/><path d="m2.5 12 3.5-3.5 2.5 2.5 2-2 3 3"/>`)
	svgTrash   = svgIcon(`<path d="M3 4.5h10M6.5 4.5V3h3v1.5M4.5 4.5l.6 8.5h5.8l.6-8.5"/>`)
	svgGear    = svgIcon(`<circle cx="8" cy="8" r="2.2"/><path d="M8 2v1.5M8 12.5V14M2 8h1.5M12.5 8H14M3.76 3.76l1.06 1.06M11.18 11.18l1.06 1.06M12.24 3.76l-1.06 1.06M4.82 11.18l-1.06 1.06"/>`)
	svgPlus    = svgIcon(`<path d="M8 3v10M3 8h10"/>`)
	svgClose   = svgIcon(`<path d="m4 4 8 8M12 4l-8 8"/>`)
	svgTimer   = svgIcon(`<circle cx="8" cy="9" r="5"/><path d="M8 9V6.5M6.5 2h3"/>`)
	svgPower   = svgIcon(`<path d="M8 2.5v5"/><path d="M4.6 4.6a5 5 0 1 0 6.8 0"/>`)
)

// sym renders a macOS SF Symbol, or its SVG fallback elsewhere.
func sym(c *ui.Context, name string, size float32, col ui.Color, fallback *ui.SVG) sfsymbols.SymbolElement {
	return sfsymbols.Symbol(c, name).Size(size).Color(col).Fallback(fallback)
}
