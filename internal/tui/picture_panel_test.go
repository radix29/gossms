package tui

import (
	"bytes"
	"encoding/hex"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gotuipic"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/dialogs"
	"github.com/radix29/tuikit/tuikittest"
)

// testPicture is a 120x80 gradient: wider than tall, so fit and zoom
// geometry differ on the two axes.
func testPicture() image.Image {
	im := image.NewNRGBA(image.Rect(0, 0, 120, 80))
	for y := range 80 {
		for x := range 120 {
			im.SetNRGBA(x, y, color.NRGBA{uint8(x * 2), uint8(y * 3), 128, 255})
		}
	}
	return im
}

// cellHex spells bytes as the grid shows a binary cell (query.appendValue).
func cellHex(b []byte) string { return "0x" + strings.ToUpper(hex.EncodeToString(b)) }

func encodePicture(t *testing.T, format string) []byte {
	t.Helper()
	var buf bytes.Buffer
	var err error
	switch format {
	case "png":
		err = png.Encode(&buf, testPicture())
	case "jpeg":
		err = jpeg.Encode(&buf, testPicture(), nil)
	case "gif":
		err = gif.Encode(&buf, testPicture(), nil)
	case "bmp":
		err = bmp.Encode(&buf, testPicture())
	case "tiff":
		err = tiff.Encode(&buf, testPicture(), nil)
	default:
		t.Fatalf("no encoder for %s", format)
	}
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// Every format the panel claims must both sniff and decode: a sniff without a
// registered decoder opens a panel that can only say it failed.
func TestEverySniffedFormatDecodes(t *testing.T) {
	for _, format := range []string{"png", "jpeg", "gif", "bmp", "tiff"} {
		value := cellHex(encodePicture(t, format))
		got, ok := sniffPictureHex(value)
		if !ok || got != format {
			t.Errorf("%s: sniffed %q, %v", format, got, ok)
			continue
		}
		pic, err := decodePicture(value)
		if err != nil {
			t.Errorf("%s: decode: %v", format, err)
			continue
		}
		if pic.format != format || pic.flat.Bounds().Dx() != 120 || pic.flat.Bounds().Dy() != 80 {
			t.Errorf("%s: decoded %q %v", format, pic.format, pic.flat.Bounds())
		}
	}
	// WebP has no encoder in x/image; its magic is checked alone.
	webp := []byte("RIFF\x10\x00\x00\x00WEBPVP8 ")
	if got, ok := sniffPicture(webp); !ok || got != "webp" {
		t.Errorf("webp header sniffed %q, %v", got, ok)
	}
}

func TestSniffPictureHexRefusesNonPictures(t *testing.T) {
	for _, v := range []string{
		"",
		"0x",
		"0x00010203",
		"0x424D",                     // "BM" and nothing to back it up
		"0x424D0102030405060708090A", // "BM" with a non-zero reserved field
		"89504E470D0A1A0A",           // a PNG's digits without the 0x
		"0x89504E47ZZ",               // not hex
		"[dbo]",
	} {
		if format, ok := sniffPictureHex(v); ok {
			t.Errorf("sniffPictureHex(%q) = %q, want no picture", v, format)
		}
	}
}

// The column type decides whether a cell is sniffed at all: a picture's hex in
// an nvarchar is text, and an untyped set still sees XML.
func TestClassifyCellKindPictures(t *testing.T) {
	pngHex := cellHex(encodePicture(t, "png"))
	for _, tc := range []struct {
		sqlType, value string
		want           cellValueKind
	}{
		{"varbinary(max)", pngHex, cellPicture},
		{"image", pngHex, cellPicture},
		{"binary(16)", "0x00112233", cellPlain},
		{"", pngHex, cellPicture},
		{"nvarchar(max)", pngHex, cellPlain},
		{"", "<a/>", cellXML},
		{"varbinary(10)", "0x3C612F3E", cellPlain}, // "<a/>" as bytes is still bytes
	} {
		if got := classifyCellKind(tc.sqlType, tc.value); got != tc.want {
			t.Errorf("classifyCellKind(%q, %.20q) = %v, want %v", tc.sqlType, tc.value, got, tc.want)
		}
	}
}

func TestDecodePictureReportsGarbage(t *testing.T) {
	if _, err := decodePicture("0x89504E470D0A1A0A0000"); err == nil {
		t.Error("a truncated PNG decoded")
	}
	if _, err := decodePicture("0x89504E47G"); err == nil {
		t.Error("odd, non-hex digits decoded")
	}
}

// readyPicturePanel is a panel with a decoded picture, laid out at w x h.
func readyPicturePanel(t *testing.T, a *App, w, h int) *PicturePanel {
	t.Helper()
	pic, err := decodePicture(cellHex(encodePicture(t, "png")))
	if err != nil {
		t.Fatal(err)
	}
	pp := newPicturePanelShell(a, "Data.png")
	pp.setDecoded(pic, nil)
	pp.SetBounds(0, 0, w, h)
	return pp
}

// The toolbar and the view are regions (ReportRegions): a held press on a tool
// runs it once, a pan drag keeps panning over the toolbar, and the wheel
// scrolls the picture over the toolbar too.
func TestPicturePanelMouseFollowsItsRegions(t *testing.T) {
	pp := readyPicturePanel(t, newTestApp(), 30, 12)
	mouse := func(x, y int, b tcell.ButtonMask) bool { return pp.HandleMouse(tcell.NewEventMouse(x, y, b, 0)) }
	zooms := 0
	pp.tools.Cells[picToolZoomIn].Action = func() { zooms++; pp.zoomActual() }
	tool := pp.tools.Cells[picToolZoomIn].Rect
	if tool.IsZero() || tool.Y != pp.toolRect.Y {
		t.Fatalf("zoom tool at %+v, toolbar %+v", tool, pp.toolRect)
	}
	mouse(tool.X, tool.Y, tcell.Button1)
	mouse(tool.X, tool.Y, tcell.Button1)
	mouse(tool.X, tool.Y, tcell.ButtonNone)
	if zooms != 1 || !pp.zoomed() {
		t.Fatalf("a held tool press ran %d times", zooms)
	}
	pp.render()
	pp.scrollBy(-1000, -1000)
	v := pp.viewRect
	mouse(v.X+10, v.Y+6, tcell.Button1)
	mouse(v.X+7, v.Y+4, tcell.Button1)
	if pp.vp.X != 3 || pp.vp.Y != 2 {
		t.Fatalf("pan drag scrolled to %d,%d, want 3,2", pp.vp.X, pp.vp.Y)
	}
	mouse(tool.X, tool.Y, tcell.Button1)
	mouse(tool.X, tool.Y, tcell.ButtonNone)
	if zooms != 1 || pp.vp.Y <= 2 {
		t.Fatalf("a pan dragged onto the toolbar pressed a tool (%d) or stopped (%d)", zooms, pp.vp.Y)
	}
	y := pp.vp.Y
	if !mouse(tool.X, tool.Y, tcell.WheelUp) || pp.vp.Y >= y {
		t.Fatalf("the wheel over the toolbar left the picture at row %d", pp.vp.Y)
	}
	if !mouse(2, 0, tcell.Button1) {
		t.Fatal("a title-row press escaped the panel")
	}
	mouse(2, 0, tcell.ButtonNone)
}

// The picture's facts sit right-aligned in the room the tool cells leave, and
// a toolbar too narrow for them drops them whole rather than a clipped stub.
func TestPicturePanelInfoFollowsTheTools(t *testing.T) {
	for _, tc := range []struct {
		w     int
		shown bool
	}{{160, true}, {100, false}} {
		pp := readyPicturePanel(t, newTestApp(), tc.w, 20)
		s := tuikittest.NewScreen(tc.w, 20)
		pp.Draw(s)
		info := pp.infoText()
		r := pp.toolRect
		row := strings.TrimRight(screenRow(s, r.Y, r.X, r.Right()), " ")
		var last core.Rect
		for _, c := range pp.tools.Cells {
			if !c.Rect.IsZero() && c.Rect.Right() > last.Right() {
				last = c.Rect
			}
		}
		if last.IsZero() {
			t.Fatalf("width %d: no tool cell was laid out", tc.w)
		}
		after := screenRow(s, r.Y, last.Right(), r.Right())
		if tc.shown {
			if !strings.HasSuffix(row, info) || !strings.Contains(after, info) {
				t.Errorf("width %d: toolbar %q does not end with the info %q after the cells", tc.w, row, info)
			}
		} else if strings.Contains(row, "PNG") {
			t.Errorf("width %d: toolbar %q shows a clipped info", tc.w, row)
		}
	}
}

func TestPicturePanelFitsTheView(t *testing.T) {
	pp := readyPicturePanel(t, newTestApp(), 80, 30)
	art := pp.render()
	area := pp.artArea()
	if art == nil || art.Cols > area.W || art.Rows > area.H {
		t.Fatalf("fit art %v does not fit %dx%d", art, area.W, area.H)
	}
	if art.Cols != area.W && art.Rows != area.H {
		t.Errorf("fit art %dx%d touches neither side of %dx%d", art.Cols, art.Rows, area.W, area.H)
	}
	// A resize re-fits; an unchanged frame reuses the art.
	if pp.render() != art {
		t.Error("an unchanged frame rendered again")
	}
	pp.SetBounds(0, 0, 40, 30)
	if again := pp.render(); again == art || again.Cols > 40 {
		t.Errorf("resized art %dx%d, want a new rendering at most 40 wide", again.Cols, again.Rows)
	}
}

// Zooming in never narrows the art, nor zooming out widens it: an icon Fit has
// already enlarged past the cap, one zoomed before the mode or the panel's size
// changed, and a picture so tall that Fit is narrower than a zoom goes.
func TestPicturePanelZoomKeepsItsDirection(t *testing.T) {
	for _, size := range []image.Point{{16, 16}, {8, 8}, {10, 400}} {
		var b bytes.Buffer
		if err := png.Encode(&b, image.NewNRGBA(image.Rectangle{Max: size})); err != nil {
			t.Fatal(err)
		}
		pp := newPicturePanelShell(newTestApp(), "icon.png")
		pp.setDecoded(decodePictureBytes(b.Bytes()))
		pp.SetBounds(0, 0, 120, 45)
		step := func(what string, dir int) {
			t.Helper()
			before := pp.currentCols()
			pp.zoomBy(dir)
			if after := pp.currentCols(); (after-before)*dir < 0 {
				t.Errorf("%v, %s: from %d columns to %d", size, what, before, after)
			}
		}
		fit := pp.currentCols()
		step("zoom in from Fit", 1)
		if pp.currentCols() <= fit {
			t.Errorf("%v: zoom in from Fit stayed at %d columns", size, fit)
		}
		pp.setZoom(0)
		step("zoom out from Fit", -1)

		pp.ascii = true
		for range 20 {
			pp.zoomBy(1)
		}
		pp.ascii = false
		step("zoom in after the mode changed", 1)
		pp.SetBounds(0, 0, 30, 45)
		step("zoom in on a narrower panel", 1)
	}
}

func TestPicturePanelZoomAndPan(t *testing.T) {
	pp := readyPicturePanel(t, newTestApp(), 40, 20)
	fitCols := pp.render().Cols

	pp.zoomBy(1)
	if !pp.zoomed() || pp.render().Cols <= fitCols {
		t.Fatalf("zoom in: cols %d, fit was %d", pp.render().Cols, fitCols)
	}
	// 1:1 in sextant mode is one image pixel per subpixel, two per column.
	pp.zoomActual()
	if got := pp.render().Cols; got != 60 {
		t.Errorf("1:1 sextant art is %d columns, want 120/2 = 60", got)
	}
	if pp.zoomPercent() != 100 {
		t.Errorf("1:1 is %d%%", pp.zoomPercent())
	}
	// Panning stops at the art's edges.
	pp.scrollBy(1000, 1000)
	art, area := pp.render(), pp.artArea()
	if pp.vp.X != art.Cols-area.W || pp.vp.Y != art.Rows-area.H {
		t.Errorf("scrolled to %d,%d, want the far corner %d,%d", pp.vp.X, pp.vp.Y, art.Cols-area.W, art.Rows-area.H)
	}
	pp.scrollBy(-1000, -1000)
	if pp.vp.X != 0 || pp.vp.Y != 0 {
		t.Errorf("scrolled to %d,%d, want 0,0", pp.vp.X, pp.vp.Y)
	}
	// Zoom never passes its cap, and Fit goes back.
	for range 100 {
		pp.zoomBy(1)
	}
	if pp.zoomCols != pp.maxZoomCols() {
		t.Errorf("zoomed to %d, cap is %d", pp.zoomCols, pp.maxZoomCols())
	}
	pp.tools.RunCell(picToolFit)
	if pp.zoomed() || pp.vp.X != 0 || pp.vp.Y != 0 {
		t.Error("Fit left the panel zoomed or scrolled")
	}
}

// The mode switch re-renders in the other mode and is remembered in config.
func TestPicturePanelModeSwitch(t *testing.T) {
	a := newTestApp()
	pp := readyPicturePanel(t, a, 40, 20)
	before := pp.render()
	pp.tools.RunCell(picToolMode)
	after := pp.render()
	if !pp.ascii || after == before || after.Mode().String() != "ascii" {
		t.Fatalf("mode switch: ascii=%v, art mode %v", pp.ascii, after.Mode())
	}
	if !a.cfg.PictureASCII {
		t.Error("the mode switch was not stored in Config.PictureASCII")
	}
	if !strings.Contains(pp.tools.Cells[picToolMode].Label, "ASCII") {
		t.Errorf("mode cell says %q", pp.tools.Cells[picToolMode].Label)
	}
	// A new panel opens in the remembered mode.
	if !NewPicturePanel(a, "x", "0x00").ascii {
		t.Error("a new panel ignored Config.PictureASCII")
	}
}

// Save writes the cell's own bytes, not a re-encoding of what is shown.
func TestSavePicturePanelWritesTheOriginalBytes(t *testing.T) {
	a := newTestApp()
	pp := readyPicturePanel(t, a, 40, 20)
	pp.filePath = filepath.Join(t.TempDir(), "out.png")
	a.savePicturePanel(pp, false)
	got, err := os.ReadFile(pp.filePath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, encodePicture(t, "png")) {
		t.Errorf("saved %d bytes that differ from the cell's %d", len(got), len(pp.data))
	}
}

func TestPicturePanelToolsWaitForTheDecode(t *testing.T) {
	pp := new(PicturePanel{app: newTestApp(), loading: true})
	pp.buildTools()
	for i := range pp.tools.Cells {
		if want := i != picToolMode; pp.toolDisabled(i) != want {
			t.Errorf("cell %d disabled=%v before the decode, want %v", i, !want, want)
		}
	}
	pp.setDecoded(decodedPicture{}, os.ErrInvalid)
	if pp.loading || pp.errText == "" || pp.render() != nil {
		t.Error("a failed decode left the panel loading, silent or rendering")
	}
}

// Show Value on a picture cell opens a picture panel, and the decode lands.
func TestOpenCellValuePanelOpensAPicture(t *testing.T) {
	a := newTestApp()
	if !a.openCellValuePanel("varbinary(max)", "Data", cellHex(encodePicture(t, "jpeg"))) {
		t.Fatal("a JPEG cell was not claimed")
	}
	pp, ok := a.panels.PanelAt(0).(*PicturePanel)
	if !ok {
		t.Fatalf("panel is %T, want *PicturePanel", a.panels.PanelAt(0))
	}
	if pp.Title() != "Data.jpg" {
		t.Errorf("title %q, want Data.jpg", pp.Title())
	}
	drainUntil(t, a, func() bool { return !pp.loading }, "the picture decode")
	if !pp.ready() || pp.format != "jpeg" {
		t.Errorf("decode: ready=%v format=%q err=%q", pp.ready(), pp.format, pp.errText)
	}
	if !a.canSaveActivePanel() {
		t.Error("File > Save is off for a picture panel")
	}
	if a.openCellValuePanel("varbinary(max)", "Data", "0x0102") {
		t.Error("a non-picture binary cell was claimed; it belongs to the popup")
	}
}

// File > Open decides by content, never by extension: a PNG and a JPEG open
// in a picture panel titled with the file's name and decode from the bytes as
// read, a PNG named .sql still does, and a script stays a query panel.
func TestOpenQueryFileSniffsPictures(t *testing.T) {
	for _, tt := range []struct {
		name    string
		data    []byte
		picture string // the format a picture panel must decode, "" for a query panel
	}{
		{"pic.png", encodePicture(t, "png"), "png"},
		{"pic.jpg", encodePicture(t, "jpeg"), "jpeg"},
		{"renamed.sql", encodePicture(t, "png"), "png"},
		{"q.sql", []byte("SELECT 1"), ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := newTestApp()
			installDialog(a, dialogs.NewFileDialog())
			path := filepath.Join(t.TempDir(), tt.name)
			if err := os.WriteFile(path, tt.data, 0o644); err != nil {
				t.Fatal(err)
			}
			a.openQueryFile()
			a.fileDialog().OnChoose(path)
			pp, isPicture := a.panels.ActivePanel().(*PicturePanel)
			if tt.picture == "" {
				if isPicture || a.activeQueryPanel() == nil {
					t.Fatalf("active panel = %T, want a query panel", a.panels.ActivePanel())
				}
				return
			}
			if !isPicture {
				t.Fatalf("active panel = %T, want *PicturePanel", a.panels.ActivePanel())
			}
			if pp.Title() != tt.name || pp.filePath != path {
				t.Errorf("title = %q, filePath = %q; want %q, %q", pp.Title(), pp.filePath, tt.name, path)
			}
			drainUntil(t, a, func() bool { return !pp.loading }, "picture decode")
			if pp.errText != "" || pp.format != tt.picture || !bytes.Equal(pp.data, tt.data) {
				t.Errorf("decoded format = %q, err = %q, data intact = %v", pp.format, pp.errText, bytes.Equal(pp.data, tt.data))
			}
		})
	}
}

// Tone steps stop at the clamp and say so, a step re-renders (pictureKey
// carries both tone fields) while a refused one keeps the cached art, and
// Reset is withheld until there is a tone to undo.
func TestPictureToneClampsAndReRenders(t *testing.T) {
	a := newTestApp()
	pp := readyPicturePanel(t, a, 40, 20)
	if !pp.toolDisabled(picToolResetTone) {
		t.Error("Reset is enabled at the picture's own tone")
	}
	for _, tc := range []struct {
		name  string
		cell  int
		field *int
		want  int
		limit string
	}{
		{"brighter", picToolBrighter, &pp.bright, pictureToneMax, "Brightness at its maximum"},
		{"darker", picToolDarker, &pp.bright, -pictureToneMax, "Brightness at its minimum"},
		{"more contrast", picToolMoreContrast, &pp.contrast, pictureToneMax, "Contrast at its maximum"},
		{"less contrast", picToolLessContrast, &pp.contrast, -pictureToneMax, "Contrast at its minimum"},
	} {
		pp.resetTone()
		before := pp.render()
		pp.tools.RunCell(tc.cell)
		stepped := pp.render()
		if stepped == before {
			t.Errorf("%s: a tone step kept the cached art", tc.name)
		}
		if pp.toolDisabled(picToolResetTone) {
			t.Errorf("%s: Reset is disabled after a step", tc.name)
		}
		for range 2 * pictureToneMax {
			pp.tools.RunCell(tc.cell)
		}
		if *tc.field != tc.want {
			t.Errorf("%s: step is %d, want the clamp %d", tc.name, *tc.field, tc.want)
		}
		if !strings.HasPrefix(a.statusText, tc.limit) {
			t.Errorf("%s: status %q at the clamp, want %q", tc.name, a.statusText, tc.limit)
		}
		atLimit := pp.render()
		pp.tools.RunCell(tc.cell)
		if pp.render() != atLimit {
			t.Errorf("%s: a refused step re-rendered", tc.name)
		}
	}
	pp.tools.RunCell(picToolResetTone)
	if pp.bright != 0 || pp.contrast != 0 || !pp.toolDisabled(picToolResetTone) {
		t.Errorf("Reset left %d/%d, Reset enabled=%v", pp.bright, pp.contrast, !pp.toolDisabled(picToolResetTone))
	}
	if strings.Contains(pp.infoText(), "Brightness") {
		t.Errorf("toolbar shows a tone at 0/0: %q", pp.infoText())
	}
	pp.adjustTone(3, -1)
	if !strings.Contains(pp.infoText(), "Brightness +3, contrast -1") {
		t.Errorf("toolbar %q does not show the tone", pp.infoText())
	}
}

// Every picTool* index runs the cell buildTools put there: an index that
// drifts from the cells makes a key run its neighbour's action.
func TestPictureToolIndexesMatchTheCells(t *testing.T) {
	pp := readyPicturePanel(t, newTestApp(), 200, 20)
	for _, tc := range []struct {
		i     int
		label string
	}{
		{picToolFit, "Fit"},
		{picToolActual, "1:1"},
		{picToolZoomIn, "Zoom +"},
		{picToolZoomOut, "Zoom -"},
		{picToolMode, "Mode: "},
		{picToolBrighter, "Bright +"},
		{picToolDarker, "Bright -"},
		{picToolMoreContrast, "Contrast +"},
		{picToolLessContrast, "Contrast -"},
		{picToolResetTone, "Reset"},
		{picToolSave, "Save As..."},
	} {
		if got := pp.tools.Cells[tc.i].Label; !strings.HasPrefix(got, tc.label) {
			t.Errorf("cell %d is %q, want %q", tc.i, got, tc.label)
		}
	}
	if len(pp.tools.Cells) != picToolSave+1 {
		t.Errorf("%d cells, picTool* names %d", len(pp.tools.Cells), picToolSave+1)
	}
}

// A conversion gotuipic refuses is not retried while the state is unchanged:
// render runs on every Draw, so a retry would redo the refused conversion
// each frame. A different state, or a new picture, tries again.
func TestPictureRenderFailureIsNotRetriedEachFrame(t *testing.T) {
	pp := readyPicturePanel(t, newTestApp(), 80, 30)
	pp.zoomCols = int(gotuipic.DefaultMaxCells) + 1 // one row is already over the cap
	if pp.render() != nil || pp.renderFail == "" {
		t.Fatalf("an over-cap zoom rendered (fail %q)", pp.renderFail)
	}
	// A retry would overwrite the sentinel with the conversion's error.
	pp.renderFail = "sentinel"
	if pp.render() != nil || pp.renderFail != "sentinel" {
		t.Fatalf("the failed state was converted again (fail %q)", pp.renderFail)
	}
	pp.zoomCols = 0
	if pp.render() == nil || pp.renderFail != "" {
		t.Fatalf("a changed state did not render (fail %q)", pp.renderFail)
	}
	pp.zoomCols = int(gotuipic.DefaultMaxCells) + 1
	pp.render()
	pic, err := decodePicture(cellHex(encodePicture(t, "png")))
	if err != nil {
		t.Fatal(err)
	}
	pp.setDecoded(pic, nil)
	if pp.renderFail != "" {
		t.Errorf("a new picture kept the old failure %q", pp.renderFail)
	}
}
