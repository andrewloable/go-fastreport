package report

import (
	"math"
	"strings"

	"github.com/andrewloable/go-fastreport/style"
)

// AnchorStyle specifies which edges of the parent an object is anchored to.
type AnchorStyle int

const (
	// AnchorNone means no anchoring.
	AnchorNone AnchorStyle = 0
	// AnchorLeft anchors to the left edge.
	AnchorLeft AnchorStyle = 1
	// AnchorTop anchors to the top edge.
	AnchorTop AnchorStyle = 2
	// AnchorRight anchors to the right edge.
	AnchorRight AnchorStyle = 4
	// AnchorBottom anchors to the bottom edge.
	AnchorBottom AnchorStyle = 8
	// AnchorDefault is the default anchor (Left+Top).
	AnchorDefault AnchorStyle = AnchorLeft | AnchorTop
)

// DockStyle specifies how an object is docked within its parent.
type DockStyle int

const (
	// DockNone means no docking.
	DockNone DockStyle = iota
	// DockLeft docks to the left edge.
	DockLeft
	// DockTop docks to the top edge.
	DockTop
	// DockRight docks to the right edge.
	DockRight
	// DockBottom docks to the bottom edge.
	DockBottom
	// DockFill fills the entire parent.
	DockFill
)

// Rect represents a bounding rectangle in pixel coordinates.
type Rect struct {
	Left, Top, Width, Height float32
}

// Right returns Left + Width.
func (r Rect) Right() float32 { return r.Left + r.Width }

// Bottom returns Top + Height.
func (r Rect) Bottom() float32 { return r.Top + r.Height }

// ComponentBase provides positioning, sizing, visibility, and docking
// properties for all report components. It is the Go equivalent of
// FastReport.ComponentBase.
//
// Coordinates are stored in screen pixels. Use the units package for
// conversion to/from other measurement systems.
type ComponentBase struct {
	BaseObject

	left   float32
	top    float32
	width  float32
	height float32

	anchor  AnchorStyle
	dock    DockStyle
	visible bool

	visibleExpression   string
	printable           bool
	printableExpression string
	groupIndex          int

	// tag is the string-typed Tag field from C# ComponentBase.Tag.
	// It is distinct from BaseObject.tag (type any, runtime-only, never serialized).
	// C# reference: ComponentBase.cs field "private string tag" and
	// Serialize() "if (Tag != c.Tag) writer.WriteStr("Tag", Tag)".
	tag string

	// defaults holds the property defaults of the object's type, see
	// ReportComponentBase.SetTypeDefaults.
	defaults typeDefaults
}

// typeDefaults holds properties whose default differs between object types.
// Like C#, only values that differ from the default are saved.
type typeDefaults struct {
	width, height      float32
	canGrow, canShrink bool
	shiftMode          ShiftMode
	border             *style.Border // nil for a plain new Border
}

// NewComponentBase creates a ComponentBase with default values:
// visible=true, printable=true, anchor=AnchorDefault.
func NewComponentBase() *ComponentBase {
	c := &ComponentBase{
		BaseObject: *NewBaseObject(),
		visible:    true,
		printable:  true,
		anchor:     AnchorDefault,
	}
	return c
}

// Left returns the x coordinate relative to the parent, in pixels.
func (c *ComponentBase) Left() float32 { return c.left }

// SetLeft sets the x coordinate, rounded to 2 decimal places.
func (c *ComponentBase) SetLeft(v float32) { c.left = roundF(v) }

// Top returns the y coordinate relative to the parent, in pixels.
func (c *ComponentBase) Top() float32 { return c.top }

// SetTop sets the y coordinate, rounded to 2 decimal places.
func (c *ComponentBase) SetTop(v float32) { c.top = roundF(v) }

// Width returns the width in pixels.
func (c *ComponentBase) Width() float32 { return c.width }

// SetWidth sets the width, rounded to 2 decimal places.
func (c *ComponentBase) SetWidth(v float32) { c.width = roundF(v) }

// Height returns the height in pixels.
func (c *ComponentBase) Height() float32 { return c.height }

// SetHeight sets the height, rounded to 2 decimal places.
func (c *ComponentBase) SetHeight(v float32) { c.height = roundF(v) }

// Right returns Left + Width.
func (c *ComponentBase) Right() float32 { return c.left + c.width }

// Bottom returns Top + Height.
func (c *ComponentBase) Bottom() float32 { return c.top + c.height }

// Bounds returns the bounding Rect.
func (c *ComponentBase) Bounds() Rect {
	return Rect{Left: c.left, Top: c.top, Width: c.width, Height: c.height}
}

// SetBounds sets all four layout properties at once.
func (c *ComponentBase) SetBounds(r Rect) {
	c.left = roundF(r.Left)
	c.top = roundF(r.Top)
	c.width = roundF(r.Width)
	c.height = roundF(r.Height)
}

// Positioned is satisfied by any object that reports its absolute screen
// coordinates. Used by AbsLeft/AbsTop to traverse the parent chain.
type Positioned interface {
	AbsLeft() float32
	AbsTop() float32
}

// AbsLeft returns the absolute x coordinate (accumulated from all parents).
func (c *ComponentBase) AbsLeft() float32 {
	if p, ok := c.parent.(Positioned); ok {
		return c.left + p.AbsLeft()
	}
	return c.left
}

// AbsTop returns the absolute y coordinate (accumulated from all parents).
func (c *ComponentBase) AbsTop() float32 {
	if p, ok := c.parent.(Positioned); ok {
		return c.top + p.AbsTop()
	}
	return c.top
}

// AbsRight returns AbsLeft + Width.
func (c *ComponentBase) AbsRight() float32 { return c.AbsLeft() + c.width }

// AbsBottom returns AbsTop + Height.
func (c *ComponentBase) AbsBottom() float32 { return c.AbsTop() + c.height }

// AbsBounds returns the absolute bounding rectangle of the component.
// It accumulates Left/Top coordinates from all ancestor components.
// C# reference: ComponentBase.cs "public RectangleF AbsBounds" (line 48-51).
func (c *ComponentBase) AbsBounds() Rect {
	return Rect{Left: c.AbsLeft(), Top: c.AbsTop(), Width: c.width, Height: c.height}
}

// Visible returns whether the component is visible.
func (c *ComponentBase) Visible() bool { return c.visible }

// SetVisible sets the visibility.
func (c *ComponentBase) SetVisible(v bool) { c.visible = v }

// VisibleExpression returns the expression controlling visibility.
func (c *ComponentBase) VisibleExpression() string { return c.visibleExpression }

// SetVisibleExpression sets the visibility expression.
func (c *ComponentBase) SetVisibleExpression(expr string) { c.visibleExpression = expr }

// Printable returns whether the component is printed in the output.
func (c *ComponentBase) Printable() bool { return c.printable }

// SetPrintable sets the printable flag.
func (c *ComponentBase) SetPrintable(v bool) { c.printable = v }

// PrintableExpression returns the expression controlling printability.
func (c *ComponentBase) PrintableExpression() string { return c.printableExpression }

// SetPrintableExpression sets the printable expression.
func (c *ComponentBase) SetPrintableExpression(expr string) { c.printableExpression = expr }

// Anchor returns the anchor style.
func (c *ComponentBase) Anchor() AnchorStyle { return c.anchor }

// SetAnchor sets the anchor style.
func (c *ComponentBase) SetAnchor(a AnchorStyle) { c.anchor = a }

// Dock returns the dock style.
func (c *ComponentBase) Dock() DockStyle { return c.dock }

// SetDock sets the dock style.
func (c *ComponentBase) SetDock(d DockStyle) { c.dock = d }

// GroupIndex returns the group index (for designer grouping).
func (c *ComponentBase) GroupIndex() int { return c.groupIndex }

// SetGroupIndex sets the group index.
func (c *ComponentBase) SetGroupIndex(idx int) { c.groupIndex = idx }

// TagStr returns the string tag associated with this component.
// This is the Go equivalent of C# ComponentBase.Tag (a string-typed field
// initialized to "", serialised as "Tag" in the FRX stream).
// It is distinct from BaseObject.Tag() which holds an arbitrary runtime value.
// C# reference: ComponentBase.cs "private string tag" / "public string Tag".
func (c *ComponentBase) TagStr() string { return c.tag }

// SetTagStr sets the string tag.
func (c *ComponentBase) SetTagStr(s string) { c.tag = s }

// Assign copies all ComponentBase fields from src into c.
// It is the Go equivalent of C# ComponentBase.Assign(Base source).
// C# reference: ComponentBase.cs lines 437-453.
func (c *ComponentBase) Assign(src *ComponentBase) {
	if src == nil {
		return
	}
	c.left = src.left
	c.top = src.top
	c.width = src.width
	c.height = src.height
	c.anchor = src.anchor
	c.dock = src.dock
	c.visible = src.visible
	c.visibleExpression = src.visibleExpression
	c.printable = src.printable
	c.printableExpression = src.printableExpression
	c.groupIndex = src.groupIndex
	c.tag = src.tag
}

// GetExpressions returns the list of expression strings defined on this
// component. It is the Go equivalent of C# ComponentBase.GetExpressions().
//
// Bracket-delimited references of the form [expr] are stripped of their
// brackets so the expression engine can evaluate them directly.
// The special literals "true" and "false" are normalised to lower-case.
//
// C# reference: ComponentBase.cs lines 498-529.
func (c *ComponentBase) GetExpressions() []string {
	var exprs []string
	if c.visibleExpression != "" {
		exprs = append(exprs, fixExpressionBrackets(c.visibleExpression))
	}
	if c.printableExpression != "" {
		exprs = append(exprs, fixExpressionBrackets(c.printableExpression))
	}
	return exprs
}

// fixExpressionBrackets strips enclosing square brackets from an expression
// and normalises the literals "true"/"false" to lower-case.
// C# equivalent: Code.CodeUtils.FixExpressionWithBrackets (ComponentBase.cs line 510).
func fixExpressionBrackets(expr string) string {
	expr = strings.TrimSpace(expr)
	if strings.HasPrefix(expr, "[") && strings.HasSuffix(expr, "]") {
		expr = expr[1 : len(expr)-1]
	}
	lower := strings.ToLower(expr)
	if lower == "true" || lower == "false" {
		return lower
	}
	return expr
}

// CalcVisibleExpression evaluates expression using the provided calc function
// and returns the boolean result. It is the Go equivalent of C#
// ComponentBase.CalcVisibleExpression(string expression).
//
// The calc function receives the bracket-fixed expression and should return
// (value, error). A nil result or a non-bool result causes the method to
// return true (show component by default).
//
// C# reference: ComponentBase.cs lines 536-563.
func (c *ComponentBase) CalcVisibleExpression(expression string, calc func(string) (any, error)) bool {
	if expression == "" {
		return true
	}
	fixed := fixExpressionBrackets(expression)
	val, err := calc(fixed)
	if err != nil || val == nil {
		return true
	}
	if b, ok := val.(bool); ok {
		return b
	}
	return true
}

// SetTypeDefaults takes the current size as the default of the object's type,
// see ReportComponentBase.SetTypeDefaults.
func (c *ComponentBase) SetTypeDefaults() {
	c.defaults.width, c.defaults.height = c.width, c.height
}

// Serialize writes ComponentBase properties that differ from defaults.
func (c *ComponentBase) Serialize(w Writer) error {
	if err := c.BaseObject.Serialize(w); err != nil {
		return err
	}
	if c.left != 0 {
		w.WriteFloat("Left", c.left)
	}
	if c.top != 0 {
		w.WriteFloat("Top", c.top)
	}
	if c.width != c.defaults.width {
		w.WriteFloat("Width", c.width)
	}
	if c.height != c.defaults.height {
		w.WriteFloat("Height", c.height)
	}
	if !c.visible {
		w.WriteBool("Visible", false)
	}
	if !c.printable {
		w.WriteBool("Printable", false)
	}
	if c.visibleExpression != "" {
		w.WriteStr("VisibleExpression", c.visibleExpression)
	}
	if c.printableExpression != "" {
		w.WriteStr("PrintableExpression", c.printableExpression)
	}
	if c.anchor != AnchorDefault {
		w.WriteStr("Anchor", FormatEnum(int(c.anchor), anchorValues))
	}
	if c.dock != DockNone {
		w.WriteStr("Dock", FormatEnum(int(c.dock), dockValues))
	}
	if c.groupIndex != 0 {
		w.WriteInt("GroupIndex", c.groupIndex)
	}
	if c.tag != "" {
		w.WriteStr("Tag", c.tag)
	}
	return nil
}

// Deserialize reads ComponentBase properties.
func (c *ComponentBase) Deserialize(r Reader) error {
	if err := c.BaseObject.Deserialize(r); err != nil {
		return err
	}
	c.left = r.ReadFloat("Left", 0)
	c.top = r.ReadFloat("Top", 0)
	c.width = r.ReadFloat("Width", c.defaults.width)
	c.height = r.ReadFloat("Height", c.defaults.height)
	c.visible = r.ReadBool("Visible", true)
	c.printable = r.ReadBool("Printable", true)
	c.visibleExpression = r.ReadStr("VisibleExpression", "")
	c.printableExpression = r.ReadStr("PrintableExpression", "")
	c.anchor = AnchorStyle(ReadEnum(r, "Anchor", int(AnchorDefault), anchorValues))
	c.dock = DockStyle(ReadEnum(r, "Dock", int(DockNone), dockValues))
	c.groupIndex = r.ReadInt("GroupIndex", 0)
	c.tag = r.ReadStr("Tag", "")
	return nil
}

// roundF rounds a float32 to 2 decimal places.
func roundF(v float32) float32 {
	return float32(math.Round(float64(v)*100) / 100)
}
