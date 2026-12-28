package engine

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg" // register JPEG decoder for image.Decode used by renderTextureFillCSS
	"image/png"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/andrewloable/go-fastreport/band"
	"github.com/andrewloable/go-fastreport/barcode"
	"github.com/andrewloable/go-fastreport/data"
	"github.com/andrewloable/go-fastreport/crossview"
	"github.com/andrewloable/go-fastreport/expr"
	"github.com/andrewloable/go-fastreport/format"
	"github.com/andrewloable/go-fastreport/gauge"
	"github.com/andrewloable/go-fastreport/matrix"
	"github.com/andrewloable/go-fastreport/object"
	"github.com/andrewloable/go-fastreport/preview"
	"github.com/andrewloable/go-fastreport/report"
	"github.com/andrewloable/go-fastreport/sparkline"
	"github.com/andrewloable/go-fastreport/style"
	"github.com/andrewloable/go-fastreport/table"
	"github.com/andrewloable/go-fastreport/utils"
)


// renderGlassFillCSS generates a PNG image of the glass fill effect and returns
// a CSS background-image string. Mirrors C# GlassFill.Draw + HTMLExportLayers
// LayerPicture → base64 data URI pattern.
func renderGlassFillCSS(gf *style.GlassFill, w, h int) string {
	if w <= 0 || h <= 0 {
		return ""
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	baseColor := gf.Color
	// Fill entire rect with base color.
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, baseColor)
		}
	}
	// Draw blend: semi-transparent white on top half.
	// C#: Color.FromArgb((int)(Blend * 255), Color.White)
	blendAlpha := int(gf.Blend * 255)
	if blendAlpha > 0 {
		halfH := h / 2
		for y := 0; y < halfH; y++ {
			for x := 0; x < w; x++ {
				c := img.RGBAAt(x, y)
				// Alpha-blend white (blendAlpha) over existing color.
				a := uint8(blendAlpha)
				c.R = uint8((int(c.R)*(255-int(a)) + 255*int(a)) / 255)
				c.G = uint8((int(c.G)*(255-int(a)) + 255*int(a)) / 255)
				c.B = uint8((int(c.B)*(255-int(a)) + 255*int(a)) / 255)
				img.SetRGBA(x, y, c)
			}
		}
	}
	// Encode to PNG.
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return ""
	}
	encoded := base64.StdEncoding.EncodeToString(buf.Bytes())
	return fmt.Sprintf(
		"background: url('data:image/Png;base64,%s') no-repeat !important;-webkit-print-color-adjust:exact;",
		encoded,
	)
}

// renderLinearGradientFillCSS generates a PNG image of the linear gradient
// fill effect and returns a CSS background-image string. Mirrors C#
// LinearGradientBrush.SetSigmaBellShape + HTMLExportLayers LayerPicture pattern.
// C# ref: Fills.cs LinearGradientFill.CreateBrush, HTMLExportLayers.cs GetLayerPicture.
func renderLinearGradientFillCSS(f *style.LinearGradientFill, w, h int) string {
	if w <= 0 || h <= 0 {
		return ""
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))

	// Compute gradient direction from angle (degrees clockwise from East, GDI+ convention).
	angleRad := float64(f.Angle) * math.Pi / 180.0
	gdx := math.Cos(angleRad)
	gdy := math.Sin(angleRad)

	// Compute the min and max projections across the bounding box corners.
	type corner struct{ cx, cy float64 }
	corners := []corner{{0, 0}, {float64(w - 1), 0}, {0, float64(h - 1)}, {float64(w - 1), float64(h - 1)}}
	minProj := math.MaxFloat64
	maxProj := -math.MaxFloat64
	for _, c := range corners {
		p := c.cx*gdx + c.cy*gdy
		if p < minProj {
			minProj = p
		}
		if p > maxProj {
			maxProj = p
		}
	}
	projRange := maxProj - minProj
	if projRange == 0 {
		projRange = 1
	}

	focus := float64(f.Focus)
	contrast := float64(f.Contrast)

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			proj := float64(x)*gdx + float64(y)*gdy
			t := (proj - minProj) / projRange // t in [0, 1]

			var blend float64
			if focus <= 0 {
				// Simple linear gradient.
				blend = t
			} else {
				// Sigma bell shape approximation: cosine interpolation to the peak at focus.
				// Mirrors GDI+ LinearGradientBrush.SetSigmaBellShape(focus, scale).
				var pos float64
				if t < focus {
					pos = t / focus
				} else {
					if focus < 1 {
						pos = 1 - (t-focus)/(1-focus)
					} else {
						pos = 0
					}
				}
				// Cosine interpolation gives smooth bell curve.
				blend = contrast * (1 - math.Cos(pos*math.Pi)) / 2
			}
			if blend < 0 {
				blend = 0
			}
			if blend > 1 {
				blend = 1
			}

			sr, sg, sb, sa := float64(f.StartColor.R), float64(f.StartColor.G), float64(f.StartColor.B), float64(f.StartColor.A)
			er, eg, eb, ea := float64(f.EndColor.R), float64(f.EndColor.G), float64(f.EndColor.B), float64(f.EndColor.A)
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(sr + blend*(er-sr)),
				G: uint8(sg + blend*(eg-sg)),
				B: uint8(sb + blend*(eb-sb)),
				A: uint8(sa + blend*(ea-sa)),
			})
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return ""
	}
	encoded := base64.StdEncoding.EncodeToString(buf.Bytes())
	return fmt.Sprintf(
		"background: url('data:image/Png;base64,%s') no-repeat !important;-webkit-print-color-adjust:exact;",
		encoded,
	)
}

// renderTextureFillCSS generates a PNG image of the texture fill effect and
// returns a CSS background-image string. Mirrors C# FillBase.Draw() →
// TextureFill.CreateBrush(rect, scaleX, scaleY) → TextureBrush(image, WrapMode)
// → FillRectangle. The texture image is tiled/clamped onto a canvas of the
// given size, then encoded as a base64 PNG for CSS background-image.
// C# ref: Fills.cs TextureFill.CreateBrush (lines 988-1001),
//
//	FillBase.Draw (lines 94-101),
//	HTMLExportLayers.cs GetLayerPicture → obj.Draw().
func renderTextureFillCSS(f *style.TextureFill, canvasW, canvasH int) string {
	if len(f.ImageData) == 0 || canvasW <= 0 || canvasH <= 0 {
		return ""
	}
	// Decode the source tile image. Try standard decoders first (PNG, JPEG),
	// then fall back to ICO/BMP extraction since some FRX files embed ICO images.
	src, _, err := image.Decode(bytes.NewReader(f.ImageData))
	if err != nil {
		// Try ICO format: header is 00 00 01 00 (type=1=ICO).
		src = utils.DecodeICOImage(f.ImageData)
		if src == nil {
			return ""
		}
	}
	srcBounds := src.Bounds()
	tileW := srcBounds.Dx()
	tileH := srcBounds.Dy()
	if tileW <= 0 || tileH <= 0 {
		return ""
	}
	// C# TextureFill: if ImageWidth/ImageHeight are set and differ from the
	// natural image size, the image is resized (Fills.cs ResizeImage).
	// We honour these fields by scaling the source tile.
	if f.ImageWidth > 0 && f.ImageHeight > 0 && (f.ImageWidth != tileW || f.ImageHeight != tileH) {
		tileW = f.ImageWidth
		tileH = f.ImageHeight
	}

	canvas := image.NewRGBA(image.Rect(0, 0, canvasW, canvasH))

	// C# TextureBrush offset: TranslateTransform(rect.Left + OffsetX, rect.Top + OffsetY)
	// Since we're rendering at origin (rect.Left=0, rect.Top=0), offset = ImageOffset.
	offX := f.ImageOffsetX
	offY := f.ImageOffsetY

	switch f.WrapMode {
	case style.WrapModeClamp:
		// Clamp: draw the tile image once at the offset position.
		for dy := 0; dy < tileH; dy++ {
			for dx := 0; dx < tileW; dx++ {
				px := offX + dx
				py := offY + dy
				if px >= 0 && px < canvasW && py >= 0 && py < canvasH {
					srcX := srcBounds.Min.X + dx*srcBounds.Dx()/tileW
					srcY := srcBounds.Min.Y + dy*srcBounds.Dy()/tileH
					r, g, b, a := src.At(srcX, srcY).RGBA()
					canvas.SetRGBA(px, py, color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), uint8(a >> 8)})
				}
			}
		}
	case style.WrapModeTile:
		// Tile: repeat the image across the entire canvas.
		for cy := 0; cy < canvasH; cy++ {
			for cx := 0; cx < canvasW; cx++ {
				// Apply offset and modular arithmetic for tiling.
				tx := ((cx - offX) % tileW)
				ty := ((cy - offY) % tileH)
				if tx < 0 {
					tx += tileW
				}
				if ty < 0 {
					ty += tileH
				}
				srcX := srcBounds.Min.X + tx*srcBounds.Dx()/tileW
				srcY := srcBounds.Min.Y + ty*srcBounds.Dy()/tileH
				r, g, b, a := src.At(srcX, srcY).RGBA()
				canvas.SetRGBA(cx, cy, color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), uint8(a >> 8)})
			}
		}
	case style.WrapModeTileFlipX:
		// TileFlipX: tile horizontally with alternating H-flip.
		for cy := 0; cy < canvasH; cy++ {
			for cx := 0; cx < canvasW; cx++ {
				tx := ((cx - offX) % tileW)
				ty := ((cy - offY) % tileH)
				if tx < 0 {
					tx += tileW
				}
				if ty < 0 {
					ty += tileH
				}
				col := (cx - offX) / tileW
				if (cx - offX) < 0 {
					col--
				}
				if col%2 != 0 {
					tx = tileW - 1 - tx
				}
				srcX := srcBounds.Min.X + tx*srcBounds.Dx()/tileW
				srcY := srcBounds.Min.Y + ty*srcBounds.Dy()/tileH
				r, g, b, a := src.At(srcX, srcY).RGBA()
				canvas.SetRGBA(cx, cy, color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), uint8(a >> 8)})
			}
		}
	case style.WrapModeTileFlipY:
		// TileFlipY: tile vertically with alternating V-flip.
		for cy := 0; cy < canvasH; cy++ {
			for cx := 0; cx < canvasW; cx++ {
				tx := ((cx - offX) % tileW)
				ty := ((cy - offY) % tileH)
				if tx < 0 {
					tx += tileW
				}
				if ty < 0 {
					ty += tileH
				}
				row := (cy - offY) / tileH
				if (cy - offY) < 0 {
					row--
				}
				if row%2 != 0 {
					ty = tileH - 1 - ty
				}
				srcX := srcBounds.Min.X + tx*srcBounds.Dx()/tileW
				srcY := srcBounds.Min.Y + ty*srcBounds.Dy()/tileH
				r, g, b, a := src.At(srcX, srcY).RGBA()
				canvas.SetRGBA(cx, cy, color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), uint8(a >> 8)})
			}
		}
	case style.WrapModeTileFlipXY:
		// TileFlipXY: tile with alternating H+V flip.
		for cy := 0; cy < canvasH; cy++ {
			for cx := 0; cx < canvasW; cx++ {
				tx := ((cx - offX) % tileW)
				ty := ((cy - offY) % tileH)
				if tx < 0 {
					tx += tileW
				}
				if ty < 0 {
					ty += tileH
				}
				col := (cx - offX) / tileW
				if (cx - offX) < 0 {
					col--
				}
				row := (cy - offY) / tileH
				if (cy - offY) < 0 {
					row--
				}
				if col%2 != 0 {
					tx = tileW - 1 - tx
				}
				if row%2 != 0 {
					ty = tileH - 1 - ty
				}
				srcX := srcBounds.Min.X + tx*srcBounds.Dx()/tileW
				srcY := srcBounds.Min.Y + ty*srcBounds.Dy()/tileH
				r, g, b, a := src.At(srcX, srcY).RGBA()
				canvas.SetRGBA(cx, cy, color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), uint8(a >> 8)})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		return ""
	}
	encoded := base64.StdEncoding.EncodeToString(buf.Bytes())
	return fmt.Sprintf(
		"background: url('data:image/Png;base64,%s') no-repeat !important;-webkit-print-color-adjust:exact;",
		encoded,
	)
}

// colorFromFill extracts a representative color from a Fill interface.
// Mirrors C# ExportUtils.GetColorFromFill. Returns transparent for nil.
func colorFromFill(fill style.Fill) color.RGBA {
	switch f := fill.(type) {
	case *style.SolidFill:
		return f.Color
	case *style.GlassFill:
		return f.Color
	case *style.HatchFill:
		return f.BackColor
	case *style.LinearGradientFill:
		return color.RGBA{
			R: uint8((int(f.StartColor.R) + int(f.EndColor.R)) / 2),
			G: uint8((int(f.StartColor.G) + int(f.EndColor.G)) / 2),
			B: uint8((int(f.StartColor.B) + int(f.EndColor.B)) / 2),
			A: 255,
		}
	default:
		return color.RGBA{R: 255, G: 255, B: 255, A: 0} // transparent
	}
}

// countRE matches table aggregate expressions like [Count(Cell2)], [Sum(Cell5)].
// Used in autoManualBuild to substitute data row counts in trailer columns.
var countRE = regexp.MustCompile(`\[Count\([^)]+\)\]`)

// populateBandObjects converts the child report objects of a BandBase into
// preview.PreparedObject snapshots and appends them to pb.
// It evaluates [bracket] expressions in TextObject text via Report.Calc().
func (e *ReportEngine) populateBandObjects(bb *band.BandBase, pb *preview.PreparedBand) {
	if bb == nil {
		return
	}
	// Apply dock layout using the band's own width/height as the container.
	applyDockLayout(bb.Objects(), bb.Width(), bb.Height())
	e.populateBandObjects2(bb, bb.Objects(), pb)
}

// populateBandObjects2 converts objects from any ObjectCollection into PreparedObjects.
// parentBand is the BandBase that owns objs; it is used to build sender predicates
// for ProcessAtDataFinished and ProcessAtGroupFinished deferred handlers.
func (e *ReportEngine) populateBandObjects2(parentBand *band.BandBase, objs *report.ObjectCollection, pb *preview.PreparedBand) {
	if objs == nil {
		return
	}
	ss := e.report.Styles()
	// Track cumulative horizontal shift for side-by-side tables/matrices.
	// C# ref: TableResult.GeneratePages chains tables by their actual rendered
	// widths, adjusting Left positions so subsequent tables start after the
	// preceding table's right edge.
	var hShift float32
	for i := 0; i < objs.Len(); i++ {
		obj := objs.Get(i)
		// Apply named style overrides before snapshotting object properties.
		if ss != nil {
			if styleable, ok := obj.(style.Styleable); ok {
				ss.ApplyToObject(styleable)
			}
		}
		if po := e.buildPreparedObject(obj); po != nil {
			idx := len(pb.Objects)
			pb.Objects = append(pb.Objects, *po)
			// Recursively add ContainerObject children with coordinate offsets.
			if cont, ok := obj.(*object.ContainerObject); ok {
				e.populateContainerChildren(cont, cont.Left(), cont.Top(), pb)
			}
			// Render TableObject cells as individual PreparedObjects.
			if tbl, ok := obj.(*table.TableObject); ok {
				base := &tbl.TableBase
				if tbl.IsManualBuild() {
					if built := tbl.InvokeManualBuild(); built != nil {
						base = built
					} else if built := e.autoManualBuild(tbl); built != nil {
						base = built
					}
				}
				// Apply AutoSize, auto-spans, and CellDuplicates before rendering.
				// Mirrors C# TableResult.GeneratePages() calling CalcWidth/CalcHeight,
				// CalcSpans, and ProcessDuplicates (TableBase.cs, TableResult.cs).
				base.CalcWidth()
				base.CalcHeight()
				base.ProcessDuplicates()
				// For AcrossThenDown layout (the default), check whether the
				// table is wider than the page. If so, render it directly as
				// separate PreparedBands (one per row_group × col_group) and
				// signal showBand to skip its normal AddBand/split path.
				// C# ref: TableResult.GeneratePagesAcrossThenDown (TableResult.cs).
				tableW := float32(0)
				for _, col := range base.Columns() {
					if col.Visible() {
						tableW += col.Width()
					}
				}
				isAcrossDown := base.Layout() == table.TableLayoutAcrossThenDown
				needsHSplit := isAcrossDown && e.pageWidth > 0 &&
					tableW > e.pageWidth-tbl.Left()+0.1
				if needsHSplit {
					// Defer rendering until after the containing band's header portion
					// is placed on the page. Mirrors C# TableObject.SaveState which
					// registers parent.AfterPrint += ResultTable.GeneratePages so the
					// table renders at the correct curY (after the band's header height).
					// C# ref: TableObject.cs line 316.
					e.pendingAcrossTable = &pendingAcrossTableInfo{
						base:     base,
						originX:  tbl.Left(),
						originY:  0,
						bandName: pb.Name,
					}
					if tbl.IsManualBuild() && tbl.Top() > 0 {
						pb.BackgroundHeight = tbl.Top()
					}
					// The table anchor placeholder (added by buildPreparedObject) has
					// the template's full Width/Height (e.g. 198.45px for Table3).
					// If left with IgnoreForRowSnap=false, it inflates maxBottom in
					// showFullBandOnce, causing the containing band to split prematurely.
					// Mark it IgnoreForRowSnap so the band height stays at bandManualBuildTableTop.
					// C# equivalent: SaveState sets parent.Height = table.Top, so only the
					// header area (above the table) is counted for the free-space check.
					if idx < len(pb.Objects) {
						pb.Objects[idx].IgnoreForRowSnap = true
					}
				} else {
					e.populateTableObjects(base, tbl.Left(), tbl.Top(), pb)
					// For ManualBuild tables, the C# code shrinks the parent band
					// to the table's Top offset and renders the table separately
					// via GeneratePages. In Go, the table cells are inside the band
					// so we use BackgroundHeight for the band's visual div height.
					// Mirrors C# TableObject.SaveState: parent.Height = Top
					// (TableObject.cs line 313).
					if tbl.IsManualBuild() && tbl.Top() > 0 {
						pb.BackgroundHeight = tbl.Top()
					}
				}
			}
			// Render AdvMatrixObject physical cells as individual PreparedObjects.
			if adv, ok := obj.(*object.AdvMatrixObject); ok {
				e.populateAdvMatrixCells(adv, pb)
			}
			// Render MatrixObject (classic cross-tab matrix).
			// C# source: MatrixObject.GetData → MatrixHelper.StartPrint/AddDataRow/FinishPrint.
			if mx, ok := obj.(*matrix.MatrixObject); ok {
				// Resolve data source if not already set.
				if mx.DataSource == nil && mx.DataSourceName != "" && e.report != nil {
					dict := e.report.Dictionary()
					if dict != nil {
						ds := dict.FindDataSourceByAlias(mx.DataSourceName)
						if ds == nil {
							ds = dict.FindDataSourceByName(mx.DataSourceName)
						}
						if ds == nil {
							// Try case-insensitive search through all data sources.
							for _, existing := range dict.DataSources() {
								if strings.EqualFold(existing.Name(), mx.DataSourceName) ||
									strings.EqualFold(existing.Alias(), mx.DataSourceName) {
									ds = existing
									break
								}
							}
						}
						mx.DataSource = ds
					}
				}
				// Extract cell format from template cells (must be after FRX load).
				mx.ExtractCellFormat()
				// Collect data from the bound data source.
				calc := func(expr string) any {
					val, err := e.report.Calc(expr)
					if err != nil {
						return nil
					}
					return val
				}
				savedCalcCtx := e.report.CalcContext()
				e.report.SetCalcContext(mx.DataSource)
				mx.GetDataWithCalc(calc)
				// Bridge runtime store to multi-level trees for BuildTemplateMultiLevel.
				mx.SyncRuntimeToMultiLevel()
				// Provide style lookup for EvenStyle alternation.
				if e.report != nil {
					mx.StyleLookup = e.report
				}
				// Set up highlight condition evaluation for matrix cells.
				// C# ref: templateCell.GetData() in PrintData evaluates highlight conditions
				// with Matrix.RowIndex / Matrix.ColumnIndex accessible from the script context.
				// In Go, we inject the matrix object as a map into the expression environment
				// so "Matrix1.RowIndex % 2 != 0" resolves to the current row index value.
				if e.report != nil && mx.Name() != "" {
					mxForHighlight := mx // capture pointer for closure
					mx.HighlightCalc = func(expr string) (any, error) {
						e.report.SetExtraCalcVar(mxForHighlight.Name(), map[string]any{
							"RowIndex":    mxForHighlight.RowIndex,
							"ColumnIndex": mxForHighlight.ColumnIndex,
						})
						// Expose the current cell's raw value as "Value" — mirrors C#
						// Report.Calc(expr, varValue) where varValue = TextObject.Value.
						e.report.SetExtraCalcVar("Value", mxForHighlight.CurrentCellValue)
						return e.report.Calc(expr)
					}
				}
				// Wire compiled BeforePrint event handlers from the report's script.
				if e.report != nil && e.report.CompiledScript != nil {
					mx.EventHandlers = e.report.CompiledScript.Methods
				}
				// Save original width before building so we can track growth.
				origWidth := mx.Width()
				// Build the result table from collected data. It replaces the
				// template, which the next print of the matrix needs again.
				// C# ref: MatrixObject.SaveState and RestoreState (ResultTable).
				template := mx.TableBase
				mx.BuildTemplateMultiLevel()
				// Apply AutoSize and render cells.
				// C# ref: CalcWidth sets Width to the actual rendered column sum.
				mx.TableBase.CalcWidth()
				mx.TableBase.CalcHeight()
				// Apply horizontal shift from preceding tables that grew.
				renderLeft := mx.Left() + hShift

				// Check if horizontal page splitting will be needed.
				// C# ref: TableResult.GeneratePages splits columns across pages
				// when the table is wider than the available page width.
				totalWidth := mx.Width() // after CalcWidth
				fixedCols := mx.TableBase.FixedColumns()
				availWidth := e.pageWidth - renderLeft
				if e.pageWidth > 0 && totalWidth > availWidth+0.1 &&
					fixedCols > 0 && len(mx.TableBase.Columns()) > fixedCols {
					cols := mx.TableBase.Columns()
					colBounds := make([]float32, len(cols)+1)
					for ci, col := range cols {
						colBounds[ci+1] = colBounds[ci] + col.Width()
					}
					e.pendingHSplit = &matrixHSplitInfo{
						colBounds:  colBounds,
						originX:    renderLeft,
						originY:    mx.Top(),
						fixedCols:  fixedCols,
						fixedWidth: colBounds[fixedCols],
					}
				}

				e.populateTableObjects(&mx.TableBase, renderLeft, mx.Top(), pb)

				// Update cumulative horizontal shift for subsequent sibling objects.
				// C# ref: TableResult.GeneratePages chains tables by their actual widths.
				actualWidth := mx.Width() // updated by CalcWidth
				if actualWidth > origWidth {
					hShift += actualWidth - origWidth
				}
				// Compute fixed header height for page break repetition.
				// The height is the absolute Y in the PreparedBand below which
				// data rows start (accounts for matrix offset + row heights).
				// C# ref: TableBase.FixedRows → rows repeated on each continuation page.
				fixedRows := mx.TableBase.FixedRows()
				if fixedRows > 0 {
					fixedH := mx.Top() // matrix offset within the band
					for ri, row := range mx.TableBase.Rows() {
						if ri >= fixedRows {
							break
						}
						fixedH += row.Height()
					}
					pb.FixedHeaderHeight = fixedH
				}
				// Set band background height to the matrix's Top offset (gap above matrix).
				// The band's full Height will grow to fit cells, but the background
				// div should only cover the gap before the table's section background.
				// C# ref: ExportBandLayers renders band background with original
				// band height; table section background is a separate element.
				if mx.Top() > 0 {
					pb.BackgroundHeight = mx.Top()
				}
				mx.TableBase = template
				// The other objects of the band use the band's data row.
				e.report.SetCalcContext(savedCalcCtx)
			}
			// Render CrossViewReportObject cells as a grid of PreparedObjects.
			// Mirrors C# CrossViewObject.GetData + engine rendering in CrossViewObject.cs.
			if cv, ok := obj.(*crossview.CrossViewReportObject); ok {
				cv.GetData()
				e.populateCrossViewGrid(cv, pb)
			}
			// Render CellularTextObject as a character-grid of PreparedObjects.
			if cellular, ok := obj.(*object.CellularTextObject); ok {
				text := e.evalText(cellular.Text())
				e.populateCellularTextCells(cellular, text, pb)
			}
			// Register deferred text evaluation for non-default ProcessAt values.
			// C# ProcessAt.cs AddObjectToProcess (line 200-205): Custom objects are
			// registered separately for manual processing via Engine.ProcessObject(obj).
			// All other non-default values are queued as one-shot deferred handlers.
			if txt, ok := obj.(*object.TextObject); ok && txt.ProcessAt() != object.ProcessAtDefault {
				capturedPb := pb
				capturedIdx := idx
				capturedTxt := txt
				pb.Objects[idx].Text = "" // placeholder: blank until deferred state fires
				pb.Objects[idx].Value = nil
				evalFn := func() {
					// Mirrors C# ProcessInfo.Process() (ReportEngine.ProcessAt.cs lines 88-108):
					// re-evaluate text expression and re-apply highlight conditions with the
					// current data context, then update text, FillColor, TextColor, Font on
					// the already-placed PreparedObject.
					po := &capturedPb.Objects[capturedIdx]
					po.Text, po.Value = e.evalTextObject(capturedTxt)
					// Restore design-time base fill/text-color/font.
					if f, ok2 := capturedTxt.Fill().(*style.SolidFill); ok2 && f.Color.A > 0 {
						po.FillColor = f.Color
					} else {
						po.FillColor = color.RGBA{}
					}
					po.TextColor = capturedTxt.TextColor()
					po.Font = capturedTxt.Font()
					// Suppress invisible text (alpha=0 text color).
					if po.TextColor.A == 0 && po.Text != "" {
						po.Text = ""
					}
					// Re-apply highlight conditions with the new data context.
					if e.report != nil {
						for _, cond := range capturedTxt.Highlights() {
							result, err := e.report.Calc(cond.Expression)
							if err != nil {
								continue
							}
							matched, _ := result.(bool)
							if !matched {
								continue
							}
							if !cond.Visible {
								po.Text = ""
								break
							}
							if cond.ApplyFill && cond.Fill != nil {
								if gf, ok := cond.Fill.(*style.GlassFill); ok {
									po.BackgroundCSS = renderGlassFillCSS(gf, int(po.Width), int(po.Height))
									po.FillColor = color.RGBA{}
								} else if tf, ok := cond.Fill.(*style.TextureFill); ok {
									po.BackgroundCSS = renderTextureFillCSS(tf, int(po.Width), int(po.Height))
									po.FillColor = color.RGBA{}
								} else {
									po.FillColor = colorFromFill(cond.Fill)
									po.BackgroundCSS = ""
								}
							}
							if cond.ApplyTextFill {
								po.TextColor = cond.TextFillColor
							}
							if cond.ApplyFont {
								po.Font = cond.Font
							}
							break
						}
					}
				}
				if txt.ProcessAt() == object.ProcessAtCustom {
					// Custom: register for manual ProcessObject(obj) call.
					// Mirrors C# AddObjectToProcess (ProcessAt.cs lines 200-205).
					e.RegisterCustomObject(txt, evalFn)
				} else {
					// All other values use one-shot handlers. C# removes ProcessInfo
					// from objectsToProcess after it fires (ProcessAt.cs lines 180-184).
					// Each band render registers a new one-shot handler, so page/column
					// footers naturally re-register on each page/column they are rendered on.
					state := processAtToEngineState(txt.ProcessAt())
					switch txt.ProcessAt() {
					case object.ProcessAtDataFinished:
						// Only fire when the relevant DataBand finishes.
						// Mirrors C# ProcessInfo.Process lines 123-131.
						e.AddSenderDeferredHandler(state, makeDataFinishedPred(parentBand), evalFn)
					case object.ProcessAtGroupFinished:
						// Only fire when the owning GroupHeaderBand finishes.
						// Mirrors C# ProcessInfo.Process lines 133-137.
						e.AddSenderDeferredHandler(state, makeGroupFinishedPred(parentBand), evalFn)
					default:
						e.AddDeferredHandler(state, evalFn)
					}
				}
			}
		}
	}
}

// populateContainerChildren renders the children of a ContainerObject into pb,
// offsetting each child's Left/Top by the accumulated container origin (offsetX, offsetY).
func (e *ReportEngine) populateContainerChildren(c *object.ContainerObject, offsetX, offsetY float32, pb *preview.PreparedBand) {
	objs := c.Objects()
	if objs == nil {
		return
	}
	// Apply dock layout within the container's own bounds.
	applyDockLayout(objs, c.Width(), c.Height())
	for i := 0; i < objs.Len(); i++ {
		child := objs.Get(i)
		if po := e.buildPreparedObject(child); po != nil {
			po.Left += offsetX
			po.Top += offsetY
			pb.Objects = append(pb.Objects, *po)
			// Recurse into nested containers.
			if nested, ok := child.(*object.ContainerObject); ok {
				e.populateContainerChildren(nested, offsetX+nested.Left(), offsetY+nested.Top(), pb)
			}
		}
	}
}

// populateTableObjects flattens a TableBase's cells into PreparedObjects.
// Each cell is rendered at its computed absolute position (originX + colOffset,
// originY + rowOffset). ColSpan and RowSpan determine cell size.
// When Layout is Wrapped, columns are split into chunks that fit the page width,
// with FixedColumns repeated for each chunk (mirroring C# TableBase.GeneratePages).
func (e *ReportEngine) populateTableObjects(tbl *table.TableBase, originX, originY float32, pb *preview.PreparedBand) {
	cols := tbl.Columns()
	nCols := len(cols)
	if nCols == 0 {
		return
	}

	// Pre-compute cumulative column X offsets.
	// C# ref: invisible columns (Visible=false) contribute 0 width.
	colX := make([]float32, nCols+1)
	for i, col := range cols {
		if col.Visible() {
			colX[i+1] = colX[i] + col.Width()
		} else {
			colX[i+1] = colX[i]
		}
	}

	// Compute total table height (sum of all row heights).
	tableH := float32(0)
	for _, row := range tbl.Rows() {
		tableH += row.Height()
	}

	// Determine column ranges to render. For Wrapped layout, split into sections.
	type colRange struct {
		startCol int // first column index (inclusive)
		endCol   int // last column index (exclusive)
		xOffset  float32
		yOffset  float32
	}
	var sections []colRange

	if tbl.Layout() == table.TableLayoutWrapped && tbl.FixedColumns() > 0 {
		fixedCols := tbl.FixedColumns()
		fixedWidth := colX[fixedCols]
		// Available width for data columns per section.
		pageWidth := pb.Width
		if pageWidth <= 0 {
			pageWidth = 718.2 // A4 default
		}
		availWidth := pageWidth - originX - fixedWidth

		// First pass: compute section boundaries (data column chunks).
		type sectionInfo struct {
			dataStart, dataEnd int
			chunkW             float32
			wrapY              float32
		}
		var sectionInfos []sectionInfo
		wrapY := float32(0)
		dataCol := fixedCols
		for dataCol < nCols {
			chunkEnd := dataCol
			chunkW := float32(0)
			for chunkEnd < nCols {
				cw := cols[chunkEnd].Width()
				if chunkW+cw > availWidth && chunkEnd > dataCol {
					break
				}
				chunkW += cw
				chunkEnd++
			}
			if chunkEnd == dataCol {
				chunkEnd = dataCol + 1
			}
			sectionInfos = append(sectionInfos, sectionInfo{dataCol, chunkEnd, chunkW, wrapY})
			dataCol = chunkEnd
			wrapY += tableH + tbl.WrappedGap()
		}

		// Total height of all wrapped sections.
		nSec := len(sectionInfos)
		totalWrappedH := float32(nSec)*tableH + float32(nSec-1)*tbl.WrappedGap()

		// Second pass: emit section backgrounds, border containers, and column ranges.
		for _, sec := range sectionInfos {
			// Section background: cascading height from section top to the page footer.
			// Mirrors C# where each section PreparedBand spans to the page footer.
			// bandContentArea = pageHeight - bandAbsoluteTop - footerHeight.
			bandContentArea := totalWrappedH + originY
			if e.pageHeight > 0 {
				footerH := e.PageFooterHeight()
				bandContentArea = e.pageHeight - pb.Top - footerH
			}
			remainingH := bandContentArea - (originY + sec.wrapY)
			// Use ObjectTypePicture for section bg — its LayerBack CSS matches
			// C#'s band background: text-align:center, color:white, border:none.
			sectionBg := preview.PreparedObject{
				Kind:             preview.ObjectTypePicture,
				Left:             0,
				Top:              originY + sec.wrapY,
				Width:            pageWidth,
				Height:           remainingH,
				BlobIdx:          -1,
				IgnoreForRowSnap: true,
			}
			pb.Objects = append(pb.Objects, sectionBg)

			// Table border container per section.
			sectionW := fixedWidth + sec.chunkW
			sectionBorder := preview.PreparedObject{
				Kind:             preview.ObjectTypeText,
				Left:             originX,
				Top:              originY + sec.wrapY,
				Width:            sectionW,
				Height:           tableH,
				BlobIdx:          -1,
				Font:             style.DefaultFont(), // C#: TextObjectBase default = Arial 10pt
				WordWrap:         true,
				Clip:             true,
				Border:           tbl.Border(),
				IgnoreForRowSnap: true,
			}
			pb.Objects = append(pb.Objects, sectionBorder)

			// Emit fixed columns + data columns for this section.
			sections = append(sections, colRange{0, fixedCols, 0, sec.wrapY})
			sections = append(sections, colRange{sec.dataStart, sec.dataEnd, fixedWidth - colX[sec.dataStart], sec.wrapY})
		}
	} else {
		// Non-wrapped: single section with all columns.
		// Create section background extending from table top to page footer,
		// matching C#'s band background behaviour for tables.
		pageWidth := pb.Width
		if pageWidth <= 0 {
			pageWidth = 718.2 // A4 default
		}
		remainingH := tableH + originY
		if e.pageHeight > 0 {
			footerH := e.PageFooterHeight()
			remainingH = e.pageHeight - pb.Top - footerH - originY
		}
		if remainingH > 0 {
			sectionBg := preview.PreparedObject{
				Kind:             preview.ObjectTypePicture,
				Left:             0,
				Top:              originY,
				Width:            pageWidth,
				Height:           remainingH,
				BlobIdx:          -1,
				IgnoreForRowSnap: true,
			}
			pb.Objects = append(pb.Objects, sectionBg)
		}
		// Table border container — renders the table's outer border.
		// Mirrors C# where each section has a text div with the table border.
		totalTableW := colX[nCols]
		sectionBorder := preview.PreparedObject{
			Kind:             preview.ObjectTypeText,
			Left:             originX,
			Top:              originY,
			Width:            totalTableW,
			Height:           tableH,
			BlobIdx:          -1,
			Font:             style.DefaultFont(),
			WordWrap:         true,
			Clip:             true,
			Border:           tbl.Border(),
			IgnoreForRowSnap: true,
		}
		pb.Objects = append(pb.Objects, sectionBorder)
		sections = append(sections, colRange{0, nCols, 0, 0})
	}

	// Pre-compute cumulative row Y offsets using float64 to avoid float32 drift.
	rows := tbl.Rows()
	rowY := make([]float32, len(rows)+1)
	{
		acc := float64(0)
		for i, row := range rows {
			acc += float64(row.Height())
			rowY[i+1] = float32(acc)
		}
	}

	// Set FixedHeaderHeight so splitPreparedBandAcrossPages repeats the
	// fixed header rows on each continuation page.
	// Mirrors C# TableBase.FixedRows repeated in GeneratePagesAcrossThenDown.
	fixedRows := tbl.FixedRows()
	if fixedRows > 0 && pb.FixedHeaderHeight == 0 {
		fixedH := originY // table origin within the band
		for ri := 0; ri < fixedRows && ri < len(rows); ri++ {
			fixedH += rows[ri].Height()
		}
		pb.FixedHeaderHeight = fixedH
	}

	// Render cells for each section.
	for _, sec := range sections {
		for ri, row := range rows {
			_ = row
			for ci := sec.startCol; ci < sec.endCol; ci++ {
				if ci >= len(row.Cells()) {
					continue
				}
				cell := row.Cells()[ci]
				if cell == nil {
					continue
				}
				// Skip cells in invisible columns (e.g. hidden row-header column).
				// C# ref: invisible columns are excluded from rendered output.
				if ci < nCols && !cols[ci].Visible() {
					continue
				}
				if tbl.IsInsideSpan(ci, ri) {
					continue
				}
				colSpan := cell.ColSpan()
				if colSpan < 1 {
					colSpan = 1
				}
				endCol := ci + colSpan
				if endCol > sec.endCol {
					endCol = sec.endCol
				}
				if endCol > nCols {
					endCol = nCols
				}
				cellW := colX[endCol] - colX[ci]

				rowSpan := cell.RowSpan()
				if rowSpan < 1 {
					rowSpan = 1
				}
				endRow := ri + rowSpan
				if endRow > len(rows) {
					endRow = len(rows)
				}
				cellH := rowY[endRow] - rowY[ri]
				// Skip zero-size cells (e.g. cells in Visible=false rows with height=0).
				// C# ref: invisible rows (Visible=false) contribute 0 height and their
				// cells are not emitted in the rendered output.
				if cellH <= 0 || cellW <= 0 {
					continue
				}

				absLeft := originX + sec.xOffset + colX[ci]
				absTop := originY + sec.yOffset + rowY[ri]

				cellText, cellValue := e.evalTextObject(&cell.TextObject)
				if cellValue == nil {
					// A matrix result cell: its text is formatted already.
					cellValue = typedValue(cell.CurrentValue())
				}
				cellFill := colorFromFill(cell.Fill())
				textColor := cell.TextColor()
				if textColor.A == 0 {
					textColor = color.RGBA{A: 255} // default opaque black
				}
				pad := cell.Padding()
				po := preview.PreparedObject{
					Name:         cell.Name(),
					Kind:         preview.ObjectTypeText,
					Left:         absLeft,
					Top:          absTop,
					Width:        cellW,
					Height:       cellH,
					Text:         cellText,
					Value:        cellValue,
					BlobIdx:      -1,
					Font:         cell.Font(),
					TextColor:    textColor,
					FillColor:    cellFill,
					HorzAlign:    int(cell.HorzAlign()),
					VertAlign:    int(cell.VertAlign()),
					WordWrap:     cell.WordWrap(),
					Clip:         true, // C# TableCell defaults to Clip=true
					Border:       cell.Border(),
					PaddingLeft:  pad.Left,
					PaddingTop:   pad.Top,
					PaddingRight: pad.Right,
					PaddingBottom: pad.Bottom,
				}
				// Generate background CSS for non-solid fills.
				// C# ref: HTMLExportLayers.cs LayerPicture renders non-SolidFill
				// fills as PNG background images (dual CSS class pattern).
				if gf, ok := cell.Fill().(*style.GlassFill); ok {
					po.BackgroundCSS = renderGlassFillCSS(gf, int(cellW), int(cellH))
				} else if tf, ok := cell.Fill().(*style.TextureFill); ok {
					po.BackgroundCSS = renderTextureFillCSS(tf, int(po.Width), int(po.Height))
					po.FillColor = color.RGBA{}
				}
				pb.Objects = append(pb.Objects, po)

				// Render embedded child objects inside the cell.
				// C# table cells can contain PictureObjects, ShapeObjects,
				// TextObjects, BarcodeObjects, etc. These are rendered as
				// separate PreparedObjects positioned relative to the cell origin.
				for _, childObj := range cell.Objects() {
					switch child := childObj.(type) {
					case *object.PictureObject:
						picPO := preview.PreparedObject{
							Name:    child.Name(),
							Kind:    preview.ObjectTypePicture,
							Left:    absLeft + child.Left(),
							Top:     absTop + child.Top(),
							Width:   child.Width(),
							Height:  child.Height(),
							BlobIdx: -1,

							PictureSizeMode: int(child.SizeMode()),
							PictureAngle:    child.Angle(),
						}
						if data := child.ImageData(); len(data) > 0 {
							if e.preparedPages != nil {
								picPO.BlobIdx = e.preparedPages.BlobStore.Add("", data)
							}
						}
						pb.Objects = append(pb.Objects, picPO)
					case *object.ShapeObject:
						// C# ref: TableCell child ShapeObjects are rendered at their
						// design-time position relative to the cell origin.
						// BeforePrint event handlers (see matrix/header_tree.go
						// fireCellBeforePrint) have already mutated Visible and Fill
						// on each cloned shape before populateTableObjects is called.
						if !child.Visible() || !e.canPrintHere(child, e.bandRepeated) {
							continue
						}
						shapePO := preview.PreparedObject{
							Name:      child.Name(),
							Kind:      preview.ObjectTypeShape,
							Left:      absLeft + child.Left(),
							Top:       absTop + child.Top(),
							Width:     child.Width(),
							Height:    child.Height(),
							BlobIdx:   -1,
							ShapeKind: int(child.Shape()),
							ShapeCurve: child.Curve(),
							Border:    child.Border(),

							DashPattern: child.DashPattern(),
						}
						if f, ok := child.Fill().(*style.SolidFill); ok {
							shapePO.FillColor = f.Color
						} else {
							shapePO.PolyFill = child.Fill()
						}
						pb.Objects = append(pb.Objects, shapePO)
					case *object.TextObject:
						// C# ref: TableCell child TextObjects are positioned relative
						// to the cell origin (e.g. label TextObjects in Pharmacode.frx).
						if !child.Visible() || !e.canPrintHere(child, e.bandRepeated) {
							continue
						}
						txtPO := preview.PreparedObject{
							Name:      child.Name(),
							Kind:      preview.ObjectTypeText,
							Left:      absLeft + child.Left(),
							Top:       absTop + child.Top(),
							Width:     child.Width(),
							Height:    child.Height(),
							BlobIdx:   -1,
							Font:      child.Font(),
							TextColor: child.TextColor(),
							HorzAlign: int(child.HorzAlign()),
							VertAlign: int(child.VertAlign()),
							WordWrap:  child.WordWrap(),
							Clip:      child.Clip(),
							Border:    child.Border(),
						}
						txtPO.Text, txtPO.Value = e.evalTextObject(child)
						if txtPO.TextColor.A == 0 {
							txtPO.TextColor = color.RGBA{A: 255}
						}
						switch f := child.Fill().(type) {
						case *style.SolidFill:
							if f.Color.A > 0 {
								txtPO.FillColor = f.Color
							}
						case *style.GlassFill:
							txtPO.BackgroundCSS = renderGlassFillCSS(f, int(child.Width()), int(child.Height()))
						case *style.LinearGradientFill:
							txtPO.BackgroundCSS = renderLinearGradientFillCSS(f, int(child.Width()), int(child.Height()))
						case *style.TextureFill:
							txtPO.BackgroundCSS = renderTextureFillCSS(f, int(child.Width()), int(child.Height()))
							txtPO.FillColor = color.RGBA{}
						}
						pb.Objects = append(pb.Objects, txtPO)
					case *barcode.BarcodeObject:
						// C# ref: TableCell child BarcodeObjects (e.g. Pharmacode.frx).
						// Mirrors buildPreparedObject *barcode.BarcodeObject case.
						if !child.Visible() || !e.canPrintHere(child, e.bandRepeated) {
							continue
						}
						var bText string
						if col := child.DataColumn(); col != "" {
							bText = e.evalText("[" + col + "]")
						} else if child.Expression() != "" {
							bText = e.evalText(child.Expression())
						} else {
							bText = e.evalText(child.Text())
						}
						if child.Trim() {
							bText = strings.TrimSpace(bText)
						}
						if bText == "" && !child.HideIfNoData() {
							bText = child.NoDataText()
						}
						if bText == "" && !child.HideIfNoData() && child.Barcode != nil {
							bText = child.Barcode.DefaultValue()
						}
						barcodePO := preview.PreparedObject{
							Name:    child.Name(),
							Kind:    preview.ObjectTypePicture,
							Left:    absLeft + child.Left(),
							Top:     absTop + child.Top(),
							Width:   child.Width(),
							Height:  child.Height(),
							BlobIdx: -1,
							Angle:   child.Angle(),
							Border:  child.Border(),
						}
						if f, ok := child.Fill().(*style.SolidFill); ok && f.Color.A > 0 {
							barcodePO.FillColor = f.Color
						}
						if bText != "" && child.Barcode != nil {
							if err := child.Barcode.Encode(bText); err == nil {
								child.UpdateAutoSize()
								w := int(child.Width())
								h := int(child.Height())
								if w <= 0 {
									w = 200
								}
								if h <= 0 {
									h = 60
								}
								barcodePO.Width = child.Width()
								barcodePO.Height = child.Height()
								if img, err := renderBarcode(child.Barcode, w, h); err == nil && img != nil && e.preparedPages != nil {
									var buf bytes.Buffer
									if encErr := png.Encode(&buf, img); encErr == nil {
										barcodePO.BlobIdx = e.preparedPages.BlobStore.Add("", buf.Bytes())
									}
									barcodePO.IsBarcode = true
									barcodePO.BarcodeModules = barcodeModulesFor(child.Barcode, img, w, h)
								}
							}
						}
						pb.Objects = append(pb.Objects, barcodePO)
					}
				}
			}
		}
	}
}

// autoManualBuild attempts to automatically build a ManualBuild table when the
// FRX specifies a ManualBuildEvent script but no Go callback is registered.
//
// When both FixedRows > 0 and FixedColumns > 0, it delegates to
// autoManualBuildRowFirst which uses a row-first iteration pattern.
//
// Otherwise it supports the standard column-first pattern (FixedColumns > 0):
//   - Prints FixedColumns header columns once.
//   - Detects the data source by scanning the first data column's cells for
//     [DataSourceAlias.Column] expressions.
//   - Iterates the detected data source and prints the data column once per row,
//     evaluating expressions at each row's context.
//   - Prints any remaining trailer columns once.
//
// Returns nil when the pattern cannot be detected or the data source is absent.
func (e *ReportEngine) autoManualBuild(tbl *table.TableObject) *table.TableBase {
	if tbl.ManualBuild != nil || tbl.ManualBuildEvent == "" {
		return nil
	}

	nCols := tbl.ColumnCount()
	fixedCols := tbl.FixedColumns()

	// Handle "datasource columns as table columns" pattern:
	// FixedRows > 0, no FixedColumns, single column template (e.g. "Print DataTable").
	// The C# script iterates datasource.Columns.Count, printing header aliases and
	// data values via repeated PrintRow + PrintColumn(0) calls.
	if tbl.FixedRows() > 0 && fixedCols == 0 && nCols == 1 {
		return e.autoManualBuildDataTable(tbl)
	}

	if nCols < 2 {
		return nil
	}

	// Simple row-first pattern: no FixedColumns, ≥2 rows.
	// C# pattern: PrintRow(0); PrintColumns(); foreach DS: PrintRow(1); PrintColumns()
	// This covers tables like Table2 in Table.frx (Categories with images) and
	// master-detail tables like "Row Datasource, Detail Rows" (FixedRows=1).
	if fixedCols == 0 && tbl.RowCount() >= 2 {
		// Try nested master-detail first (table drives both master + detail loops).
		if built := e.autoManualBuildNestedMasterDetail(tbl); built != nil {
			return built
		}
		if built := e.autoManualBuildSimpleRowFirst(tbl); built != nil {
			return built
		}
		// Fall back to for-loop interpretation (e.g. Multiplication Table with
		// nested integer-range loops and expressions like [x * y]).
		if tbl.FixedRows() == 0 {
			return e.autoManualBuildForLoops(tbl)
		}
		return nil
	}

	if fixedCols <= 0 {
		return nil // only handle column-first pattern
	}

	// When both FixedRows and FixedColumns are set, the table uses a row-first
	// scripted pattern (e.g. Complex Column Headers). Use row-first auto-build.
	if tbl.FixedRows() > 0 {
		return e.autoManualBuildRowFirst(tbl)
	}

	dataColIdx := fixedCols // first non-fixed (data) column

	// Detect data source alias from expressions in the data column.
	dsAlias := ""
	for ri := 0; ri < tbl.RowCount(); ri++ {
		cell := tbl.Cell(ri, dataColIdx)
		if cell != nil {
			if a := tableExtractDSAlias(cell.Text()); a != "" {
				dsAlias = a
				break
			}
		}
	}
	if dsAlias == "" {
		return nil
	}

	dict := e.report.Dictionary()
	if dict == nil {
		return nil
	}
	ds := dict.FindDataSourceByAlias(dsAlias)
	if ds == nil {
		ds = dict.FindDataSourceByName(dsAlias)
	}
	if ds == nil {
		return nil
	}

	if err := ds.Init(); err != nil {
		return nil
	}
	if err := ds.First(); err != nil {
		// Empty data source: fall back to static template.
		return nil
	}

	defer e.report.SetCalcContext(e.report.CalcContext()) // restore the band's row
	h := table.NewTableHelper(tbl)

	// Parse a conditional PageBreak from the script (e.g. "Handle Page Breaks"):
	//   if (GetColumnValue("DS.Field") == "Value") { Table.PageBreak(); }
	pbCond := parseColumnPageBreakCond(e.report.ScriptText, tbl.ManualBuildEvent)

	// Print header columns (0 .. fixedCols-1).
	for i := 0; i < fixedCols; i++ {
		h.PrintColumn(i)
		h.PrintRows() // column-first: PrintRows fills rows for current column
	}

	// Print one data column per data source row.
	dataRowCount := 0
	for !ds.EOF() && !e.stopped() {
		e.report.SetCalcContext(ds)

		// Apply conditional page break before this column (mirrors C# PageBreak() call).
		if pbCond != nil {
			if val, err := e.report.Calc("[" + pbCond.field + "]"); err == nil {
				if str, ok := val.(string); ok && str == pbCond.value {
					h.PageBreak()
				}
			}
		}

		eval := func(text string) string { return e.evalText(text) }
		h.CellTextEval = eval
		// Evaluate PictureObject DataColumn bindings for embedded images.
		// For each PictureObject in the cell, create a NEW PictureObject with
		// the captured image data (since the template's PictureObject is shared).
		h.CellObjectEval = func(cell *table.TableCell) {
			objs := cell.Objects()
			for i, childObj := range objs {
				if pic, ok := childObj.(*object.PictureObject); ok {
					col := pic.DataColumn()
					if col == "" {
						continue
					}
					val, err := e.report.Calc("[" + col + "]")
					if err != nil {
						continue
					}
					s, ok := val.(string)
					if !ok || len(s) == 0 {
						continue
					}
					// Try standard base64 decoding first, then raw (no padding).
					decoded, decErr := base64.StdEncoding.DecodeString(s)
					if decErr != nil {
						decoded, decErr = base64.RawStdEncoding.DecodeString(s)
					}
					if decErr != nil || len(decoded) == 0 {
						continue
					}
					newPic := object.NewPictureObject()
					newPic.SetName(pic.Name())
					newPic.SetLeft(pic.Left())
					newPic.SetTop(pic.Top())
					newPic.SetWidth(pic.Width())
					newPic.SetHeight(pic.Height())
					newPic.SetImageData(decoded)
					cell.ReplaceObject(i, newPic)
				}
			}
		}
		h.PrintColumn(dataColIdx)
		h.PrintRows()
		h.CellTextEval = nil
		h.CellObjectEval = nil
		_ = ds.Next()
		dataRowCount++
	}

	// Print trailer columns (dataColIdx+1 .. nCols-1).
	// Substitute Count(CellName) aggregate with the data row count.
	countStr := fmt.Sprintf("%d", dataRowCount)
	for i := dataColIdx + 1; i < nCols; i++ {
		h.CellTextEval = func(text string) string {
			return countRE.ReplaceAllString(text, countStr)
		}
		h.PrintColumn(i)
		h.PrintRows()
		h.CellTextEval = nil
	}

	return h.Result()
}

// masterDetailInfo describes a master-detail Init() pattern parsed from a C#
// ManualBuild script body. Example C# pattern:
//
//	DataSourceBase parentData = Report.GetDataSource("Categories");
//	DataSourceBase rowData = Report.GetDataSource("Products");
//	rowData.Init(parentData);
type masterDetailInfo struct {
	parentAlias string // parent (master) data source alias, e.g. "Categories"
	childAlias  string // child (detail) data source alias, e.g. "Products"
}

// parseMasterDetailFromScript inspects the C# ManualBuild event handler body
// for the pattern:  childVar.Init(parentVar)  where both variables were
// assigned via Report.GetDataSource("alias").
// Returns nil when the pattern is not found.
func parseMasterDetailFromScript(scriptText, eventName string) *masterDetailInfo {
	if scriptText == "" || eventName == "" {
		return nil
	}
	funcIdx := strings.Index(scriptText, eventName)
	if funcIdx < 0 {
		return nil
	}
	sub := scriptText[funcIdx:]
	bodyStart := strings.Index(sub, "{")
	if bodyStart < 0 {
		return nil
	}
	bodyEnd := -1
	depth := 0
	for i, ch := range sub[bodyStart:] {
		if ch == '{' {
			depth++
		} else if ch == '}' {
			depth--
			if depth == 0 {
				bodyEnd = bodyStart + i + 1
				break
			}
		}
	}
	if bodyEnd < 0 {
		bodyEnd = len(sub)
	}
	body := sub[bodyStart:bodyEnd]

	// Map local variable names → data source aliases.
	// Pattern: Report.GetDataSource("Alias")  assigned to  varName.
	dsRe := regexp.MustCompile(`(\w+)\s*=\s*Report\.GetDataSource\(\s*"([^"]+)"\s*\)`)
	matches := dsRe.FindAllStringSubmatch(body, -1)
	varToAlias := make(map[string]string)
	for _, m := range matches {
		varToAlias[m[1]] = m[2]
	}
	if len(varToAlias) < 2 {
		return nil
	}

	// Detect childVar.Init(parentVar) pattern.
	initRe := regexp.MustCompile(`(\w+)\.Init\(\s*(\w+)\s*\)`)
	initMatch := initRe.FindStringSubmatch(body)
	if initMatch == nil {
		return nil
	}
	childVar := initMatch[1]
	parentVar := initMatch[2]
	childAlias, ok1 := varToAlias[childVar]
	parentAlias, ok2 := varToAlias[parentVar]
	if !ok1 || !ok2 {
		return nil
	}
	return &masterDetailInfo{parentAlias: parentAlias, childAlias: childAlias}
}

// nestedMasterDetailInfo describes a fully parsed nested master-detail ManualBuild
// pattern where the table script drives BOTH the master and detail iteration.
// C# pattern:
//
//	masterData.Init();
//	while (masterData.HasMoreRows) {
//	    PrintRow(0); PrintColumns();  // master rows
//	    detailData.Init(masterData);
//	    PrintRow(3); PrintColumns();  // detail header
//	    while (detailData.HasMoreRows) {
//	        PrintRow(4); PrintColumns();  // detail body
//	        detailData.Next();
//	    }
//	    PrintRow(5); PrintColumns();  // detail footer rows
//	    masterData.Next();
//	}
type nestedMasterDetailInfo struct {
	masterAlias    string // master data source alias, e.g. "Categories"
	detailAlias    string // detail data source alias, e.g. "Products"
	masterRows     []int  // row indices printed before detail (per master row)
	detailHeadRows []int  // detail header rows (before inner loop)
	detailBodyRow  int    // the single row index printed in the inner loop
	detailFootRows []int  // rows printed after the inner loop (per master row)
}

// parseNestedMasterDetailScript parses the ManualBuild event handler for the
// nested master-detail pattern where the table drives both master and detail
// iteration. Returns nil if the pattern is not detected.
func parseNestedMasterDetailScript(scriptText, eventName string) *nestedMasterDetailInfo {
	if scriptText == "" || eventName == "" {
		return nil
	}
	funcIdx := strings.Index(scriptText, eventName)
	if funcIdx < 0 {
		return nil
	}
	sub := scriptText[funcIdx:]
	bodyStart := strings.Index(sub, "{")
	if bodyStart < 0 {
		return nil
	}
	bodyEnd := -1
	depth := 0
	for i, ch := range sub[bodyStart:] {
		if ch == '{' {
			depth++
		} else if ch == '}' {
			depth--
			if depth == 0 {
				bodyEnd = bodyStart + i + 1
				break
			}
		}
	}
	if bodyEnd < 0 {
		bodyEnd = len(sub)
	}
	body := sub[bodyStart:bodyEnd]

	// Map variable names → data source aliases.
	dsRe := regexp.MustCompile(`(\w+)\s*=\s*Report\.GetDataSource\(\s*"([^"]+)"\s*\)`)
	dsMatches := dsRe.FindAllStringSubmatch(body, -1)
	varToAlias := make(map[string]string)
	for _, m := range dsMatches {
		varToAlias[m[1]] = m[2]
	}
	if len(varToAlias) < 2 {
		return nil
	}

	// Detect masterVar.Init() (no args) → master data source.
	// Must also have detailVar.Init(masterVar) → detail data source.
	initNoArgRe := regexp.MustCompile(`(\w+)\.Init\(\s*\)`)
	initWithArgRe := regexp.MustCompile(`(\w+)\.Init\(\s*(\w+)\s*\)`)

	initNoArgMatch := initNoArgRe.FindStringSubmatch(body)
	initWithArgMatch := initWithArgRe.FindStringSubmatch(body)
	if initNoArgMatch == nil || initWithArgMatch == nil {
		return nil
	}

	masterVar := initNoArgMatch[1]
	detailVar := initWithArgMatch[1]
	masterAlias, ok1 := varToAlias[masterVar]
	detailAlias, ok2 := varToAlias[detailVar]
	if !ok1 || !ok2 {
		return nil
	}

	// Confirm: detailVar.Init(masterVar) — the parent arg must be the master.
	if initWithArgMatch[2] != masterVar {
		return nil
	}

	// Find the inner while loop: while (detailVar.HasMoreRows)
	innerLoopRe := regexp.MustCompile(`while\s*\(\s*` + regexp.QuoteMeta(detailVar) + `\.HasMoreRows\s*\)\s*\{`)
	innerLoc := innerLoopRe.FindStringIndex(body)
	if innerLoc == nil {
		return nil
	}

	// Find the outer while loop: while (masterVar.HasMoreRows)
	outerLoopRe := regexp.MustCompile(`while\s*\(\s*` + regexp.QuoteMeta(masterVar) + `\.HasMoreRows\s*\)\s*\{`)
	outerLoc := outerLoopRe.FindStringIndex(body)
	if outerLoc == nil {
		return nil
	}

	// Extract the inner loop body (balanced braces from innerLoc).
	innerBodyStart := strings.Index(body[innerLoc[0]:], "{")
	if innerBodyStart < 0 {
		return nil
	}
	innerBodyStart += innerLoc[0]
	innerBodyEnd := -1
	depth = 0
	for i, ch := range body[innerBodyStart:] {
		if ch == '{' {
			depth++
		} else if ch == '}' {
			depth--
			if depth == 0 {
				innerBodyEnd = innerBodyStart + i + 1
				break
			}
		}
	}
	if innerBodyEnd < 0 {
		return nil
	}
	innerBody := body[innerBodyStart:innerBodyEnd]

	// Extract the outer loop body similarly.
	outerBodyStart := strings.Index(body[outerLoc[0]:], "{")
	if outerBodyStart < 0 {
		return nil
	}
	outerBodyStart += outerLoc[0]
	outerBodyEnd := -1
	depth = 0
	for i, ch := range body[outerBodyStart:] {
		if ch == '{' {
			depth++
		} else if ch == '}' {
			depth--
			if depth == 0 {
				outerBodyEnd = outerBodyStart + i + 1
				break
			}
		}
	}
	if outerBodyEnd < 0 {
		return nil
	}
	outerBody := body[outerBodyStart:outerBodyEnd]

	// Parse PrintRow(N) calls from the outer loop body but NOT inside the inner loop.
	printRowRe := regexp.MustCompile(`\.PrintRow\(\s*(\d+)\s*\)`)

	// Split outer body into: before inner loop, inner loop, after inner loop.
	// Use relative positions within outerBody.
	innerRelStart := innerBodyStart - outerBodyStart
	innerRelEnd := innerBodyEnd - outerBodyStart
	beforeInner := outerBody[:innerRelStart]
	afterInner := outerBody[innerRelEnd:]

	// Find the detailVar.Init(masterVar) call — rows before it are master rows,
	// rows after it (but before inner loop) are detail header rows.
	initCallRe := regexp.MustCompile(regexp.QuoteMeta(detailVar) + `\.Init\(\s*` + regexp.QuoteMeta(masterVar) + `\s*\)`)
	initCallLoc := initCallRe.FindStringIndex(beforeInner)

	var masterRows, detailHeadRows []int
	if initCallLoc != nil {
		// Master rows: PrintRow calls before detailVar.Init
		for _, m := range printRowRe.FindAllStringSubmatch(beforeInner[:initCallLoc[0]], -1) {
			if n, err := strconv.Atoi(m[1]); err == nil {
				masterRows = append(masterRows, n)
			}
		}
		// Detail header rows: PrintRow calls between Init and inner loop
		for _, m := range printRowRe.FindAllStringSubmatch(beforeInner[initCallLoc[1]:], -1) {
			if n, err := strconv.Atoi(m[1]); err == nil {
				detailHeadRows = append(detailHeadRows, n)
			}
		}
	} else {
		// No explicit Init location — all before-inner PrintRows are master rows
		for _, m := range printRowRe.FindAllStringSubmatch(beforeInner, -1) {
			if n, err := strconv.Atoi(m[1]); err == nil {
				masterRows = append(masterRows, n)
			}
		}
	}

	// Detail body row: PrintRow inside the inner loop.
	innerPrintRows := printRowRe.FindAllStringSubmatch(innerBody, -1)
	if len(innerPrintRows) == 0 {
		return nil
	}
	detailBodyRow, err := strconv.Atoi(innerPrintRows[0][1])
	if err != nil {
		return nil
	}

	// Detail footer rows: PrintRow calls after the inner loop.
	var detailFootRows []int
	for _, m := range printRowRe.FindAllStringSubmatch(afterInner, -1) {
		if n, err := strconv.Atoi(m[1]); err == nil {
			detailFootRows = append(detailFootRows, n)
		}
	}

	return &nestedMasterDetailInfo{
		masterAlias:    masterAlias,
		detailAlias:    detailAlias,
		masterRows:     masterRows,
		detailHeadRows: detailHeadRows,
		detailBodyRow:  detailBodyRow,
		detailFootRows: detailFootRows,
	}
}

// columnPageBreakCond holds a parsed conditional PageBreak from a C# ManualBuild
// script: "if GetColumnValue('DS.Field') == 'Value' { Table.PageBreak() }".
type columnPageBreakCond struct {
	field string // dot-qualified column path, e.g. "Employees.FirstName"
	value string // string value to match, e.g. "Janet"
}

// parseColumnPageBreakCond extracts a single conditional PageBreak pattern from
// the ManualBuild event handler body. It matches the C# pattern:
//
//	if (...GetColumnValue("DS.Field")...) == "Value") { ..TableX.PageBreak().. }
//
// Returns nil when the pattern is not found.
func parseColumnPageBreakCond(scriptText, eventName string) *columnPageBreakCond {
	if scriptText == "" || eventName == "" {
		return nil
	}
	funcIdx := strings.Index(scriptText, eventName)
	if funcIdx < 0 {
		return nil
	}
	sub := scriptText[funcIdx:]
	bodyStart := strings.Index(sub, "{")
	if bodyStart < 0 {
		return nil
	}
	// Extract balanced function body.
	depth := 0
	bodyEnd := -1
	for i, ch := range sub[bodyStart:] {
		if ch == '{' {
			depth++
		} else if ch == '}' {
			depth--
			if depth == 0 {
				bodyEnd = bodyStart + i + 1
				break
			}
		}
	}
	if bodyEnd < 0 {
		bodyEnd = len(sub)
	}
	body := sub[bodyStart:bodyEnd]

	// Require a PageBreak() call somewhere in the body.
	if !strings.Contains(body, ".PageBreak()") {
		return nil
	}

	// Match: GetColumnValue("DS.Field")...) == "Value"
	re := regexp.MustCompile(`GetColumnValue\s*\(\s*"([^"]+)"\s*\)[^)]*\)\s*==\s*"([^"]+)"`)
	m := re.FindStringSubmatch(body)
	if m == nil {
		return nil
	}
	return &columnPageBreakCond{field: m[1], value: m[2]}
}

// scriptBuildInfo holds parsed C# ManualBuild script information for driving
// the table build with the exact row and column indices from the script.
type scriptBuildInfo struct {
	dataSources []string // data source names in declaration order
	rowArray    []int    // row template indices (e.g. {0, 1, 2, 2, 2, 2, 3})
	colArray    []int    // column template indices (e.g. {0, 1, 1, 2, 1, 1, 1, 2, 3})
}

// parseManualBuildScript extracts integer arrays and data source names from the
// C# ManualBuild event handler named eventName in scriptText.
// It detects the foreach/PrintRow/PrintColumn pattern and maps arrays to
// their roles. Returns nil if the pattern is not found.
func parseManualBuildScript(scriptText, eventName string) *scriptBuildInfo {
	if scriptText == "" || eventName == "" {
		return nil
	}

	// Find the function body for eventName.
	funcIdx := strings.Index(scriptText, eventName)
	if funcIdx < 0 {
		return nil
	}
	bodyStart := strings.Index(scriptText[funcIdx:], "{")
	if bodyStart < 0 {
		return nil
	}
	bodyStart += funcIdx + 1

	// Find matching closing brace.
	depth := 1
	bodyEnd := bodyStart
	for i := bodyStart; i < len(scriptText) && depth > 0; i++ {
		switch scriptText[i] {
		case '{':
			depth++
		case '}':
			depth--
		}
		bodyEnd = i
	}
	if depth != 0 {
		return nil
	}
	body := scriptText[bodyStart:bodyEnd]

	// Extract data source names: Report.GetDataSource("name").
	dsRe := regexp.MustCompile(`Report\.GetDataSource\(\s*"([^"]+)"\s*\)`)
	dsMatches := dsRe.FindAllStringSubmatch(body, -1)
	var dataSources []string
	for _, m := range dsMatches {
		dataSources = append(dataSources, m[1])
	}

	// Extract integer array declarations: int[] name = new int[] { 0, 1, 2 };
	arrRe := regexp.MustCompile(`int\[\]\s+(\w+)\s*=\s*new\s+int\[\]\s*\{([^}]+)\}`)
	arrMatches := arrRe.FindAllStringSubmatch(body, -1)
	arrays := make(map[string][]int)
	for _, m := range arrMatches {
		name := m[1]
		values := strings.Split(m[2], ",")
		var ints []int
		for _, v := range values {
			v = strings.TrimSpace(v)
			if n, err := strconv.Atoi(v); err == nil {
				ints = append(ints, n)
			}
		}
		if len(ints) > 0 {
			arrays[name] = ints
		}
	}
	if len(arrays) < 2 {
		return nil
	}

	// Map foreach loop variables to array names.
	foreachRe := regexp.MustCompile(`foreach\s*\(\s*int\s+(\w+)\s+in\s+(\w+)\s*\)`)
	foreachMatches := foreachRe.FindAllStringSubmatch(body, -1)
	loopVarToArray := make(map[string]string)
	for _, m := range foreachMatches {
		loopVarToArray[m[1]] = m[2]
	}

	// Determine which array is for rows and which for columns by matching
	// loop variables to PrintRow/PrintColumn calls.
	printRowRe := regexp.MustCompile(`\.PrintRow\((\w+)\)`)
	printColRe := regexp.MustCompile(`\.PrintColumn\((\w+)\)`)

	var rowArrayName, colArrayName string
	if m := printRowRe.FindStringSubmatch(body); m != nil {
		if arr, ok := loopVarToArray[m[1]]; ok {
			rowArrayName = arr
		}
	}
	if m := printColRe.FindStringSubmatch(body); m != nil {
		if arr, ok := loopVarToArray[m[1]]; ok {
			colArrayName = arr
		}
	}

	rowArr, rowOK := arrays[rowArrayName]
	colArr, colOK := arrays[colArrayName]
	if !rowOK || !colOK {
		return nil
	}

	return &scriptBuildInfo{
		dataSources: dataSources,
		rowArray:    rowArr,
		colArray:    colArr,
	}
}

// autoManualBuildSimpleRowFirst handles the simple row-first ManualBuild pattern
// for tables with no FixedRows and no FixedColumns:
//
//	PrintRow(0); PrintColumns()                 // header row once
//	for each DS row: PrintRow(1); PrintColumns() // data row per record
//
// This covers tables like Table2 in Table.frx (Categories rows with images).
// Mirrors the C# ManualBuild script pattern for row-first tables without fixed axes.
func (e *ReportEngine) autoManualBuildSimpleRowFirst(tbl *table.TableObject) *table.TableBase {
	nRows := tbl.RowCount()
	nCols := tbl.ColumnCount()
	if nRows < 2 || nCols < 1 {
		return nil
	}

	// Save the current CalcContext so we can restore it after the table build.
	// The parent DataBand sets CalcContext to its own data source (e.g. Categories)
	// before rendering band objects. The table iteration below temporarily changes
	// it to the detail data source; we must restore it so subsequent band objects
	// (e.g. TextObjects with [Categories.CategoryName]) still evaluate correctly.
	savedCalcCtx := e.report.CalcContext()

	// Detect DS alias from row 1 cells — text expressions or PictureObject DataColumn.
	dsAlias := ""
	for ci := 0; ci < nCols && dsAlias == ""; ci++ {
		cell := tbl.Cell(1, ci)
		if cell == nil {
			continue
		}
		if a := tableExtractDSAlias(cell.Text()); a != "" {
			dsAlias = a
			break
		}
		// Also check embedded PictureObjects whose DataColumn contains "DS.Field".
		for _, childObj := range cell.Objects() {
			if pic, ok := childObj.(*object.PictureObject); ok {
				col := pic.DataColumn()
				if idx := strings.Index(col, "."); idx > 0 {
					dsAlias = col[:idx]
				}
			}
		}
	}
	if dsAlias == "" {
		return nil
	}

	dict := e.report.Dictionary()
	if dict == nil {
		return nil
	}
	ds := dict.FindDataSourceByAlias(dsAlias)
	if ds == nil {
		ds = dict.FindDataSourceByName(dsAlias)
	}
	if ds == nil {
		return nil
	}

	// Check for master-detail Init(parentData) pattern in the script.
	// When detected, wrap the child DS in a FilteredDataSource that only
	// exposes rows matching the current parent row's join-key values.
	// C# ref: DataSourceBase.Init(DataSourceBase parentDS) filters via
	// the registered Relation between parent and child data sources.
	var iterDS data.DataSource = ds
	mdInfo := parseMasterDetailFromScript(e.report.ScriptText, tbl.ManualBuildEvent)
	if mdInfo != nil && strings.EqualFold(mdInfo.childAlias, dsAlias) {
		parentDS := dict.FindDataSourceByAlias(mdInfo.parentAlias)
		if parentDS == nil {
			parentDS = dict.FindDataSourceByName(mdInfo.parentAlias)
		}
		if parentDS != nil {
			rel := data.FindRelation(dict, parentDS, ds)
			if rel != nil && rel.Enabled && len(rel.ParentColumns) > 0 {
				parentVals := make([]string, len(rel.ParentColumns))
				for i, col := range rel.ParentColumns {
					v, _ := parentDS.GetValue(col)
					parentVals[i] = fmt.Sprintf("%v", v)
				}
				filtered, err := data.NewFilteredDataSource(ds, rel.ChildColumns, parentVals)
				if err == nil {
					iterDS = filtered
				}
			}
		}
	}

	if err := iterDS.Init(); err != nil {
		return nil
	}
	if err := iterDS.First(); err != nil {
		return nil
	}

	h := table.NewTableHelper(tbl)

	// Skip aggregate expressions during initial text evaluation — they'll be
	// resolved in a second pass after the full result table is built.
	// Mirrors the approach used in autoManualBuildRowFirst.
	isAggregate := func(text string) bool {
		return strings.Contains(text, "Sum(") || strings.Contains(text, "Min(") ||
			strings.Contains(text, "Max(") || strings.Contains(text, "Avg(") ||
			strings.Contains(text, "Count(")
	}

	// evalCellSkipAgg evaluates text with format but preserves aggregate expressions.
	evalCellSkipAgg := func(cell *table.TableCell) string {
		text := cell.Text()
		if isAggregate(text) {
			return text // preserve raw [Sum(CellN)] for second pass
		}
		text, _ = e.evalTextObject(&cell.TextObject)
		return text
	}

	objectEval := func(cell *table.TableCell) {
		objs := cell.Objects()
		for i, childObj := range objs {
			if pic, ok := childObj.(*object.PictureObject); ok {
				col := pic.DataColumn()
				if col == "" {
					continue
				}
				val, err := e.report.Calc("[" + col + "]")
				if err != nil {
					continue
				}
				s, ok2 := val.(string)
				if !ok2 || len(s) == 0 {
					continue
				}
				decoded, decErr := base64.StdEncoding.DecodeString(s)
				if decErr != nil {
					decoded, decErr = base64.RawStdEncoding.DecodeString(s)
				}
				if decErr != nil || len(decoded) == 0 {
					continue
				}
				newPic := object.NewPictureObject()
				newPic.SetName(pic.Name())
				newPic.SetLeft(pic.Left())
				newPic.SetTop(pic.Top())
				newPic.SetWidth(pic.Width())
				newPic.SetHeight(pic.Height())
				newPic.SetImageData(decoded)
				cell.ReplaceObject(i, newPic)
			}
		}
	}

	// Print header row (row 0) once — no data binding needed.
	h.PrintRow(0)
	h.PrintColumns()

	// Print data row (row 1) for each DS record.
	for !iterDS.EOF() && !e.stopped() {
		e.report.SetCalcContext(iterDS)
		h.CellTextCellEval = evalCellSkipAgg
		h.CellObjectEval = objectEval
		h.PrintRow(1)
		h.PrintColumns()
		h.CellTextCellEval = nil
		h.CellObjectEval = nil
		_ = iterDS.Next()
	}

	// Print any remaining template rows (row 2+) as footer rows.
	// Mirrors autoManualBuildRowFirst footer handling (TableHelper.cs).
	// Footer rows typically contain aggregates like [Sum(CellN)] and
	// static text like "Total:".
	e.report.SetCalcContext(nil)
	for ri := 2; ri < nRows; ri++ {
		h.CellTextCellEval = evalCellSkipAgg
		h.PrintRow(ri)
		h.PrintColumns()
		h.CellTextCellEval = nil
	}

	result := h.Result()

	// Second pass: evaluate table aggregate expressions like [Sum(Cell8)].
	e.evaluateTableAggregates(tbl, result)

	// Restore the CalcContext so subsequent band objects evaluate with the
	// parent DataBand's data source (e.g. [Categories.CategoryName]).
	e.report.SetCalcContext(savedCalcCtx)

	return result
}

// autoManualBuildNestedMasterDetail handles the nested master-detail ManualBuild
// pattern where the TABLE ITSELF drives both master and detail iteration.
// The C# script iterates the master DS, printing master header rows for each
// master row, then iterates the filtered detail DS, printing detail rows.
//
// This differs from autoManualBuildSimpleRowFirst which handles tables where
// the DataBand drives the master iteration and the table only does detail.
//
// C# ref: "Row Datasource, Master-Detail.frx" ManualBuild script.
func (e *ReportEngine) autoManualBuildNestedMasterDetail(tbl *table.TableObject) *table.TableBase {
	info := parseNestedMasterDetailScript(e.report.ScriptText, tbl.ManualBuildEvent)
	if info == nil {
		return nil
	}

	dict := e.report.Dictionary()
	if dict == nil {
		return nil
	}

	masterDS := dict.FindDataSourceByAlias(info.masterAlias)
	if masterDS == nil {
		masterDS = dict.FindDataSourceByName(info.masterAlias)
	}
	if masterDS == nil {
		return nil
	}

	detailDS := dict.FindDataSourceByAlias(info.detailAlias)
	if detailDS == nil {
		detailDS = dict.FindDataSourceByName(info.detailAlias)
	}
	if detailDS == nil {
		return nil
	}

	// Find the relation between master and detail for filtering.
	rel := data.FindRelation(dict, masterDS, detailDS)

	if err := masterDS.Init(); err != nil {
		return nil
	}
	if err := masterDS.First(); err != nil {
		return nil
	}

	savedCalcCtx := e.report.CalcContext()
	h := table.NewTableHelper(tbl)

	isAggregate := func(text string) bool {
		return strings.Contains(text, "Sum(") || strings.Contains(text, "Min(") ||
			strings.Contains(text, "Max(") || strings.Contains(text, "Avg(") ||
			strings.Contains(text, "Count(")
	}
	evalCellSkipAgg := func(cell *table.TableCell) string {
		text := cell.Text()
		if isAggregate(text) {
			return text
		}
		text, _ = e.evalTextObject(&cell.TextObject)
		return text
	}

	// Iterate master rows.
	for !masterDS.EOF() && !e.stopped() {
		e.report.SetCalcContext(masterDS)

		// Print master rows (e.g. category name, description, spacer).
		h.CellTextCellEval = evalCellSkipAgg
		for _, ri := range info.masterRows {
			h.PrintRow(ri)
			h.PrintColumns()
		}
		h.CellTextCellEval = nil

		// Init detail DS with master-detail filtering.
		var detailIterDS data.DataSource = detailDS
		if rel != nil && rel.Enabled && len(rel.ParentColumns) > 0 {
			parentVals := make([]string, len(rel.ParentColumns))
			for i, col := range rel.ParentColumns {
				v, _ := masterDS.GetValue(col)
				parentVals[i] = fmt.Sprintf("%v", v)
			}
			filtered, err := data.NewFilteredDataSource(detailDS, rel.ChildColumns, parentVals)
			if err == nil {
				detailIterDS = filtered
			}
		}
		_ = detailIterDS.Init()
		_ = detailIterDS.First()

		// Print detail header rows.
		for _, ri := range info.detailHeadRows {
			h.PrintRow(ri)
			h.PrintColumns()
		}

		// Print detail body rows.
		for !detailIterDS.EOF() && !e.stopped() {
			e.report.SetCalcContext(detailIterDS)
			h.CellTextCellEval = evalCellSkipAgg
			h.PrintRow(info.detailBodyRow)
			h.PrintColumns()
			h.CellTextCellEval = nil
			_ = detailIterDS.Next()
		}

		// Print detail footer rows (back to master context for aggregates).
		e.report.SetCalcContext(masterDS)
		h.CellTextCellEval = evalCellSkipAgg
		for _, ri := range info.detailFootRows {
			h.PrintRow(ri)
			h.PrintColumns()
		}
		h.CellTextCellEval = nil

		_ = masterDS.Next()
	}

	result := h.Result()

	// Second pass: evaluate table aggregate expressions like [Sum(Cell8)].
	e.evaluateTableAggregates(tbl, result)

	e.report.SetCalcContext(savedCalcCtx)

	return result
}

// parsedForItemKind identifies the type of item in a parsed C# for-loop body.
type parsedForItemKind int

const (
	parsedForPrintRow    parsedForItemKind = iota // PrintRow(index or var)
	parsedForPrintCol                             // PrintColumn(literal)
	parsedForNestedLoop                           // Nested for-loop
)

// parsedForItem is one statement in a C# for-loop body.
type parsedForItem struct {
	kind       parsedForItemKind
	argLit     int    // literal index for PrintRow/PrintColumn; -1 when argVar is set
	argVar     string // loop variable name for PrintRow (e.g. "y"); empty for literals
	nestedLoop *parsedForLoop
}

// parsedForLoop is a C# for-loop with a simple integer range and body items.
type parsedForLoop struct {
	varName string
	start   int
	end     int // inclusive upper bound
	body    []parsedForItem
}

// csharpForLoopRe matches: for (var = start; var </<= end; var++)
var csharpForLoopRe = regexp.MustCompile(`for\s*\(\s*(\w+)\s*=\s*(\d+)\s*;\s*\w+\s*(<=|<)\s*(\d+)\s*;\s*\w+\+\+\s*\)`)

// csharpPrintRowLoopRe matches: PrintRow(expr) where expr is an identifier or literal.
var csharpPrintRowLoopRe = regexp.MustCompile(`\bPrintRow\s*\(\s*(\w+)\s*\)`)

// csharpPrintColLoopRe matches: PrintColumn(intLiteral).
var csharpPrintColLoopRe = regexp.MustCompile(`\bPrintColumn\s*\(\s*(\d+)\s*\)`)

// forLoopBraceClose returns the index of the '}' matching the opening '{' whose
// content begins at start (i.e. body[start-1] == '{'). Returns -1 if unmatched.
func forLoopBraceClose(body string, start int) int {
	depth := 1
	for i := start; i < len(body); i++ {
		switch body[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// parseCSharpForLoops extracts top-level for-loops with simple integer ranges
// from the named event handler in the C# script text.
func parseCSharpForLoops(scriptText, eventName string) []*parsedForLoop {
	if scriptText == "" || eventName == "" {
		return nil
	}
	funcIdx := strings.Index(scriptText, eventName)
	if funcIdx < 0 {
		return nil
	}
	braceRel := strings.Index(scriptText[funcIdx:], "{")
	if braceRel < 0 {
		return nil
	}
	bodyStart := funcIdx + braceRel + 1
	bodyEnd := forLoopBraceClose(scriptText, bodyStart)
	if bodyEnd < 0 {
		return nil
	}
	return parseCSharpForLoopBody(scriptText[bodyStart:bodyEnd])
}

// parseCSharpForLoopBody parses all top-level for-loops in a C# code block.
func parseCSharpForLoopBody(body string) []*parsedForLoop {
	var loops []*parsedForLoop
	offset := 0
	for offset < len(body) {
		sub := body[offset:]
		loc := csharpForLoopRe.FindStringIndex(sub)
		if loc == nil {
			break
		}
		m := csharpForLoopRe.FindStringSubmatch(sub)
		varName := m[1]
		startVal, _ := strconv.Atoi(m[2])
		cmp := m[3]
		endVal, _ := strconv.Atoi(m[4])
		if cmp == "<" {
			endVal--
		}
		absEnd := offset + loc[1]
		braceRel := strings.Index(body[absEnd:], "{")
		if braceRel < 0 {
			offset = absEnd
			continue
		}
		braceStart := absEnd + braceRel + 1
		braceEnd := forLoopBraceClose(body, braceStart)
		if braceEnd < 0 {
			offset = absEnd
			continue
		}
		items := parseCSharpBodyItems(body[braceStart:braceEnd])
		loops = append(loops, &parsedForLoop{
			varName: varName,
			start:   startVal,
			end:     endVal,
			body:    items,
		})
		offset = braceEnd + 1
	}
	return loops
}

// parseCSharpBodyItems returns PrintRow, PrintColumn, and nested for-loop items
// from a C# for-loop body, in source order, not descending into nested loop bodies.
func parseCSharpBodyItems(body string) []parsedForItem {
	var items []parsedForItem
	offset := 0
	for offset < len(body) {
		sub := body[offset:]
		prLoc := csharpPrintRowLoopRe.FindStringIndex(sub)
		pcLoc := csharpPrintColLoopRe.FindStringIndex(sub)
		forLoc := csharpForLoopRe.FindStringIndex(sub)

		// Determine which match comes first.
		first := len(sub)
		if prLoc != nil && prLoc[0] < first {
			first = prLoc[0]
		}
		if pcLoc != nil && pcLoc[0] < first {
			first = pcLoc[0]
		}
		if forLoc != nil && forLoc[0] < first {
			first = forLoc[0]
		}
		if first == len(sub) {
			break
		}

		if forLoc != nil && forLoc[0] == first {
			// Nested for-loop: consume it entirely (body items parsed recursively).
			m := csharpForLoopRe.FindStringSubmatch(sub)
			varName := m[1]
			startVal, _ := strconv.Atoi(m[2])
			cmp := m[3]
			endVal, _ := strconv.Atoi(m[4])
			if cmp == "<" {
				endVal--
			}
			absEnd := offset + forLoc[1]
			braceRel := strings.Index(body[absEnd:], "{")
			if braceRel < 0 {
				offset = absEnd
				continue
			}
			braceStart := absEnd + braceRel + 1
			braceEnd := forLoopBraceClose(body, braceStart)
			if braceEnd < 0 {
				offset = absEnd
				continue
			}
			innerItems := parseCSharpBodyItems(body[braceStart:braceEnd])
			items = append(items, parsedForItem{
				kind: parsedForNestedLoop,
				nestedLoop: &parsedForLoop{
					varName: varName,
					start:   startVal,
					end:     endVal,
					body:    innerItems,
				},
			})
			offset = braceEnd + 1
			continue
		}

		if prLoc != nil && prLoc[0] == first {
			m := csharpPrintRowLoopRe.FindStringSubmatch(sub)
			argStr := m[1]
			item := parsedForItem{kind: parsedForPrintRow}
			if argLit, err := strconv.Atoi(argStr); err == nil {
				item.argLit = argLit
			} else {
				item.argVar = argStr
				item.argLit = -1
			}
			items = append(items, item)
			offset += prLoc[1]
			continue
		}

		if pcLoc != nil && pcLoc[0] == first {
			m := csharpPrintColLoopRe.FindStringSubmatch(sub)
			argLit, _ := strconv.Atoi(m[1])
			items = append(items, parsedForItem{kind: parsedForPrintCol, argLit: argLit})
			offset += pcLoc[1]
			continue
		}

		offset++ // safety: avoid infinite loop
	}
	return items
}

// autoManualBuildForLoops handles ManualBuild tables driven by nested C# for-loops
// with simple integer ranges. This covers reports like "Multiplication Table" where
// the script sets variables (x, y) as loop counters and cells reference them via
// expressions like [x], [y], [x * y].
//
// C# pattern example (Multiplication Table):
//
//	for (y = 0; y < 2; y++) { Table1.PrintRow(y); Table1.PrintColumn(0); for (x=1; x<=10; x++) { Table1.PrintColumn(1); } }
//	for (y = 1; y <= 10; y++) { Table1.PrintRow(2); Table1.PrintColumn(0); for (x=1; x<=10; x++) { Table1.PrintColumn(1); } }
//
// Returns nil when no suitable for-loop pattern is found.
func (e *ReportEngine) autoManualBuildForLoops(tbl *table.TableObject) *table.TableBase {
	loops := parseCSharpForLoops(e.report.ScriptText, tbl.ManualBuildEvent)
	if len(loops) == 0 {
		return nil
	}

	// Verify that at least one body contains both PrintRow and PrintColumn.
	hasPrintRow, hasPrintCol := false, false
	var scanItems func(items []parsedForItem)
	scanItems = func(items []parsedForItem) {
		for _, item := range items {
			switch item.kind {
			case parsedForPrintRow:
				hasPrintRow = true
			case parsedForPrintCol:
				hasPrintCol = true
			case parsedForNestedLoop:
				scanItems(item.nestedLoop.body)
			}
		}
	}
	for _, loop := range loops {
		scanItems(loop.body)
	}
	if !hasPrintRow || !hasPrintCol {
		return nil
	}

	h := table.NewTableHelper(tbl)
	loopVars := make(map[string]int)

	var executeItems func(items []parsedForItem)
	executeItems = func(items []parsedForItem) {
		for _, item := range items {
			switch item.kind {
			case parsedForPrintRow:
				rowIdx := item.argLit
				if item.argVar != "" {
					rowIdx = loopVars[item.argVar]
				}
				h.PrintRow(rowIdx)
			case parsedForPrintCol:
				h.CellTextEval = func(text string) string { return e.evalText(text) }
				h.PrintColumn(item.argLit)
				h.CellTextEval = nil
			case parsedForNestedLoop:
				nl := item.nestedLoop
				for i := nl.start; i <= nl.end; i++ {
					loopVars[nl.varName] = i
					e.report.SetExtraCalcVar(nl.varName, i)
					executeItems(nl.body)
				}
			}
		}
	}

	for _, loop := range loops {
		for i := loop.start; i <= loop.end; i++ {
			loopVars[loop.varName] = i
			e.report.SetExtraCalcVar(loop.varName, i)
			executeItems(loop.body)
		}
	}

	// Remove injected loop variables from the expression environment.
	for k := range loopVars {
		e.report.SetExtraCalcVar(k, nil)
	}

	return h.Result()
}

// autoManualBuildRowFirst handles ManualBuild tables that have both FixedRows > 0
// and FixedColumns > 0. It first tries to parse the C# ManualBuild script for
// exact row/column indices. If parsing succeeds, it drives the table build with
// those indices. Otherwise, it falls back to a heuristic approach.
//
// After building the result table, it evaluates table aggregate expressions
// ([Sum(CellName)], etc.) using the C# algorithm of scanning the result table.
//
// Mirrors C# TableObject.SaveState → OnManualBuild → TableHelper CopyCells
// (TableObject.cs, TableHelper.cs, TableBase.cs GetAggregateCells/Sum).
func (e *ReportEngine) autoManualBuildRowFirst(tbl *table.TableObject) *table.TableBase {
	fixedRows := tbl.FixedRows()
	fixedCols := tbl.FixedColumns()
	nRows := tbl.RowCount()
	nCols := tbl.ColumnCount()

	if fixedRows <= 0 || fixedCols <= 0 || nRows < 2 || nCols < 1 {
		return nil
	}

	// Try to parse the C# script for exact row/column indices.
	scriptInfo := parseManualBuildScript(e.report.ScriptText, tbl.ManualBuildEvent)

	// Detect data sources from the table cells.
	rowDsAlias := ""
	dataRowIdx := -1
	fixedColIdx := fixedCols - 1
	for ri := fixedRows; ri < nRows-1; ri++ {
		cell := tbl.Cell(ri, fixedColIdx)
		if cell != nil {
			if a := tableExtractDSAlias(cell.Text()); a != "" {
				rowDsAlias = a
				dataRowIdx = ri
				break
			}
		}
	}
	if dataRowIdx < 0 {
		return nil
	}

	colDsAlias := ""
	if fixedCols < nCols {
		for ri := 0; ri < nRows; ri++ {
			cell := tbl.Cell(ri, fixedCols)
			if cell != nil {
				if a := tableExtractDSAlias(cell.Text()); a != "" && a != rowDsAlias {
					colDsAlias = a
					break
				}
			}
		}
	}

	dict := e.report.Dictionary()
	if dict == nil {
		return nil
	}

	rowDS := dict.FindDataSourceByAlias(rowDsAlias)
	if rowDS == nil {
		rowDS = dict.FindDataSourceByName(rowDsAlias)
	}
	if rowDS == nil {
		return nil
	}

	colDS := dict.FindDataSourceByAlias(colDsAlias)
	if colDS == nil && colDsAlias != "" {
		colDS = dict.FindDataSourceByName(colDsAlias)
	}

	if err := rowDS.Init(); err != nil {
		return nil
	}
	if err := rowDS.First(); err != nil {
		return nil
	}
	if colDS != nil {
		if err := colDS.Init(); err != nil {
			colDS = nil
		} else if err := colDS.First(); err != nil {
			colDS = nil
		}
	}

	defer e.report.SetCalcContext(e.report.CalcContext()) // restore the band's row
	h := table.NewTableHelper(tbl)

	advanceBoth := func() {
		_ = rowDS.Next()
		if colDS != nil {
			_ = colDS.Next()
		}
	}

	evalWithBothDS := func(text string) string {
		e.report.SetCalcContext(rowDS)
		result := e.evalText(text)
		if colDS != nil && strings.Contains(result, "[") {
			e.report.SetCalcContext(colDS)
			result = e.evalText(text)
		}
		return result
	}

	evalWithColDS := func(text string) string {
		if colDS != nil {
			e.report.SetCalcContext(colDS)
		}
		return e.evalText(text)
	}

	// Skip aggregate expressions during initial text evaluation — they'll be
	// resolved in a second pass after the full result table is built.
	skipAggregates := func(text string) bool {
		return strings.Contains(text, "Sum(") || strings.Contains(text, "Min(") ||
			strings.Contains(text, "Max(") || strings.Contains(text, "Avg(") ||
			strings.Contains(text, "Count(")
	}

	evalWithBothDSSkipAgg := func(text string) string {
		if skipAggregates(text) {
			return text // preserve raw [Sum(Cell12)] for second pass
		}
		return evalWithBothDS(text)
	}

	evalWithColDSSkipAgg := func(text string) string {
		if skipAggregates(text) {
			return text
		}
		return evalWithColDS(text)
	}

	if scriptInfo != nil && len(scriptInfo.rowArray) > 0 && len(scriptInfo.colArray) > 0 {
		// ── Script-driven build: use exact row/column indices from C# script ──
		for _, ri := range scriptInfo.rowArray {
			if ri < dataRowIdx {
				// Header row — evaluate using column DS.
				h.CellTextEval = evalWithColDSSkipAgg
			} else if ri == dataRowIdx {
				// Data row — evaluate using both DSes.
				h.CellTextEval = evalWithBothDSSkipAgg
			} else {
				// Footer row — evaluate using both DSes (for unevaluated cells).
				h.CellTextEval = evalWithBothDSSkipAgg
			}
			h.PrintRow(ri)
			for _, ci := range scriptInfo.colArray {
				h.PrintColumn(ci)
			}
			h.CellTextEval = nil
			advanceBoth()
		}
	} else {
		// ── Heuristic build: iterate data source rows ──
		for ri := 0; ri < dataRowIdx; ri++ {
			h.CellTextEval = evalWithColDSSkipAgg
			h.PrintRow(ri)
			for ci := 0; ci < nCols; ci++ {
				h.PrintColumn(ci)
			}
			h.CellTextEval = nil
			advanceBoth()
		}

		for !rowDS.EOF() && !e.stopped() {
			h.CellTextEval = evalWithBothDSSkipAgg
			h.PrintRow(dataRowIdx)
			for ci := 0; ci < nCols; ci++ {
				h.PrintColumn(ci)
			}
			h.CellTextEval = nil
			advanceBoth()
		}

		e.report.SetCalcContext(nil)
		for ri := dataRowIdx + 1; ri < nRows; ri++ {
			h.CellTextEval = evalWithBothDSSkipAgg
			h.PrintRow(ri)
			for ci := 0; ci < nCols; ci++ {
				h.PrintColumn(ci)
			}
			h.CellTextEval = nil
		}
	}

	result := h.Result()

	// ── Second pass: evaluate table aggregate expressions ──
	// Mirrors C# TableBase.Sum / GetAggregateCells (TableBase.cs lines 1191-1265).
	e.evaluateTableAggregates(tbl, result)

	return result
}

// autoManualBuildDataTable handles the "datasource columns become table columns" pattern.
//
// Detection criteria:
//   - FixedRows > 0, FixedColumns == 0, single column template (nCols == 1)
//   - Script body contains "Columns.Count" (column-iteration indicator)
//   - Script body references a datasource via Report.GetDataSource("X")
//
// The C# ManualBuild handler for this pattern:
//  1. Calls PrintRow(headerIdx) once, then PrintColumn(0) per datasource column
//     with cell text = column alias (header row)
//  2. For each data row: calls PrintRow(dataIdx) then PrintColumn(0) per column
//     with cell text = column value
//
// Example: "Print DataTable" FastReport demo report.
// Mirrors C# ManualBuild script behavior using TableHelper row-first + column-expansion.
func (e *ReportEngine) autoManualBuildDataTable(tbl *table.TableObject) *table.TableBase {
	if tbl.RowCount() < 2 {
		return nil
	}

	// Extract the script function body for the ManualBuildEvent.
	scriptText := e.report.ScriptText
	eventName := tbl.ManualBuildEvent
	if scriptText == "" || eventName == "" {
		return nil
	}
	funcIdx := strings.Index(scriptText, eventName)
	if funcIdx < 0 {
		return nil
	}
	bodyStart := strings.Index(scriptText[funcIdx:], "{")
	if bodyStart < 0 {
		return nil
	}
	bodyStart += funcIdx + 1
	depth := 1
	bodyEnd := bodyStart
	for i := bodyStart; i < len(scriptText) && depth > 0; i++ {
		switch scriptText[i] {
		case '{':
			depth++
		case '}':
			depth--
		}
		bodyEnd = i
	}
	body := scriptText[bodyStart:bodyEnd]

	// Must contain "Columns.Count" to confirm column-iteration pattern.
	if !strings.Contains(body, "Columns.Count") {
		return nil
	}

	// Extract datasource alias from Report.GetDataSource("X").
	dsRe := regexp.MustCompile(`Report\.GetDataSource\(\s*"([^"]+)"\s*\)`)
	dsMatches := dsRe.FindAllStringSubmatch(body, -1)
	if len(dsMatches) == 0 {
		return nil
	}
	dsAlias := dsMatches[0][1]

	dict := e.report.Dictionary()
	if dict == nil {
		return nil
	}
	ds := dict.FindDataSourceByAlias(dsAlias)
	if ds == nil {
		ds = dict.FindDataSourceByName(dsAlias)
	}
	if ds == nil {
		return nil
	}

	// Columns() is not in the DataSource interface; use structural assertion.
	type hasColumns interface{ Columns() []data.Column }
	colProvider, ok := ds.(hasColumns)
	if !ok {
		return nil
	}

	if err := ds.Init(); err != nil {
		return nil
	}

	cols := colProvider.Columns()
	if len(cols) == 0 {
		return nil
	}

	defer e.report.SetCalcContext(e.report.CalcContext()) // restore the band's row
	h := table.NewTableHelper(tbl)

	// Determine header vs data row indices from FixedRows.
	fixedRows := tbl.FixedRows()
	dataRowIdx := fixedRows // template row index for data rows

	// Print header rows: once per fixed-row template, one column per datasource column.
	// Cell text = datasource column alias.
	for ri := 0; ri < fixedRows; ri++ {
		h.PrintRow(ri)
		for _, col := range cols {
			alias := col.Alias
			if alias == "" {
				alias = col.Name
			}
			capturedAlias := alias
			h.CellTextEval = func(_ string) string { return capturedAlias }
			h.PrintColumn(0)
			h.CellTextEval = nil
		}
	}

	// Print data rows: one per datasource row, one column per datasource column.
	// Cell text = datasource column value for current row.
	if err := ds.First(); err != nil {
		// Empty datasource — return header-only table.
		return h.Result()
	}

	for !ds.EOF() && !e.stopped() {
		e.report.SetCalcContext(ds)
		h.PrintRow(dataRowIdx)
		for _, col := range cols {
			colName := col.Name
			val, _ := ds.GetValue(colName)
			valStr := ""
			if val != nil {
				valStr = fmt.Sprint(val)
			}
			capturedVal := valStr
			h.CellTextEval = func(_ string) string { return capturedVal }
			h.PrintColumn(0)
			h.CellTextEval = nil
		}
		if err := ds.Next(); err != nil {
			break
		}
	}

	result := h.Result()

	// Replicate the C# AfterCalcBounds fit-to-page pattern: when the ManualBuild
	// script subscribes to ResultTable.AfterCalcBounds (detectable as the literal
	// "AfterCalcBounds" appearing in the function body), the intent is to scale all
	// column widths proportionally so the table fits within the page width.
	// C# ref: ResultTable_AfterCalcBounds handler — computes
	// ratio = pageWidth / tableWidth, sets each column.AutoSize = false, scales
	// column.Width *= ratio, then calls resultTable.CalcHeight().
	if strings.Contains(body, "AfterCalcBounds") && e.pageWidth > 0 {
		result.CalcWidth()
		tableW := result.Width()
		if tableW > e.pageWidth {
			ratio := e.pageWidth / tableW
			for ci, col := range result.Columns() {
				col.SetAutoSize(false)
				newW := col.Width() * ratio
				col.SetWidth(newW)
				// Sync each cell's width to the new column width so CalcHeight
				// uses the correct available width for word-wrap height calculation.
				// C# cells derive their width from the column at measure time;
				// Go cells have independent widths that must be updated explicitly.
				for ri := 0; ri < result.RowCount(); ri++ {
					if cell := result.Cell(ri, ci); cell != nil {
						cell.SetWidth(newW)
					}
				}
			}
			result.CalcHeight()
		}
	}

	return result
}

// evaluateTableAggregates scans the result table for cells containing aggregate
// expressions like [Sum(CellName)] and evaluates them by collecting values from
// matching cells in the result table.
//
// This mirrors the C# algorithm in TableBase.GetAggregateCells which scans
// left and up from the printing cell, stopping at row/column group boundaries,
// and collects cells whose OriginalCell matches the named template cell.
func (e *ReportEngine) evaluateTableAggregates(tpl *table.TableObject, result *table.TableBase) {
	aggRe := regexp.MustCompile(`^\[(Sum|Min|Max|Avg|Count)\((\w+)\)\]$`)

	for ry := 0; ry < result.RowCount(); ry++ {
		for rx := 0; rx < result.ColumnCount(); rx++ {
			cell := result.Cell(ry, rx)
			if cell == nil {
				continue
			}
			m := aggRe.FindStringSubmatch(cell.Text())
			if m == nil {
				continue
			}
			fn := m[1]
			targetCellName := m[2]

			// Find the template cell address for the target.
			targetTemplateCol, targetTemplateRow := -1, -1
			for tr := 0; tr < tpl.RowCount(); tr++ {
				for tc := 0; tc < tpl.ColumnCount(); tc++ {
					c := tpl.Cell(tr, tc)
					if c != nil && c.Name() == targetCellName {
						targetTemplateCol = tc
						targetTemplateRow = tr
					}
				}
			}
			if targetTemplateCol < 0 {
				continue
			}

			// Determine grouping boundaries (C# sameRow/sameColumn logic).
			// The result row/column at (rx, ry) tracks which template row/column
			// it came from. sameRow/sameColumn compares the printing cell's template
			// origin to the aggregate cell's template origin.
			startRow := result.Row(ry)
			startCol := result.Column(rx)
			if startRow == nil || startCol == nil {
				continue
			}
			sameRow := startRow.OriginalIndex() == targetTemplateRow
			sameCol := startCol.OriginalIndex() == targetTemplateCol

			// Collect matching cell values scanning left and up.
			var values []float64
			for y := ry; y >= 0; y-- {
				rr := result.Row(y)
				if rr == nil {
					break
				}
				if y != ry && rr.OriginalIndex() == startRow.OriginalIndex() {
					break // hit same template row group boundary
				}

				for x := rx; x >= 0; x-- {
					rc := result.Column(x)
					if rc == nil {
						break
					}
					if x != rx && rc.OriginalIndex() == startCol.OriginalIndex() {
						break // hit same template column group boundary
					}

					c := result.Cell(y, x)
					if c != nil && c.OriginalCellName() == targetCellName {
						if v, err := strconv.ParseFloat(strings.TrimSpace(c.Text()), 64); err == nil {
							values = append(values, v)
						}
					}

					if sameCol {
						break // only scan current column
					}
				}

				if sameRow {
					break // only scan current row
				}
			}

			// Compute the aggregate.
			var resultVal float64
			switch fn {
			case "Sum":
				for _, v := range values {
					resultVal += v
				}
			case "Min":
				if len(values) > 0 {
					resultVal = values[0]
					for _, v := range values[1:] {
						if v < resultVal {
							resultVal = v
						}
					}
				}
			case "Max":
				if len(values) > 0 {
					resultVal = values[0]
					for _, v := range values[1:] {
						if v > resultVal {
							resultVal = v
						}
					}
				}
			case "Avg":
				if len(values) > 0 {
					for _, v := range values {
						resultVal += v
					}
					resultVal /= float64(len(values))
				}
			case "Count":
				resultVal = float64(len(values))
			}

			// Format as integer if it's a whole number, otherwise float.
			if resultVal == math.Trunc(resultVal) {
				cell.SetText(strconv.FormatInt(int64(resultVal), 10))
			} else {
				cell.SetText(strconv.FormatFloat(resultVal, 'f', -1, 64))
			}
		}
	}
}

// populateCrossViewGrid renders a CrossViewReportObject's result grid as
// individual PreparedObjects (one per grid cell). The cell positions are
// computed by dividing the object's Width/Height evenly across the grid
// columns/rows. When no CubeSource is bound the object has already been
// rendered as a bounding-box shape and this function is a no-op.
//
// Mirrors the C# CrossViewObject print pipeline which writes result cells into
// a TableResult and then calls GeneratePages (CrossViewObject.cs lines 444-463
// and TableBase.cs GeneratePages).
func (e *ReportEngine) populateCrossViewGrid(cv *crossview.CrossViewReportObject, pb *preview.PreparedBand) {
	if cv.CrossView.Source == nil {
		return
	}
	grid, err := cv.CrossView.Build()
	if err != nil || grid == nil || grid.RowCount == 0 || grid.ColCount == 0 {
		return
	}
	originX := cv.Left()
	originY := cv.Top()
	totalW := cv.Width()
	totalH := cv.Height()
	cellW := totalW / float32(grid.ColCount)
	cellH := totalH / float32(grid.RowCount)
	black := color.RGBA{A: 255}

	for r := 0; r < grid.RowCount; r++ {
		for c := 0; c < grid.ColCount; c++ {
			cell := grid.Cell(r, c)
			cs := cell.ColSpan
			if cs < 1 {
				cs = 1
			}
			rs := cell.RowSpan
			if rs < 1 {
				rs = 1
			}
			po := preview.PreparedObject{
				Name:      cv.Name(),
				Kind:      preview.ObjectTypeText,
				Left:      originX + float32(c)*cellW,
				Top:       originY + float32(r)*cellH,
				Width:     cellW * float32(cs),
				Height:    cellH * float32(rs),
				Text:      cell.Text,
				BlobIdx:   -1,
				Font:      style.DefaultFont(),
				TextColor: black,
				FillColor: color.RGBA{},
				Border:    cv.Border(),
			}
			pb.Objects = append(pb.Objects, po)
		}
	}
}

// tableExtractDSAlias extracts the data source alias from the first
// [Alias.Column] bracket expression found in text. Returns "" if not found.
func tableExtractDSAlias(text string) string {
	// Quick scan without regexp: find first '[', then look for '.' before ']'.
	for i := 0; i < len(text); i++ {
		if text[i] != '[' {
			continue
		}
		start := i + 1
		for j := start; j < len(text); j++ {
			if text[j] == ']' {
				break
			}
			if text[j] == '.' && j > start {
				alias := text[start:j]
				if strings.ContainsAny(alias, " \t") {
					break // skip qualified names with spaces for now
				}
				return alias
			}
		}
	}
	return ""
}

// populateAdvMatrixCells renders the physical table cells of an AdvMatrixObject
// as individual PreparedObjects. Each AdvMatrixRow holds AdvMatrixCell entries;
// column widths come from TableColumns.  Absolute positions are computed from
// the object's own Left/Top.
//
// ColSpan and RowSpan are resolved to pixel widths/heights using cumulative
// column/row offset arrays, matching the logic in populateTableObjects.
func (e *ReportEngine) populateAdvMatrixCells(adv *object.AdvMatrixObject, pb *preview.PreparedBand) {
	if len(adv.TableRows) == 0 {
		return
	}

	// Build cumulative column X offsets.
	colX := make([]float32, len(adv.TableColumns)+1)
	for i, col := range adv.TableColumns {
		colX[i+1] = colX[i] + col.Width
	}

	// Build cumulative row Y offsets for RowSpan height computation.
	rowYOff := make([]float32, len(adv.TableRows)+1)
	for ri, row := range adv.TableRows {
		h := row.Height
		if h <= 0 {
			h = 20
		}
		rowYOff[ri+1] = rowYOff[ri] + h
	}

	originX := adv.Left()
	originY := adv.Top()
	black := color.RGBA{A: 255}
	transparent := color.RGBA{R: 255, G: 255, B: 255, A: 0}

	for ri, row := range adv.TableRows {
		for ci, cell := range row.Cells {
			if cell == nil {
				continue
			}

			// Cell left: cumulative column offset.
			var cellX float32
			if ci < len(colX) {
				cellX = colX[ci]
			}

			// Cell width: span ColSpan columns.
			colSpan := cell.ColSpan
			if colSpan < 1 {
				colSpan = 1
			}
			endCol := ci + colSpan
			if endCol > len(colX)-1 {
				endCol = len(colX) - 1
			}
			cellW := colX[endCol] - colX[ci]

			// Cell height: span RowSpan rows.
			rowSpan := cell.RowSpan
			if rowSpan < 1 {
				rowSpan = 1
			}
			endRow := ri + rowSpan
			if endRow > len(rowYOff)-1 {
				endRow = len(rowYOff) - 1
			}
			cellH := rowYOff[endRow] - rowYOff[ri]

			text := e.evalText(cell.Text)
			fillColor := transparent
			if cell.FillColor != nil {
				fillColor = *cell.FillColor
			}
			po := preview.PreparedObject{
				Name:      cell.Name,
				Kind:      preview.ObjectTypeText,
				Left:      originX + cellX,
				Top:       originY + rowYOff[ri],
				Width:     cellW,
				Height:    cellH,
				Text:      text,
				BlobIdx:   -1,
				TextColor: black,
				FillColor: fillColor,
				HorzAlign: cell.HorzAlign,
				VertAlign: cell.VertAlign,
				WordWrap:  true,
			}
			if cell.Font != nil {
				po.Font = *cell.Font
			}
			if cell.Border != nil {
				po.Border = *cell.Border
			}
			pb.Objects = append(pb.Objects, po)
		}
	}
}

// populateCellularTextCells renders a CellularTextObject as a character grid of
// individual PreparedObjects. The algorithm mirrors FastReport .NET's GetTable()
// method in CellularTextObject.cs:
//
//   - If CellWidth/CellHeight are 0, auto-size from the font height.
//   - Compute colCount = (Width + HorzSpacing + 1) / (cellWidth + HorzSpacing).
//   - Layout text with optional word-wrap, one character per column per row.
//   - Apply HorzAlign offset per row (right/center push the characters).
//   - Emit one PreparedObject per cell with the character centered inside.
func (e *ReportEngine) populateCellularTextCells(v *object.CellularTextObject, text string, pb *preview.PreparedBand) {
	cellW := v.CellWidth()
	cellH := v.CellHeight()
	horzSpacing := v.HorzSpacing()
	vertSpacing := v.VertSpacing()

	// Auto-calculate cell size from font height when not explicitly set.
	// Mirrors GetCellWidthInternal: round (fontHeight + 10) up to nearest 0.25 cm.
	if cellW == 0 || cellH == 0 {
		// Font size in pt → pixels at 96 DPI: px = pt * 96/72
		fontPx := v.Font().Size * 96.0 / 72.0
		// 0.25 cm in pixels = 37.8 * 0.25 = 9.45
		quarterCm := float32(9.45)
		raw := fontPx + 10
		auto := float32(math.Round(float64(raw)/float64(quarterCm))) * quarterCm
		if auto <= 0 {
			auto = quarterCm
		}
		if cellW == 0 {
			cellW = auto
		}
		if cellH == 0 {
			cellH = auto
		}
	}

	// Compute column count: how many cells fit in the total width.
	totalW := v.Width()
	colCount := int((totalW + horzSpacing + 1) / (cellW + horzSpacing))
	if colCount < 1 {
		colCount = 1
	}

	// Compute row count: how many rows fit in the total height.
	totalH := v.Height()
	rowCount := int((totalH + vertSpacing + 1) / (cellH + vertSpacing))
	if rowCount < 1 {
		rowCount = 1
	}

	// Build grid: grid[row][col] holds the character for that cell (empty string = blank).
	grid := make([][]string, rowCount)
	for i := range grid {
		grid[i] = make([]string, colCount)
	}

	// Fill grid with text, handling word-wrap and CRLF.
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	row := 0
	lineBegin := 0
	lastSpace := 0
	runes := []rune(normalized)
	wordWrap := v.WordWrap()
	horzAlign := v.HorzAlign()

	fillRow := func(rowIdx int, line []rune) {
		if rowIdx >= rowCount {
			return
		}
		// Trim trailing spaces.
		for len(line) > 0 && line[len(line)-1] == ' ' {
			line = line[:len(line)-1]
		}
		if len(line) > colCount {
			line = line[:colCount]
		}
		// Compute HorzAlign offset.
		offset := 0
		switch horzAlign {
		case object.HorzAlignRight:
			offset = colCount - len(line)
		case object.HorzAlignCenter:
			offset = (colCount - len(line)) / 2
		}
		if offset < 0 {
			offset = 0
		}
		for i, ch := range line {
			col := i + offset
			if col >= 0 && col < colCount {
				grid[rowIdx][col] = string(ch)
			}
		}
	}

	for i := 0; i < len(runes); i++ {
		isCRLF := runes[i] == '\n'
		if runes[i] == ' ' || isCRLF {
			lastSpace = i
		}

		if i-lineBegin+1 > colCount || isCRLF {
			if wordWrap && lastSpace > lineBegin {
				fillRow(row, runes[lineBegin:lastSpace])
				lineBegin = lastSpace + 1
			} else if i-lineBegin > 0 {
				fillRow(row, runes[lineBegin:i])
				lineBegin = i
			} else {
				lineBegin = i + 1
			}
			lastSpace = lineBegin
			row++
		}
	}
	// Finish the last line.
	if lineBegin < len(runes) {
		fillRow(row, runes[lineBegin:])
	}

	// Emit PreparedObjects for each cell.
	originX := v.Left()
	originY := v.Top()
	border := v.Border()
	font := v.Font()
	textColor := v.TextColor()
	var fillColor color.RGBA
	if f, ok := v.Fill().(*style.SolidFill); ok {
		fillColor = f.Color
	}

	// Default border for spacing cells: no visible lines (matches C# default TableCell).
	spacerBorder := *style.NewBorder()
	// Spacer cells in C# inherit the TABLE's default font (TextObjectBase default = 10pt).
	// They also have WordWrap=true and Clip=true (C# TableCell defaults).
	spacerFont := style.DefaultFont()

	for ri := 0; ri < rowCount; ri++ {
		cellTop := originY + float32(ri)*(cellH+vertSpacing)
		for ci := 0; ci < colCount; ci++ {
			cellLeft := originX + float32(ci)*(cellW+horzSpacing)
			po := preview.PreparedObject{
				Name:      fmt.Sprintf("%s_r%dc%d", v.Name(), ri, ci),
				Kind:      preview.ObjectTypeText,
				Left:      cellLeft,
				Top:       cellTop,
				Width:     cellW,
				Height:    cellH,
				Text:      grid[ri][ci],
				BlobIdx:   -1,
				Font:      font,
				TextColor: textColor,
				FillColor: fillColor,
				HorzAlign: 1, // Center — each character is always centered in its cell
				VertAlign: 1, // Center
				WordWrap:  true, // C# TableCell defaults to WordWrap=true
				Clip:      true, // C# TableCell defaults to Clip=true
				Border:    border,
			}
			pb.Objects = append(pb.Objects, po)

			// Emit horizontal spacing cell to the right of this character cell.
			// C# inserts spacing columns at odd indices after setting cell properties.
			if horzSpacing > 0 && ci < colCount-1 {
				spacer := preview.PreparedObject{
					Name:     fmt.Sprintf("%s_r%dhs%d", v.Name(), ri, ci),
					Kind:     preview.ObjectTypeText,
					Left:     cellLeft + cellW,
					Top:      cellTop,
					Width:    horzSpacing,
					Height:   cellH,
					BlobIdx:  -1,
					Border:   spacerBorder,
					Font:     spacerFont,
					WordWrap: true,
					Clip:     true,
				}
				pb.Objects = append(pb.Objects, spacer)
			}
		}

		// Emit vertical spacing row below this character row.
		if vertSpacing > 0 && ri < rowCount-1 {
			spacerTop := cellTop + cellH
			for ci := 0; ci < colCount; ci++ {
				cellLeft := originX + float32(ci)*(cellW+horzSpacing)
				spacer := preview.PreparedObject{
					Name:     fmt.Sprintf("%s_vs%dc%d", v.Name(), ri, ci),
					Kind:     preview.ObjectTypeText,
					Left:     cellLeft,
					Top:      spacerTop,
					Width:    cellW,
					Height:   vertSpacing,
					BlobIdx:  -1,
					Border:   spacerBorder,
					Font:     spacerFont,
					WordWrap: true,
					Clip:     true,
				}
				pb.Objects = append(pb.Objects, spacer)

				// Intersection spacer (bottom-right corner between cells).
				if horzSpacing > 0 && ci < colCount-1 {
					spacer := preview.PreparedObject{
						Name:     fmt.Sprintf("%s_vs%dhs%d", v.Name(), ri, ci),
						Kind:     preview.ObjectTypeText,
						Left:     cellLeft + cellW,
						Top:      spacerTop,
						Width:    horzSpacing,
						Height:   vertSpacing,
						BlobIdx:  -1,
						Border:   spacerBorder,
						Font:     spacerFont,
						WordWrap: true,
						Clip:     true,
					}
					pb.Objects = append(pb.Objects, spacer)
				}
			}
		}
	}
}

// makeDataFinishedPred returns a sender predicate for ProcessAtDataFinished.
// If our band's parent is a DataBand (e.g. we are a DataHeaderBand), the
// handler should only fire when that specific DataBand sends BlockFinished.
// Mirrors C# ProcessInfo.Process lines 123-131 (sender-check for DataFinished).
func makeDataFinishedPred(parentBand *band.BandBase) func(any) bool {
	return func(sender any) bool {
		senderDB, ok := sender.(*band.DataBand)
		if !ok {
			return false
		}
		if parentBand == nil {
			return true
		}
		// If our band's parent is a DataBand (we're a child header/footer band),
		// only process when the sender is exactly that DataBand.
		if parentDB, ok2 := parentBand.Parent().(*band.DataBand); ok2 {
			return senderDB == parentDB
		}
		return true
	}
}

// makeGroupFinishedPred returns a sender predicate for ProcessAtGroupFinished.
// The handler fires only when the GroupHeaderBand that owns our band fires GroupFinished.
// Mirrors C# ProcessInfo.Process lines 133-137 (sender == topParentBand).
func makeGroupFinishedPred(parentBand *band.BandBase) func(any) bool {
	return func(sender any) bool {
		senderGH, ok := sender.(*band.GroupHeaderBand)
		if !ok {
			return false
		}
		if parentBand == nil {
			return true
		}
		// If our band's parent is a GroupHeaderBand, only process when sender matches.
		if parentGH, ok2 := parentBand.Parent().(*band.GroupHeaderBand); ok2 {
			return senderGH == parentGH
		}
		return true
	}
}

// processAtToEngineState maps a ProcessAt value to its corresponding EngineState.
func processAtToEngineState(pa object.ProcessAt) EngineState {
	switch pa {
	case object.ProcessAtReportFinished:
		return EngineStateReportFinished
	case object.ProcessAtReportPageFinished:
		return EngineStateReportPageFinished
	case object.ProcessAtPageFinished:
		return EngineStatePageFinished
	case object.ProcessAtColumnFinished:
		return EngineStateColumnFinished
	case object.ProcessAtDataFinished:
		return EngineStateBlockFinished
	case object.ProcessAtGroupFinished:
		return EngineStateGroupFinished
	default:
		return EngineStateReportFinished
	}
}

// buildPreparedObject converts a single report.Base object into a PreparedObject,
// or returns nil if the object type is not renderable (e.g. a nested band).
func (e *ReportEngine) buildPreparedObject(obj report.Base) *preview.PreparedObject {
	// Skip invisible objects.
	// If VisibleExpression is set it overrides the static Visible flag,
	// matching C# ComponentBase.CalcVisibleExpression behaviour (ComponentBase.cs:536).
	type hasVisibleExpr interface {
		Visible() bool
		VisibleExpression() string
		CalcVisibleExpression(expression string, calc func(string) (any, error)) bool
	}
	if v, ok := obj.(hasVisibleExpr); ok {
		expr := v.VisibleExpression()
		if expr != "" {
			// Expression present: evaluate it; result overrides static Visible.
			if e.report != nil {
				visible := v.CalcVisibleExpression(expr, e.calcVisible)
				if !visible {
					return nil
				}
			} else if !v.Visible() {
				return nil
			}
		} else if !v.Visible() {
			return nil
		}
	}

	if !e.canPrintHere(obj, e.bandRepeated) {
		return nil
	}

	// Evaluate PrintableExpression and check Printable flag.
	// Mirrors C# ReportEngine.Bands.cs CanPrint lines 299-313.
	// Non-printable objects are excluded from the prepared output (they appear
	// on screen but not in print/export).
	type hasPrintable interface {
		Printable() bool
		PrintableExpression() string
		SetPrintable(bool)
	}
	if p, ok := obj.(hasPrintable); ok {
		if expr := p.PrintableExpression(); expr != "" && e.report != nil {
			if val, err := e.report.Calc(expr); err == nil {
				if b, ok2 := val.(bool); ok2 {
					p.SetPrintable(b)
				}
			}
		}
		if !p.Printable() {
			return nil
		}
	}

	// Geometry accessors common to all component objects.
	type hasGeom interface {
		Left() float32
		Top() float32
		Width() float32
		Height() float32
	}

	geom, ok := obj.(hasGeom)
	if !ok {
		return nil // no geometry = not a renderable object
	}

	// Evaluate ExportableExpression and snapshot Exportable flag.
	// Mirrors C# ReportEngine.Bands.cs lines 287-296 (CanPrint block).
	// Unlike Printable (which excludes from PreparedPages), Exportable is
	// snapshotted so exporters can choose to skip non-exportable objects.
	type hasExportable interface {
		Exportable() bool
		ExportableExpression() string
		SetExportable(bool)
	}
	notExportable := false
	if ex, ok := obj.(hasExportable); ok {
		if expr := ex.ExportableExpression(); expr != "" && e.report != nil {
			if val, err := e.report.Calc(expr); err == nil {
				if b, ok2 := val.(bool); ok2 {
					ex.SetExportable(b)
				}
			}
		}
		notExportable = !ex.Exportable()
	}

	po := &preview.PreparedObject{
		Name:          obj.Name(),
		Left:          geom.Left(),
		Top:           geom.Top(),
		Width:         geom.Width(),
		Height:        geom.Height(),
		BlobIdx:       -1,
		Font:          style.DefaultFont(),
		NotExportable: notExportable,
	}

	// Populate hyperlink from ReportComponentBase if present.
	type hasHyperlink interface {
		Hyperlink() *report.Hyperlink
	}
	if hld, ok := obj.(hasHyperlink); ok {
		if hl := hld.Hyperlink(); hl != nil {
			switch hl.Kind {
			case "URL", "": // C# default HyperlinkKind is URL
				po.HyperlinkKind = 1
				val := hl.Value
				if val == "" && hl.Expression != "" && e.report != nil {
					if ev, err := e.report.Calc(hl.Expression); err == nil {
						val = fmt.Sprintf("%v", ev)
					}
				}
				po.HyperlinkValue = val
			case "PageNumber":
				// C# HyperlinkKind.PageNumber; Go uses 2 (preview/prepared_pages.go:440).
				// Value is the target page number (static or expression-evaluated).
				// C# ref: HTMLExportLayers.cs:167 — navigate to page N in the report.
				po.HyperlinkKind = 2
				val := hl.Value
				if val == "" && hl.Expression != "" && e.report != nil {
					if ev, err := e.report.Calc(hl.Expression); err == nil {
						val = fmt.Sprintf("%v", ev)
					}
				}
				po.HyperlinkValue = val
			case "Bookmark":
				po.HyperlinkKind = 3
				po.HyperlinkValue = hl.Expression
			}
			// Carry the anchor target (e.g. "_blank") through to the prepared object.
			// C# reference: Hyperlink.Target / OpenLinkInNewTab → target="_blank".
			po.HyperlinkTarget = hl.Target
		}
	}

	switch v := obj.(type) {
	case *object.HtmlObject:
		po.Kind = preview.ObjectTypeHtml
		po.TextColor = color.RGBA{A: 255}
		po.Border = v.Border()
		if f, ok := v.Fill().(*style.SolidFill); ok && f.Color.A > 0 {
			po.FillColor = f.Color
		}
		po.Text = e.evalText(v.Text())

	case *object.TextObject:
		po.Kind = preview.ObjectTypeText
		po.Angle = v.Angle()
		po.Font = v.Font()
		po.TextColor = v.TextColor() // style-applied or default black
		po.HorzAlign = int(v.HorzAlign())
		po.VertAlign = int(v.VertAlign())
		po.WordWrap = v.WordWrap()
		po.CanBreak = objCanBreak(v) && v.Angle() == 0
		po.Border = v.Border()
		switch f := v.Fill().(type) {
		case *style.SolidFill:
			if f.Color.A > 0 {
				po.FillColor = f.Color
			}
		case *style.GlassFill:
			po.BackgroundCSS = renderGlassFillCSS(f, int(po.Width), int(po.Height))
			po.FillColor = color.RGBA{} // transparent — glass fill PNG handles the background
		case *style.LinearGradientFill:
			// C# ref: HTMLExportLayers.cs LayerBack — non-SolidFill calls LayerPicture,
			// which renders the fill via obj.Draw() (LinearGradientBrush) into a PNG.
			po.BackgroundCSS = renderLinearGradientFillCSS(f, int(po.Width), int(po.Height))
			po.FillColor = color.RGBA{} // transparent — gradient PNG handles the background
		case *style.TextureFill:
			// C# ref: HTMLExportLayers.cs LayerBack — TextureFill calls LayerPicture,
			// which renders obj.Draw() (TextureBrush(image, WrapMode)) into a PNG.
			po.BackgroundCSS = renderTextureFillCSS(f, int(po.Width), int(po.Height))
			po.FillColor = color.RGBA{} // transparent — texture image handles the background
		}
		po.Text, po.Value = e.evalTextObject(v)
		// When the text color has alpha=0 (fully transparent), the text is
		// invisible. Suppress the text content so the object renders as a
		// background-only shape, matching C# HTML export behaviour.
		if po.TextColor.A == 0 && po.Text != "" {
			po.Text = ""
		}
		po.TextRenderType = int(v.TextRenderType())
		// Padding, paragraph offset, line height, RTL, Clip.
		pad := v.Padding()
		po.PaddingLeft = pad.Left
		po.PaddingTop = pad.Top
		po.PaddingRight = pad.Right
		po.PaddingBottom = pad.Bottom
		po.Trimming = int(v.Trimming())
		po.ForceJustify = v.ForceJustify()
		po.ParagraphOffset = v.ParagraphOffset()
		po.LineHeight = v.LineHeight()
		// ParagraphFormat — mirrors C# context.paragraphFormat assignment (TextObject.cs line 1199).
		pf := v.ParagraphFormat()
		po.ParagraphFirstLineIndent = pf.FirstLineIndent
		po.ParagraphLineSpacing = pf.LineSpacing
		po.ParagraphLineSpacingType = int(pf.LineSpacingType)
		po.RTL = v.RightToLeft()
		po.Clip = v.Clip()
		po.Underlines = v.Underlines()
		// Apply highlight conditions — first matching condition wins.
		if e.report != nil {
			for _, cond := range v.Highlights() {
				result, err := e.report.Calc(cond.Expression)
				if err != nil {
					continue
				}
				matched, _ := result.(bool)
				if !matched {
					continue
				}
				if !cond.Visible {
					return nil
				}
				if cond.ApplyFill && cond.Fill != nil {
					if gf, ok := cond.Fill.(*style.GlassFill); ok {
						po.BackgroundCSS = renderGlassFillCSS(gf, int(po.Width), int(po.Height))
						po.FillColor = color.RGBA{} // transparent — glass fill handles the background
					} else if tf, ok := cond.Fill.(*style.TextureFill); ok {
						po.BackgroundCSS = renderTextureFillCSS(tf, int(po.Width), int(po.Height))
						po.FillColor = color.RGBA{} // transparent — texture image handles the background
					} else {
						po.FillColor = colorFromFill(cond.Fill)
						po.BackgroundCSS = ""
					}
				}
				if cond.ApplyTextFill {
					po.TextColor = cond.TextFillColor
				}
				if cond.ApplyFont {
					po.Font = cond.Font
				}
				break
			}
		}
		// AutoWidth: measure the evaluated text and shrink the width to fit.
		// C# ref: TextObject.Serialize (TextObject.cs:1383-1392) — applied when
		// SerializeTo == Preview. CalcSize() returns measured width/height.
		if v.AutoWidth() && po.Text != "" {
			po.WordWrap = false
			textW, _ := utils.MeasureText(po.Text, po.Font, 0)
			// Scale from basicfont's monospace widths to the target font's proportional widths.
			textW = utils.ScaleWidth(textW, po.Font)
			// C# CalcSize adds Padding.Horizontal + 1 (TextObject.cs:844). The +1
			// accounts for GDI+ MeasureString rounding. When using real system fonts,
			// Go's font.MeasureString already rounds advances similarly, so the extra
			// +1 is omitted to avoid overshooting by 1px.
			textW += po.PaddingLeft + po.PaddingRight
			if v.HorzAlign() == object.HorzAlignRight {
				po.Left += po.Width - textW
			} else if v.HorzAlign() == object.HorzAlignCenter {
				po.Left += po.Width/2 - textW/2
			}
			po.Width = textW
		}

	case *object.ContainerObject:
		// Render the container background as a rectangle; children are added
		// separately by populateContainerChildren with coordinate offsets.
		po.Kind = preview.ObjectTypeShape
		po.ShapeKind = 0 // Rectangle
		po.NoOutline = true
		po.Border = v.Border()
		if f, ok := v.Fill().(*style.SolidFill); ok {
			po.FillColor = f.Color
		}

	case *object.PolyLineObject:
		po.Kind = preview.ObjectTypePolyLine
		po.Border = v.Border()
		po.PolyFill = v.Fill()
		po.DashPattern = v.DashPattern()
		if f, ok := v.Fill().(*style.SolidFill); ok {
			po.FillColor = f.Color
		}
		// C# GetPath: pixel = (pt.X + left + center.X) * scaleX, where left=AbsLeft.
		// Store points as (pt.X + CenterX, pt.Y + CenterY) so they are relative to
		// the object's top-left corner (AbsLeft, AbsTop), matching C# rendering.
		// Ref: PolyLineObject.cs GetPath lines 246, 287.
		cx := v.CenterX()
		cy := v.CenterY()
		pts := v.Points()
		for i := 0; i < pts.Len(); i++ {
			pt := pts.Get(i)
			po.Points = append(po.Points, [2]float32{pt.X + cx, pt.Y + cy})
		}
		// Store full bezier path (with control points) for accurate rendering.
		// GetPath(0,0,0,0,1,1) returns coordinates relative to the object's origin
		// (same offset as Points above). Ref: PolyLineObject.cs GetPath.
		for _, pp := range v.GetPath(0, 0, 0, 0, 1, 1) {
			po.PathPoints = append(po.PathPoints, [3]float32{pp.X, pp.Y, float32(pp.Type)})
		}

	case *object.PolygonObject:
		po.Kind = preview.ObjectTypePolygon
		po.Border = v.Border()
		po.PolyFill = v.Fill()
		po.DashPattern = v.DashPattern()
		if f, ok := v.Fill().(*style.SolidFill); ok {
			po.FillColor = f.Color
		}
		// Same CenterX/CenterY offset as PolyLineObject — see comment above.
		cx := v.CenterX()
		cy := v.CenterY()
		pts := v.Points()
		for i := 0; i < pts.Len(); i++ {
			pt := pts.Get(i)
			po.Points = append(po.Points, [2]float32{pt.X + cx, pt.Y + cy})
		}
		// Store full closed bezier path (with control points) for accurate rendering.
		// PolygonObject.GetPath closes the path back to the first point.
		for _, pp := range v.GetPath(0, 0, 0, 0, 1, 1) {
			po.PathPoints = append(po.PathPoints, [3]float32{pp.X, pp.Y, float32(pp.Type)})
		}

	case *object.LineObject:
		po.Kind = preview.ObjectTypeLine
		po.LineDiagonal = v.Diagonal()
		po.DashPattern = v.DashPattern()
		po.Border = v.Border()
		// Ensure non-diagonal lines have at least the border width in their
		// thin dimension. C# HTMLExportLayers.GetLayerPicture does:
		//   Width = obj.Width == 0 ? obj.Border.LeftLine.Width : obj.Width
		//   Height = obj.Height == 0 ? obj.Border.TopLine.Width : obj.Height
		if !v.Diagonal() {
			lw := float32(1)
			if v.Border().Lines[0] != nil && v.Border().Lines[0].Width > 0 {
				lw = v.Border().Lines[0].Width
			}
			if po.Height == 0 && po.Width > 0 {
				po.Height = lw
			}
			if po.Width == 0 && po.Height > 0 {
				po.Width = lw
			}
		}
		if f, ok := v.Fill().(*style.SolidFill); ok {
			po.FillColor = f.Color
		}
		// Propagate cap settings so exporters can render caps.
		po.LineStartCap = preview.LineCap{
			Style:  preview.LineCapStyle(v.StartCap.Style),
			Width:  v.StartCap.Width,
			Height: v.StartCap.Height,
		}
		po.LineEndCap = preview.LineCap{
			Style:  preview.LineCapStyle(v.EndCap.Style),
			Width:  v.EndCap.Width,
			Height: v.EndCap.Height,
		}
		// Cap bounding box expansion is handled in the image renderer
		// (RenderGenericPNG) and HTML exporter, not here. The PreparedObject
		// keeps its original signed Width/Height to preserve line direction.

	case *object.ShapeObject:
		po.Kind = preview.ObjectTypeShape
		po.ShapeKind = int(v.Shape())
		po.ShapeCurve = v.Curve()
		po.DashPattern = v.DashPattern()
		po.Border = v.Border()
		if f, ok := v.Fill().(*style.SolidFill); ok {
			po.FillColor = f.Color
		} else {
			// The exporters draw the other fills with makeFillImage.
			// C# ref: ShapeObject.Draw() uses Fill.CreateBrush for them.
			po.PolyFill = v.Fill()
		}

	case *object.PictureObject:
		po.Kind = preview.ObjectTypePicture
		po.Border = v.Border()
		if f, ok := v.Fill().(*style.SolidFill); ok && f.Color.A > 0 {
			po.FillColor = f.Color
		} else if tf, ok := v.Fill().(*style.TextureFill); ok {
			po.BackgroundCSS = renderTextureFillCSS(tf, int(po.Width), int(po.Height))
			po.FillColor = color.RGBA{}
		}
		// Propagate SizeMode and Angle so the HTML exporter can apply the correct
		// scaling and rotation. C# ref: PictureObjectBase.Draw() checks SizeMode and
		// Angle before rendering. Mirrors FastReport.Base/Object/PictureObject.cs.
		po.PictureSizeMode = int(v.SizeMode())
		po.PictureAngle = v.Angle()
		// Evaluate DataColumn binding to load image data from the current data
		// source row. C# ref: PictureObject.GetData() (PictureObject.cs:705-736)
		// calls Report.GetColumnValueNullable(DataColumn) which returns byte[].
		if col := v.DataColumn(); col != "" && e.report != nil {
			val, err := e.report.Calc("[" + col + "]")
			if (err != nil || val == nil) && e.report.Dictionary() != nil {
				// Fallback: C# calls Report.GetColumnValue(DataColumn) which accesses
				// the named data source directly, without requiring it to be the
				// active calc context. This handles PictureObjects inside DataBands
				// that have no DataSource attribute (e.g. Image.frx Data1 band).
				// C# ref: DataHelper.GetColumnValue → ds.CurrentRow[columnName].
				if dotIdx := strings.LastIndex(col, "."); dotIdx >= 0 {
					dsAlias := col[:dotIdx]
					colName := col[dotIdx+1:]
					dict := e.report.Dictionary()
					ds := dict.FindDataSourceByAlias(dsAlias)
					if ds == nil {
						ds = dict.FindDataSourceByName(dsAlias)
					}
					if ds != nil {
						dval, dErr := ds.GetValue(colName)
						if dErr != nil {
							// Data source not yet positioned; seek to first row.
							// C# Init() always calls First() at the end (InitShared line 683),
							// so the data source is always at row 0 after Init. In Go
							// Init() leaves currentRow=-1, so we call First() here.
							if fErr := ds.First(); fErr == nil {
								dval, _ = ds.GetValue(colName)
							}
						}
						if dval != nil {
							val = dval
							err = nil
						}
					}
				}
			}
			if err == nil && val != nil {
				switch d := val.(type) {
				case []byte:
					v.SetImageData(d)
				case string:
					if len(d) > 0 {
						// Try base64 decode (XML data sources store binary as base64).
						if decoded, decErr := base64.StdEncoding.DecodeString(d); decErr == nil && len(decoded) > 0 {
							v.SetImageData(decoded)
						} else if decoded, decErr = base64.RawStdEncoding.DecodeString(d); decErr == nil && len(decoded) > 0 {
							v.SetImageData(decoded)
						}
					}
				}
			}
		}
		if data := v.ImageData(); len(data) > 0 {
			// Apply grayscale and/or transparency transforms before storing in BlobStore.
			// C# ref: PictureObjectBase.Draw() calls ImageHelper.GetGrayscaleBitmap /
			//         ImageHelper.GetTransparentBitmap when the flags are set.
			//         FastReport.Base/Utils/ImageHelper.cs GetGrayscaleBitmap, GetTransparentBitmap
			if v.Grayscale() || v.Transparency() > 0 {
				if img, _, err := image.Decode(bytes.NewReader(data)); err == nil {
					if v.Grayscale() {
						img = utils.ApplyGrayscale(img)
					}
					if v.Transparency() > 0 {
						img = utils.ApplyTransparency(img, v.Transparency())
					}
					var buf bytes.Buffer
					if err := png.Encode(&buf, img); err == nil {
						data = buf.Bytes()
					}
				}
			}
			// Use content hash as dedup key, matching C# PictureObject.Serialize
			// which calls BlobStore.AddOrUpdate(bytes, Murmur3.ComputeHash(bytes)).
			// Using the object name would incorrectly dedup different images from
			// data-bound PictureObjects (e.g. employee photos).
			imgHash := utils.ComputeHashBytes(data)
			po.BlobIdx = e.preparedPages.BlobStore.Add(imgHash, data)
		}

	case *object.CellularTextObject:
		// CellularTextObject is rendered as a grid of individual character cells
		// by populateCellularTextCells (called from populateBandObjects2).
		// In C#, GetTable() creates a TableObject that renders a container div
		// (table background with no border, default font) plus individual cell divs.
		// The container div must be present to maintain the 1:1 mapping between FRX
		// objects and pb.Objects (used by band layout height adjustment in calcBandLayout).
		// Container properties match C# TableObject defaults: no border, transparent fill,
		// default font (TextObjectBase default = 10pt), empty text.
		po.Kind = preview.ObjectTypeText
		po.Text = ""
		po.WordWrap = true
		po.Clip = true
		po.Border = *style.NewBorder() // no visible lines (BorderLinesNone)
		// Compute container dimensions from actual table size (matching C# GetTable):
		// table.Width = colCount*cellW + (colCount-1)*horzSpacing
		// table.Height = rowCount*cellH + (rowCount-1)*vertSpacing
		{
			cw, ch := v.CellWidth(), v.CellHeight()
			if cw == 0 || ch == 0 {
				fontPx := v.Font().Size * 96.0 / 72.0
				qcm := float32(9.45)
				auto := float32(math.Round(float64(fontPx+10)/float64(qcm))) * qcm
				if auto <= 0 {
					auto = qcm
				}
				if cw == 0 {
					cw = auto
				}
				if ch == 0 {
					ch = auto
				}
			}
			hs, vs := v.HorzSpacing(), v.VertSpacing()
			cc := int((v.Width() + hs + 1) / (cw + hs))
			if cc < 1 {
				cc = 1
			}
			rc := int((v.Height() + vs + 1) / (ch + vs))
			if rc < 1 {
				rc = 1
			}
			po.Width = float32(cc)*cw + float32(max(0, cc-1))*hs
			po.Height = float32(rc)*ch + float32(max(0, rc-1))*vs
		}

	case *object.ZipCodeObject:
		// Evaluate DataColumn / Expression to update the Text value before
		// rendering, mirroring C# ZipCodeObject.GetData / GetDataShared()
		// (ZipCodeObject.cs line 338-356):
		//   if DataColumn != "" → Report.GetColumnValue(DataColumn)
		//   else if Expression != "" → Report.Calc(Expression)
		if col := v.DataColumn(); col != "" {
			v.SetText(e.evalText("[" + col + "]"))
		} else if expr := v.Expression(); expr != "" {
			v.SetText(e.evalText(expr))
		}
		// Render as a picture (C# LayerBack + LayerPicture pattern).
		// C# Draw() recalculates dimensions (ZipCodeObject.cs line 268-269).
		po.Kind = preview.ObjectTypePicture
		brd := v.Border()
		borderColor := brd.Color()
		borderWidth := brd.Lines[0].Width
		drawBorder := brd.VisibleLines != style.BorderLinesNone
		zipW, zipH := object.ZipCodeDimensions(v, borderWidth)
		po.Width = zipW
		po.Height = zipH
		if f, ok := v.Fill().(*style.SolidFill); ok && f.Color.A > 0 {
			po.FillColor = f.Color
		}
		po.BlobIdx = e.renderGaugeBlob(v.Name(),
			object.RenderZipCode(v, borderColor, borderWidth, drawBorder, po.FillColor,
				int(zipW), int(zipH)))

	case *object.CheckBoxObject:
		po.Kind = preview.ObjectTypeCheckBox
		po.Border = v.Border()
		if f, ok := v.Fill().(*style.SolidFill); ok && f.Color.A > 0 {
			po.FillColor = f.Color
		}
		// Evaluate expression or data column binding to determine checked state.
		if expr := v.Expression(); expr != "" {
			result, err := e.report.Calc(expr)
			if err == nil {
				v.SetChecked(anyToBool(result))
			}
		} else if col := v.DataColumn(); col != "" {
			result, err := e.report.Calc("[" + col + "]")
			if err == nil {
				v.SetChecked(anyToBool(result))
			} else {
				s := e.evalText("[" + col + "]")
				v.SetChecked(s == "true" || s == "True" || s == "1")
			}
		}
		po.Checked = v.Checked()
		po.CheckedSymbol = int(v.CheckedSymbol())
		po.UncheckedSymbol = int(v.UncheckedSymbol())
		po.CheckColor = v.CheckColor()
		po.CheckWidthRatio = v.CheckWidthRatio()

	case *gauge.LinearGauge:
		e.evalGaugeValue(&v.GaugeObject)
		po.Kind = preview.ObjectTypePicture
		po.Border = v.Border()
		if f, ok := v.Fill().(*style.SolidFill); ok && f.Color.A > 0 {
			po.FillColor = f.Color
		}
		po.BlobIdx = e.renderGaugeBlob(v.Name(), gauge.RenderLinear(v, int(geom.Width()), int(geom.Height())))

	case *gauge.RadialGauge:
		e.evalGaugeValue(&v.GaugeObject)
		po.Kind = preview.ObjectTypePicture
		po.Border = v.Border()
		if f, ok := v.Fill().(*style.SolidFill); ok && f.Color.A > 0 {
			po.FillColor = f.Color
		}
		po.BlobIdx = e.renderGaugeBlob(v.Name(), gauge.RenderRadial(v, int(geom.Width()), int(geom.Height())))

	case *gauge.SimpleGauge:
		e.evalGaugeValue(&v.GaugeObject)
		po.Kind = preview.ObjectTypePicture
		po.Border = v.Border()
		if f, ok := v.Fill().(*style.SolidFill); ok && f.Color.A > 0 {
			po.FillColor = f.Color
		}
		po.BlobIdx = e.renderGaugeBlob(v.Name(), gauge.RenderSimple(v, int(geom.Width()), int(geom.Height())))

	case *gauge.SimpleProgressGauge:
		e.evalGaugeValue(&v.GaugeObject)
		po.Kind = preview.ObjectTypePicture
		po.Border = v.Border()
		if f, ok := v.Fill().(*style.SolidFill); ok && f.Color.A > 0 {
			po.FillColor = f.Color
		}
		po.BlobIdx = e.renderGaugeBlob(v.Name(), gauge.RenderSimpleProgress(v, int(geom.Width()), int(geom.Height())))

	case *object.RichObject:
		// Preserve the raw RTF content so that exporters with RTF support
		// (HTML) can render formatting. Exporters that do not support RTF
		// (PDF, image) fall back to plain text via StripRTF at export time.
		po.Kind = preview.ObjectTypeRTF
		po.TextColor = color.RGBA{A: 255}
		po.Text = e.evalText(v.Text())

	case *object.SVGObject:
		// Store the raw SVG XML in BlobStore.  HTML exporters embed it inline;
		// PDF/image exporters draw a placeholder box.
		po.Kind = preview.ObjectTypeSVG
		if v.SvgData != "" {
			svgBytes := decodeSvgData(v.SvgData)
			if len(svgBytes) > 0 && e.preparedPages != nil {
				po.BlobIdx = e.preparedPages.BlobStore.Add(v.Name(), svgBytes)
			}
		}

	case *object.SparklineObject:
		po.Kind = preview.ObjectTypePicture
		if series := sparkline.DecodeChartData(v.ChartData); series != nil {
			img := sparkline.Render(series, int(geom.Width()), int(geom.Height()))
			if img != nil {
				po.BlobIdx = e.renderGaugeBlob(v.Name(), img)
			}
		}

	case *matrix.MatrixObject:
		// MatrixObject cells are rendered by populateBandObjects2.
		// The anchor exists only for FRX→PreparedObject index mapping.
		po.Kind = preview.ObjectTypeText
		po.NotExportable = true

	case *object.AdvMatrixObject:
		// Render the physical table layout as a grid of text PreparedObjects.
		po.Kind = preview.ObjectTypeShape
		po.ShapeKind = 0
		po.NoOutline = true
		// The individual cells will be emitted below via populateAdvMatrixCells.

	case *object.RFIDLabel:
		// RFIDLabel: rendered as a dashed-border placeholder box showing EPC data.
		// Actual RFID encoding is performed by the printer driver at print time.
		po.Kind = preview.ObjectTypeDigitalSignature // reuse the dashed placeholder style
		po.TextColor = color.RGBA{A: 255}
		po.Text = v.PlaceholderText()

	case *object.DigitalSignatureObject:
		// ObjectTypeDigitalSignature: PDF exporters create a /Sig Widget annotation;
		// other exporters render a styled placeholder box with the placeholder text.
		po.Kind = preview.ObjectTypeDigitalSignature
		po.TextColor = color.RGBA{A: 255}
		po.Text = v.Placeholder()

	case *barcode.BarcodeObject:
		po.Kind = preview.ObjectTypePicture
		po.Angle = v.Angle()
		po.Border = v.Border()
		if f, ok := v.Fill().(*style.SolidFill); ok && f.Color.A > 0 {
			po.FillColor = f.Color
		}
		// Evaluate the barcode text: DataColumn → Expression → Text.
		// C# BarcodeObject.GetDataShared() (BarcodeObject.cs:601-604):
		//   if DataColumn != "" → Report.GetColumnValue(DataColumn)
		//   else if Expression != "" → Report.Calc(Expression)
		//   else evaluate bracket expressions in Text
		var text string
		if col := v.DataColumn(); col != "" {
			text = e.evalText("[" + col + "]")
		} else if v.Expression() != "" {
			text = e.evalText(v.Expression())
		} else {
			text = e.evalText(v.Text())
		}
		// Apply Trim: C# LinearBarcodeBase.Initialize() trims whitespace when Trim=true.
		if v.Trim() {
			text = strings.TrimSpace(text)
		}
		if text == "" && !v.HideIfNoData() {
			text = v.NoDataText()
		}
		// Fall back to the barcode's built-in default value when text is still
		// empty and HideIfNoData is false (matches FastReport .NET behaviour:
		// always show a demo barcode when no data is bound).
		if text == "" && !v.HideIfNoData() && v.Barcode != nil {
			text = v.Barcode.DefaultValue()
		}
		if text != "" && v.Barcode != nil {
			if err := v.Barcode.Encode(text); err == nil {
				// Apply auto-size so CalcBounds dimensions are reflected in po.Width/Height
				v.UpdateAutoSize()
				w := int(v.Width())
				h := int(v.Height())
				if w <= 0 {
					w = 200
				}
				if h <= 0 {
					h = 60
				}
				// Update po dimensions to reflect auto-size
				po.Width = v.Width()
				po.Height = v.Height()
				img, err := renderBarcode(v.Barcode, w, h)
				if err == nil && img != nil && e.preparedPages != nil {
					var buf bytes.Buffer
					if encErr := png.Encode(&buf, img); encErr == nil {
						// Use empty source to prevent deduplication by name.
					// Barcodes are dynamically rendered per data row; reusing the
					// same blob for all rows would show every badge with the same QR code.
					po.BlobIdx = e.preparedPages.BlobStore.Add("", buf.Bytes())
					}
					// Also capture the module bit-matrix for vector rendering.
					po.IsBarcode = true
					po.BarcodeModules = barcodeModulesFor(v.Barcode, img, w, h)
				}
			}
		}

	case *object.MapObject:
		// In C# open-source FastReport, MapObject has no runtime implementation —
		// the class doesn't exist, so the object is silently skipped during FRX load.
		// Mark as not exportable to match that behaviour.
		po.Kind = preview.ObjectTypePicture
		po.NotExportable = true

	case *object.MSChartObject:
		po.Kind = preview.ObjectTypePicture
		img := v.RenderToImage(int(geom.Width()), int(geom.Height()))
		if img != nil {
			po.BlobIdx = e.renderGaugeBlob(v.Name(), img)
		}

	case *crossview.CrossViewReportObject:
		// The bounding box is rendered as a shape; individual cells are added
		// by populateCrossViewGrid called from populateBandObjects2.
		// Mirrors C# CrossViewObject which inherits TableBase (a breakable table).
		po.Kind = preview.ObjectTypeShape
		po.ShapeKind = 0 // Rectangle
		po.NoOutline = true
		po.Border = v.Border()
		if f, ok := v.Fill().(*style.SolidFill); ok {
			po.FillColor = f.Color
		}

	case *table.TableObject:
		// Individual cells are rendered by populateTableObjects (called from
		// populateBandObjects2). The anchor exists only to maintain the 1:1
		// FRX→PreparedObject mapping for band layout height adjustment.
		// In C#, the table container is generated per wrapped section by
		// GeneratePages, not as a single anchor div.
		po.Kind = preview.ObjectTypeText
		po.NotExportable = true
		po.Border = v.Border()
		if f, ok := v.Fill().(*style.SolidFill); ok {
			po.FillColor = f.Color
		}

	default:
		// Not a known renderable type (could be a nested band etc.)
		return nil
	}

	// Register bookmark if the component has one, and carry the name to the
	// PreparedObject so that HTML exporters can emit <a name="..."> anchors.
	// C# reference: HTMLExportLayers.cs ExportObject → obj.Bookmark → <a name="...">.
	type hasBookmark interface{ Bookmark() string }
	if bk, ok := obj.(hasBookmark); ok {
		if name := bk.Bookmark(); name != "" {
			resolved := e.evalText(name)
			e.AddBookmark(resolved)
			po.Bookmark = resolved
		}
	}

	return po
}

// evalGaugeText evaluates a gauge expression and formats the result.
// If the expression evaluates successfully the result is returned as a string;
// otherwise the raw default value is shown.
func (e *ReportEngine) evalGaugeText(expr string, defaultVal float64) string {
	if expr != "" && e.report != nil {
		if result, err := e.report.Calc(expr); err == nil {
			return format.ToText(result)
		}
	}
	return format.ToText(defaultVal)
}

// evalGaugeValue evaluates the gauge Expression and updates SetValue if successful.
func (e *ReportEngine) evalGaugeValue(g *gauge.GaugeObject) {
	if g.Expression == "" || e.report == nil {
		return
	}
	result, err := e.report.Calc(g.Expression)
	if err != nil {
		return
	}
	switch v := result.(type) {
	case float64:
		g.SetValue(v)
	case float32:
		g.SetValue(float64(v))
	case int:
		g.SetValue(float64(v))
	case int64:
		g.SetValue(float64(v))
	}
}

// renderGaugeBlob encodes img as PNG, stores it in the BlobStore, and returns the index.
// Returns -1 if the prepared pages or image is nil.
// Passes an empty source key so each render is stored as a new unique blob —
// matching C# BlobStore.Add() which never deduplicates (only AddOrUpdate does).
// Using the gauge name as the key caused all rows to reuse the first row's image.
func (e *ReportEngine) renderGaugeBlob(_ string, img image.Image) int {
	if img == nil || e.preparedPages == nil {
		return -1
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return -1
	}
	return e.preparedPages.BlobStore.Add("", buf.Bytes())
}

// evalText evaluates a text template with [bracket] expressions.
// Returns the raw text on error.
func (e *ReportEngine) evalText(text string) string {
	return e.evalTextWithFormat(text, nil)
}

// evalTextObject evaluates the text of a TextObject or table cell with its
// format, or with one format per expression when it has several (<Formats>).
// value is the typed value of the text, see evalTextWithFormats.
func (e *ReportEngine) evalTextObject(v *object.TextObject) (text string, value any) {
	if fc := v.Formats(); fc != nil && fc.Count() > 0 {
		return e.evalTextWithFormats(v.Text(), fc.All())
	}
	if f := v.Format(); f != nil {
		return e.evalTextWithFormats(v.Text(), []format.Format{f})
	}
	return e.evalTextWithFormats(v.Text(), nil)
}

// evalTextWithFormat is evalTextWithFormats with one format for all
// expressions; f may be nil.
func (e *ReportEngine) evalTextWithFormat(text string, f format.Format) string {
	var formats []format.Format
	if f != nil {
		formats = []format.Format{f}
	}
	text, _ = e.evalTextWithFormats(text, formats)
	return text
}

// evalTextWithFormats evaluates a text template, applying to the typed value of
// each bracket expression the format at the expression's index, or the first
// format when there are fewer formats than expressions (C# TextObjectBase.cs
// FormatValue). Mirrors C# TextObject.GetData() which calls
// CalcAndFormatExpression(expression, expressionIndex) for each [bracket] in text.
// Each expression is evaluated via Report.Calc() to get a typed value (e.g.
// time.Time for dates), then Format.FormatValue() is applied to that value.
//
// The second result is that value when the template is one expression that yields
// a number or a time (preview.PreparedObject.Value), otherwise nil.
func (e *ReportEngine) evalTextWithFormats(text string, formats []format.Format) (string, any) {
	if e.report == nil || text == "" {
		return text, nil
	}

	// If no format, fall back to plain CalcText (string substitution only).
	if len(formats) == 0 {
		if isSingleBracketExpr(text) {
			// Same result as CalcText, but keeps the value.
			if val, err := e.report.Calc(text); err == nil {
				return format.ToText(val), typedValue(val)
			}
		}
		result, err := e.report.CalcText(text)
		if err != nil {
			return text, nil
		}
		return result, nil
	}

	// Fast path: when the text is a single bracket expression (including
	// compound forms like [[Field1] * [Field2]]), evaluate the raw value
	// and apply the format directly. This handles double-bracket compound
	// expressions that expr.Parse would split (since [[ is an escape sequence).
	trimmed := strings.TrimSpace(text)
	if isSingleBracketExpr(trimmed) {
		if val, err := e.report.Calc(trimmed); err == nil {
			return formats[0].FormatValue(val), typedValue(val)
		}
	}

	// Per-expression formatting: parse text into literal and expression tokens,
	// evaluate each expression with Report.Calc() to get a typed value, and
	// apply the format. Mirrors C# TextObject.GetData() loop (TextObject.cs:1650-1669).
	tokens := expr.Parse(text)
	if tokens == nil {
		return text, nil
	}

	var sb strings.Builder
	exprIndex := -1
	for _, tok := range tokens {
		if !tok.IsExpr {
			sb.WriteString(tok.Value)
			continue
		}
		exprIndex++
		// Evaluate expression to get a typed value (e.g. time.Time, float64).
		val, err := e.report.Calc("[" + tok.Value + "]")
		if err != nil {
			sb.WriteString("[")
			sb.WriteString(tok.Value)
			sb.WriteString("]")
			continue
		}
		// Apply the format to the typed value.
		f := formats[0]
		if exprIndex < len(formats) {
			f = formats[exprIndex]
		}
		sb.WriteString(f.FormatValue(val))
	}
	return sb.String(), nil
}

// typedValue returns v as int64, float64 or time.Time, or nil when it is
// something else. Text stays text: data.CoerceNumeric has already turned the
// numbers in text columns into numeric values.
func typedValue(v any) any {
	switch t := v.(type) {
	case time.Time, int64, float64:
		return t
	case int:
		return int64(t)
	case int32:
		return int64(t)
	case int16:
		return int64(t)
	case int8:
		return int64(t)
	case uint8:
		return int64(t)
	case uint16:
		return int64(t)
	case uint32:
		return int64(t)
	case float32:
		// The decimal value, not 0.10000000149 for 0.1.
		f, _ := strconv.ParseFloat(strconv.FormatFloat(float64(t), 'g', -1, 32), 64)
		return f
	}
	return nil
}

// isSingleBracketExpr reports whether s is enclosed in a single balanced
// outermost [...] pair (possibly with nested brackets inside), for example:
//
//	"[FieldName]"                                    → true
//	"[[Field1] * [Field2]]"                          → true
//	"[Field1] + [Field2]"                            → false (two separate expressions)
//	"Hello [Name]!"                                  → false (literal prefix)
func isSingleBracketExpr(s string) bool {
	if len(s) < 2 || s[0] != '[' || s[len(s)-1] != ']' {
		return false
	}
	depth := 0
	for i, ch := range s {
		if ch == '[' {
			depth++
		} else if ch == ']' {
			depth--
			if depth == 0 && i < len(s)-1 {
				return false
			}
		}
	}
	return true
}

// renderBarcode renders a BarcodeBase to an image.Image using the Render method
// exposed by BaseBarcodeImpl embedders.
func renderBarcode(bc barcode.BarcodeBase, width, height int) (image.Image, error) {
	type renderer interface {
		Render(width, height int) (image.Image, error)
	}
	if r, ok := bc.(renderer); ok {
		return r.Render(width, height)
	}
	return nil, fmt.Errorf("barcode type %T does not implement Render", bc)
}

// decodeSvgData decodes an SVG source stored as either:
//   - raw UTF-8 SVG XML (starts with '<')
//   - base64-encoded SVG XML
//
// Returns the raw SVG bytes, or nil on failure.
func decodeSvgData(s string) []byte {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "<") {
		return []byte(s)
	}
	// Try standard and URL-safe base64.
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return b
	}
	if b, err := base64.URLEncoding.DecodeString(s); err == nil {
		return b
	}
	return nil
}

// anyToBool converts any value to bool following C# Variant.CBln() coercion rules:
//   - nil / "": false
//   - bool: direct
//   - numeric (int*, uint*, float*): non-zero → true
//   - string: normalised to lowercase, then compared against known truthy/falsy sets;
//     unknown non-empty strings default to true (matches C# final "return true")
//   - other non-nil: true (matches C# CBln final "return true")
//
// Mirrors FastReport.Utils.Variant.ToBoolean() / CBln() (Variant.cs lines 338-1784).
func anyToBool(v any) bool {
	if v == nil {
		return false
	}
	switch val := v.(type) {
	case bool:
		return val
	case int:
		return val != 0
	case int8:
		return val != 0
	case int16:
		return val != 0
	case int32:
		return val != 0
	case int64:
		return val != 0
	case uint:
		return val != 0
	case uint8:
		return val != 0
	case uint16:
		return val != 0
	case uint32:
		return val != 0
	case uint64:
		return val != 0
	case float32:
		return val != 0
	case float64:
		return val != 0
	case string:
		s := strings.ToLower(strings.TrimSpace(val))
		if s == "" || s == "false" || s == "f" || s == "0" || s == "0.0" ||
			s == "no" || s == "n" || s == "off" || s == "negative" || s == "neg" ||
			s == "disabled" || s == "incorrect" || s == "wrong" || s == "left" {
			return false
		}
		// Explicitly truthy values.
		if s == "true" || s == "t" || s == "1" || s == "-1" ||
			s == "yes" || s == "y" || s == "on" || s == "positive" || s == "pos" ||
			s == "enabled" || s == "correct" || s == "right" {
			return true
		}
		// Unknown non-empty string → true (mirrors C# CBln's default return true).
		return true
	}
	// Unknown non-nil type → true (mirrors C# CBln final "return true").
	return true
}

// extractBarcodeModules converts a barcode image to a boolean module matrix
// by sampling it 1 pixel per matrix cell. Each true entry represents a dark
// (black) module. This is only reliable when img was rendered large enough
// that each logical barcode module covers several pixels — at low
// resolution, thin white gaps between bars blend into neighbouring dark
// pixels and the per-pixel luminance threshold biases heavily toward "dark"
// (see barcodeModulesFor, which guards against this).
func extractBarcodeModules(img image.Image) [][]bool {
	if img == nil {
		return nil
	}
	bounds := img.Bounds()
	w := bounds.Max.X - bounds.Min.X
	h := bounds.Max.Y - bounds.Min.Y
	if w <= 0 || h <= 0 {
		return nil
	}
	modules := make([][]bool, h)
	for y := 0; y < h; y++ {
		modules[y] = make([]bool, w)
		for x := 0; x < w; x++ {
			c := img.At(bounds.Min.X+x, bounds.Min.Y+y)
			r, g, b, a := c.RGBA()
			// Transparent pixels are white/empty — barcode bars are drawn on
			// a transparent background, so alpha must be checked first.
			// Treat opaque pixels with luminance < 50% as dark modules.
			lum := (r + g + b) / 3
			modules[y][x] = a >= 0x8000 && lum < 0x7FFF
		}
	}
	return modules
}

// barcodeModuleMinPx is the minimum internal render resolution (pixels, per
// axis) used when a module matrix must be sampled from a raster image. Below
// this, per-pixel luminance sampling systematically biases dark (confirmed
// empirically: e.g. PDF417 sampled at 15x15 comes out ~100% dark), which is
// what makes small barcodes render as solid black rectangles in PDF output.
// 100px keeps sampled results within a few points of their fully-converged
// value for both 1D (Code128) and raster 2D (MaxiCode) fallback types,
// without inflating render resolution (and PDF file size) more than needed.
const barcodeModuleMinPx = 100

// barcodeModulesFor returns the boolean module matrix used for PDF vector
// rendering (preview.PreparedObject.BarcodeModules).
//
// Matrix-based barcode types (QR, DataMatrix, GS1 DataMatrix, Aztec, PDF417,
// Swiss QR, ...) expose their true logical module grid via GetMatrix(); that
// is used directly, so the result is exact and independent of the object's
// on-page render size — this is the "extract logical modules directly" fix.
//
// Barcode types without GetMatrix (1D linear codes, MaxiCode, GS1 DataBar)
// fall back to sampling a raster render, boosting the render resolution
// first when img is smaller than barcodeModuleMinPx — this is the
// "increase render resolution" fix — so per-pixel sampling stays reliable
// even when the object is displayed small on the page.
func barcodeModulesFor(bc barcode.BarcodeBase, img image.Image, w, h int) [][]bool {
	type matrixProvider interface {
		GetMatrix() ([][]bool, int, int)
	}
	if mp, ok := bc.(matrixProvider); ok {
		if matrix, rows, cols := mp.GetMatrix(); rows > 0 && cols > 0 && len(matrix) > 0 {
			return matrix
		}
	}
	if w < barcodeModuleMinPx || h < barcodeModuleMinPx {
		bw, bh := w, h
		if bw < barcodeModuleMinPx {
			bw = barcodeModuleMinPx
		}
		if bh < barcodeModuleMinPx {
			bh = barcodeModuleMinPx
		}
		if boosted, err := renderBarcode(bc, bw, bh); err == nil && boosted != nil {
			return extractBarcodeModules(boosted)
		}
	}
	return extractBarcodeModules(img)
}
