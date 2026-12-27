package engine

import (
	"strings"

	"github.com/andrewloable/go-fastreport/band"
	"github.com/andrewloable/go-fastreport/matrix"
	"github.com/andrewloable/go-fastreport/object"
	"github.com/andrewloable/go-fastreport/preview"
	"github.com/andrewloable/go-fastreport/report"
	"github.com/andrewloable/go-fastreport/utils"
)

// ── Soft page breaks ──────────────────────────────────────────────────────────

// BreakBand handles a soft page break for b.
//
// When CanBreak=true it renders as much of the band as fits in FreeSpace on the
// current page and continues on as many new pages as the rest needs. When
// CanBreak=false or the band fits, the whole band moves to the next page first.
func (e *ReportEngine) BreakBand(b *band.BandBase) {
	height := e.CalcBandHeight(b)
	breakHere := b.CanBreak() && e.FreeSpace() > 0 && height > e.FreeSpace()
	if !breakHere {
		e.startNewPageForCurrent()
	}
	if e.preparedPages == nil {
		e.AdvanceY(height)
		return
	}
	pb := &preview.PreparedBand{
		Name:          b.Name(),
		Top:           e.curY,
		Height:        height,
		NotExportable: !b.Exportable(),
	}
	e.populateBandObjects(b, pb)
	if height > e.FreeSpace() {
		e.splitPreparedBandAcrossPages(pb, breakHere, e.startNewPageForCurrent)
		return
	}
	_ = e.preparedPages.AddBand(pb)
	e.AdvanceY(height)
}

// splitPreparedBandAcrossPages splits a PreparedBand whose content exceeds
// the current page's free space into multiple pages. Objects are partitioned
// by their vertical position: those fitting above the break line stay on the
// current page, the rest shift to subsequent pages.
//
// When mayMove is true and nothing fits above the first break line, the band is
// moved to the next page before it is split. nextPage ends the page or column.
// C# ref: BreakBand → BandBase.Break(), TableBase.Break() row-level splitting.
func (e *ReportEngine) splitPreparedBandAcrossPages(pb *preview.PreparedBand, mayMove bool, nextPage func()) {
	startX := e.curX
	remaining := pb.Height
	offset := float32(0) // cumulative Y offset into the original band
	fixedH := pb.FixedHeaderHeight

	// Collect fixed header objects (objects within the fixed header area).
	var headerObjs []preview.PreparedObject
	if fixedH > 0 {
		for _, po := range pb.Objects {
			if po.Top+po.Height <= fixedH {
				headerObjs = append(headerObjs, po)
			}
		}
	}

	isFirst := true
	for remaining > 0 {
		avail := e.FreeSpace() // already deducts footer height
		if avail <= 0 {
			avail = e.pageHeight - e.PageFooterHeight()
		}

		// On continuation pages, reserve space for the repeated header.
		headerOffset := float32(0)
		if !isFirst && fixedH > 0 {
			avail -= fixedH
			headerOffset = fixedH
		}
		if avail <= 0 {
			avail = 1 // safety: at least 1px to avoid infinite loop
		}

		breakLine := offset + avail
		if breakLine > offset+remaining {
			breakLine = offset + remaining
		}

		// Snap break line to row boundaries: if any object straddles the
		// break line, pull it down to that object's top so rows aren't cut.
		// This matches C# TableBase.Break() which breaks at row boundaries.
		// Objects with IgnoreForRowSnap=true (e.g. full-table-height container
		// divs like sectionBorder/sectionBg) are excluded so they don't pull
		// the break line to their top and create empty first-page slices.
		// Text that has room for at least one line above the break line is split.
		// Lowering the line can make it cross another object, so repeat until it
		// is stable (C# BandBase.Break). An object that starts at the slice top
		// cannot be moved further down.
		for stable := false; !stable; {
			stable = true
			for _, po := range pb.Objects {
				if !po.IgnoreForRowSnap && po.Top > offset && po.Top < breakLine && po.Top+po.Height > breakLine && !textCanBreakAt(&po, breakLine) {
					breakLine = po.Top
					stable = false
				}
			}
		}

		if isFirst && mayMove {
			mayMove = false
			if !anythingFitsAbove(pb, breakLine) {
				nextPage()
				continue
			}
		}

		sliceH := breakLine - offset

		// Build a PreparedBand for this page's slice.
		slice := &preview.PreparedBand{
			Name:          pb.Name,
			Left:          pb.Left,
			Top:           e.curY,
			Height:        sliceH + headerOffset,
			Width:         pb.Width,
			NotExportable: pb.NotExportable,
		}

		// On continuation pages, prepend fixed header objects.
		if !isFirst && fixedH > 0 {
			for _, hpo := range headerObjs {
				slice.Objects = append(slice.Objects, hpo)
			}
		}

		var grown []growth
		for i, po := range pb.Objects {
			objTop := po.Top
			objBot := po.Top + po.Height
			if objBot <= offset || objTop >= breakLine {
				continue // entirely outside this slice
			}
			clone := po
			if objTop < offset {
				clone.Height -= offset - objTop
				clone.Top = headerOffset
			} else {
				clone.Top = objTop - offset + headerOffset
			}
			if objBot > breakLine {
				clone.Height = breakLine - objTop
				if objTop < offset {
					clone.Height = sliceH
				}
			}
			if objBot > breakLine && po.CanBreak {
				head, rest := splitPreparedText(&po, breakLine)
				clone.Text = head
				midParagraph := rest != "" && !endsParagraph(&po, head)
				if midParagraph && po.HorzAlign == int(object.HorzAlignJustify) {
					clone.ForceJustify = true
				}
				if by := setTextRest(&pb.Objects[i], rest, midParagraph, breakLine); by > 0 {
					grown = append(grown, growth{objBot, by})
				}
			}
			slice.Objects = append(slice.Objects, clone)
		}

		growBelow(pb, grown)

		// A break can continue in another column.
		if dx := e.curX - startX; dx != 0 {
			slice.Left += dx
			for i := range slice.Objects {
				slice.Objects[i].Left += dx
			}
		}

		_ = e.preparedPages.AddBand(slice)
		e.AdvanceY(sliceH + headerOffset)

		offset = breakLine
		remaining = pb.Height - offset
		isFirst = false

		if remaining > 0 {
			nextPage()
		}
	}
}

// hasResultTable reports whether b holds a matrix, which C# prints as a
// TableResult with its own page breaks (GeneratePages).
func hasResultTable(b *band.BandBase) bool {
	for i := 0; i < b.Objects().Len(); i++ {
		switch b.Objects().Get(i).(type) {
		case *matrix.MatrixObject, *object.AdvMatrixObject:
			return true
		}
	}
	return false
}

// anythingFitsAbove reports whether pb can be broken at breakLine: at least one
// object ends above the line, or is text that can be split there, and no other
// object crosses it. Mirrors the result of C#
// BandBase.Break.
func anythingFitsAbove(pb *preview.PreparedBand, breakLine float32) bool {
	fits := false
	for _, po := range pb.Objects {
		if po.IgnoreForRowSnap || po.Top >= breakLine {
			continue
		}
		if po.Top+po.Height > breakLine && !textCanBreakAt(&po, breakLine) {
			return false
		}
		fits = true
	}
	return fits
}

// preparedLineHeight returns the distance between two text lines of po.
// C# ref: HtmlTextRenderer.cs Line.CalcMetrics (lines 1670-1684).
func preparedLineHeight(po *preview.PreparedObject) float32 {
	h := utils.FontLineHeight(po.Font)
	if po.ParagraphLineSpacing > 0 {
		switch po.ParagraphLineSpacingType {
		case 1: // AtLeast
			return max(h, po.ParagraphLineSpacing)
		case 2: // Exactly
			return po.ParagraphLineSpacing
		case 3: // Multiple
			return h * po.ParagraphLineSpacing
		}
	}
	if po.LineHeight > 0 {
		return po.LineHeight
	}
	return h
}

// preparedTextIsHtml reports whether the text of po contains HTML tags.
func preparedTextIsHtml(po *preview.PreparedObject) bool {
	return po.TextRenderType == int(object.TextRenderTypeHtmlTags) ||
		po.TextRenderType == int(object.TextRenderTypeHtmlParagraph)
}

// preparedTextWidth returns the width po's text is wrapped at (0 = no wrap).
func preparedTextWidth(po *preview.PreparedObject) float32 {
	if !po.WordWrap {
		return 0
	}
	return max(1, po.Width-po.PaddingLeft-po.PaddingRight)
}

// linesAbove returns the number of whole lines of po that fit above breakLine.
func linesAbove(po *preview.PreparedObject, breakLine float32) int {
	h := breakLine - po.Top - po.PaddingTop - po.PaddingBottom
	return int((h + 0.01) / preparedLineHeight(po))
}

// textCanBreakAt mirrors the result of C# TextObject.Break: true when po is
// breakable text with room for at least one line above breakLine.
func textCanBreakAt(po *preview.PreparedObject, breakLine float32) bool {
	return po.CanBreak && (po.Text == "" || linesAbove(po, breakLine) > 0)
}

// splitPreparedText returns the lines of po above breakLine and the rest. It
// takes at least one line, so that a caller that cannot move po makes progress.
// C# ref: TextObject.BreakText.
func splitPreparedText(po *preview.PreparedObject, breakLine float32) (head, rest string) {
	split := utils.SplitText
	if preparedTextIsHtml(po) {
		split = utils.SplitHtmlText
	}
	return split(po.Text, po.Font, preparedTextWidth(po), max(1, linesAbove(po, breakLine)))
}

// endsParagraph reports whether head, the first part of po's text, ends with a
// line break.
func endsParagraph(po *preview.PreparedObject, head string) bool {
	if preparedTextIsHtml(po) {
		lines := utils.NewHtmlTextRenderer(head, po.Font, po.TextColor).Lines()
		return len(lines[len(lines)-1].Runs) == 0
	}
	return strings.HasSuffix(head, "\n") || strings.HasSuffix(head, "\r")
}

// growth is the amount by which an object that ended at bottom has grown.
type growth struct{ bottom, by float32 }

// growBelow moves the objects of pb below grown ones down and grows pb.
func growBelow(pb *preview.PreparedBand, grown []growth) {
	if len(grown) == 0 {
		return
	}
	for i := range pb.Objects {
		po := &pb.Objects[i]
		if po.IgnoreForRowSnap {
			continue
		}
		// ponytail: moves everything below, prepared objects do not know their ShiftMode.
		shift := float32(0)
		for _, g := range grown {
			if po.Top >= g.bottom-0.1 { // float32 rounding adds up in tall bands
				shift = max(shift, g.by)
			}
		}
		po.Top += shift
		pb.Height = max(pb.Height, po.Top+po.Height)
	}
}

// setTextRest reduces po to the rest of its text, which starts at breakLine. As
// whole lines stay above the line, the rest can need more room than is left: po
// then grows by the returned amount.
// C# ref: BandBase.Break (breakComp.CanGrow = true) and ReportEngine.BreakBand
// (breakTo.CalcHeight()).
func setTextRest(po *preview.PreparedObject, rest string, midParagraph bool, breakLine float32) float32 {
	oldBottom := po.Top + po.Height
	if midParagraph {
		// The rest continues a paragraph (C# ParagraphFormat.SkipFirstLineIndent).
		po.ParagraphOffset = 0
		po.ParagraphFirstLineIndent = 0
	}
	po.Text = rest
	po.Top = breakLine
	po.Height = oldBottom - breakLine
	if rest == "" {
		return 0
	}
	var textH float32
	measured := strings.TrimRight(rest, "\r\n")
	if preparedTextIsHtml(po) {
		textH = utils.NewHtmlTextRenderer(measured, po.Font, po.TextColor).MeasureHeight(preparedTextWidth(po))
	} else {
		_, textH = utils.MeasureText(measured, po.Font, preparedTextWidth(po))
	}
	textH *= preparedLineHeight(po) / utils.FontLineHeight(po.Font)
	grow := textH + po.PaddingTop + po.PaddingBottom + 1 - po.Height // +1 as in CalcSize
	if grow <= 0 {
		return 0
	}
	po.Height += grow
	return grow
}

// objTopBottom returns the Top and Bottom (Top+Height) of any report object
// that exposes Top() and Height() via the ComponentBase interface.
func objTopBottom(obj report.Base) (top, bottom float32) {
	type positioned interface {
		Top() float32
		Height() float32
	}
	if p, ok := obj.(positioned); ok {
		t := p.Top()
		return t, t + p.Height()
	}
	return 0, 0
}

// objCanBreak returns true if obj is a BreakableComponent with CanBreak=true.
func objCanBreak(obj report.Base) bool {
	type breakable interface {
		CanBreak() bool
	}
	if b, ok := obj.(breakable); ok {
		return b.CanBreak()
	}
	return false
}

// splitPopulateTop builds PreparedObjects for the portion of the band's objects
// that falls above (or at) the breakLine.
func (e *ReportEngine) splitPopulateTop(objs *report.ObjectCollection, pb *preview.PreparedBand, breakLine float32) {
	if objs == nil {
		return
	}
	for i := 0; i < objs.Len(); i++ {
		obj := objs.Get(i)
		top, bottom := objTopBottom(obj)
		if top >= breakLine {
			continue // entirely below breakLine — skip
		}
		po := e.buildPreparedObject(obj)
		if po == nil {
			continue
		}
		if bottom > breakLine {
			// Object crosses breakLine — clip height to what fits.
			po.Height = breakLine - top
		}
		pb.Objects = append(pb.Objects, *po)
	}
}

// splitPopulateBottom builds PreparedObjects for the portion of the band's objects
// that falls below the breakLine, adjusting their Top coordinates to start at 0.
func (e *ReportEngine) splitPopulateBottom(objs *report.ObjectCollection, pb *preview.PreparedBand, breakLine float32) {
	if objs == nil {
		return
	}
	for i := 0; i < objs.Len(); i++ {
		obj := objs.Get(i)
		top, bottom := objTopBottom(obj)
		if bottom <= breakLine {
			continue // entirely above breakLine — skip
		}
		po := e.buildPreparedObject(obj)
		if po == nil {
			continue
		}
		if top < breakLine {
			// Object straddles the line — its remainder starts at 0.
			po.Height = bottom - breakLine
			po.Top = 0
		} else {
			// Entirely below breakLine — shift top up by breakLine.
			po.Top = top - breakLine
		}
		pb.Objects = append(pb.Objects, *po)
	}
}

// ── Hard page breaks ──────────────────────────────────────────────────────────

// pageBreaker is a local interface matching objects that expose PageBreak().
type pageBreaker interface {
	PageBreak() bool
	Top() float32
}

// BandHasHardPageBreaks returns true when any object in b has PageBreak=true.
func (e *ReportEngine) BandHasHardPageBreaks(b *band.BandBase) bool {
	for i := 0; i < b.Objects().Len(); i++ {
		obj := b.Objects().Get(i)
		if pb, ok := obj.(pageBreaker); ok && pb.PageBreak() {
			return true
		}
	}
	return false
}

// SplitHardPageBreaks splits b at the positions of objects with PageBreak=true
// and returns the resulting band parts.
//
// The algorithm mirrors C# ReportEngine.SplitHardPageBreaks exactly:
// iterate objects in order; when a PageBreak object is encountered, finish
// the current part (if any) and start a new one with StartNewPage=true and
// FirstRowStartsNewPage=true. Every object (including the PageBreak one) is
// added to the current part with its Top adjusted relative to the part offset.
//
// If there are no hard breaks, a single-element slice containing the original
// band is returned.
func (e *ReportEngine) SplitHardPageBreaks(b *band.BandBase) []*band.BandBase {
	// Quick check: any PageBreak objects at all?
	hasBreak := false
	for i := 0; i < b.Objects().Len(); i++ {
		if pb, ok := b.Objects().Get(i).(pageBreaker); ok && pb.PageBreak() {
			hasBreak = true
			break
		}
	}
	if !hasBreak {
		return []*band.BandBase{b}
	}

	var parts []*band.BandBase
	var currentPart *band.BandBase
	offsetY := float32(0)

	for i := 0; i < b.Objects().Len(); i++ {
		obj := b.Objects().Get(i)

		// Check if this object triggers a page break.
		pb, isPageBreak := obj.(pageBreaker)
		if isPageBreak && pb.PageBreak() {
			// End the current part.
			if currentPart != nil {
				currentPart.SetHeight(pb.Top() - offsetY)
			}
			currentPart = nil
			offsetY = pb.Top()
		}

		// Start a new part if needed.
		if currentPart == nil {
			currentPart = band.NewBandBase()
			currentPart.SetName(b.Name())
			currentPart.SetVisible(true)
			currentPart.SetWidth(b.Width())
			currentPart.SetCanBreak(b.CanBreak())
			if isPageBreak && pb.PageBreak() {
				currentPart.SetStartNewPage(true)
				currentPart.SetFirstRowStartsNewPage(true)
			}
			parts = append(parts, currentPart)
		}

		// Clone the object into the current part with adjusted Top.
		// We add it to the part's Objects collection so showBand renders it.
		type settableTop interface {
			Top() float32
			SetTop(float32)
		}
		if st, ok := obj.(settableTop); ok {
			st.SetTop(st.Top() - offsetY)
		}
		currentPart.Objects().Add(obj)
	}

	// Set height of the last part.
	if currentPart != nil {
		currentPart.SetHeight(b.Height() - offsetY)
	}
	return parts
}

// ShowBandWithPageBreaks renders band b, handling any hard page breaks.
// This wraps showBand (in pages.go) to intercept bands that contain
// objects with PageBreak=true.
//
// SplitHardPageBreaks mutates object Top values in-place (Go lacks Activator.CreateInstance
// to clone arbitrary objects like C# does). We save the originals here and restore them
// after rendering so the source band is not permanently modified.
// Mirrors C# ReportEngine.Break.cs SplitHardPageBreaks cloneObj.Top = c.Top - offsetY.
func (e *ReportEngine) ShowBandWithPageBreaks(b *band.BandBase) {
	if e.BandHasHardPageBreaks(b) {
		// Save original Top values before SplitHardPageBreaks mutates them.
		type topSaver interface {
			Top() float32
			SetTop(float32)
		}
		n := b.Objects().Len()
		origTops := make([]float32, n)
		for i := 0; i < n; i++ {
			if ts, ok := b.Objects().Get(i).(topSaver); ok {
				origTops[i] = ts.Top()
			}
		}

		for _, part := range e.SplitHardPageBreaks(b) {
			if part.StartNewPage() {
				e.startNewPageForCurrent()
			}
			e.showBand(part)
		}

		// Restore original Top values so the source band is not permanently modified.
		for i := 0; i < n; i++ {
			if ts, ok := b.Objects().Get(i).(topSaver); ok {
				ts.SetTop(origTops[i])
			}
		}
	} else {
		e.showBand(b)
	}
}
