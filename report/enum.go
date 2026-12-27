package report

import (
	"strconv"
	"strings"
)

// EnumValue is one named value of a C# enumeration.
type EnumValue struct {
	Name  string
	Value int
}

// EnumNames builds a value table for an enumeration that counts from zero.
func EnumNames(names ...string) []EnumValue {
	values := make([]EnumValue, len(names))
	for i, n := range names {
		values[i] = EnumValue{n, i}
	}
	return values
}

// FormatEnum returns v as C# writes it to an FRX file (Converter.ToString,
// Enum.Format "G"): the value's name, or the names of its flags joined with ", ".
func FormatEnum(v int, values []EnumValue) string {
	var flags []string
	rest := v
	for _, e := range values {
		if e.Value == v {
			return e.Name
		}
		if e.Value != 0 && v&e.Value == e.Value {
			flags = append(flags, e.Name)
			rest &^= e.Value
		}
	}
	if rest != 0 {
		return strconv.Itoa(v)
	}
	return strings.Join(flags, ", ")
}

// ParseEnum parses the C# form of an enumeration value. It accepts the plain
// number too, which older versions of this library wrote. It returns def for
// an empty or unknown value.
func ParseEnum(s string, def int, values []EnumValue) int {
	if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
		return n
	}
	result := 0
	for part := range strings.SplitSeq(s, ",") {
		found := false
		for _, e := range values {
			if strings.EqualFold(strings.TrimSpace(part), e.Name) {
				result |= e.Value
				found = true
				break
			}
		}
		if !found {
			return def
		}
	}
	return result
}

// ReadEnum reads the enumeration attribute name, see ParseEnum.
func ReadEnum(r Reader, name string, def int, values []EnumValue) int {
	s := r.ReadStr(name, "")
	if s == "" {
		return r.ReadInt(name, def)
	}
	return ParseEnum(s, def, values)
}

// Value tables of the enumerations in this package. The order is that of the
// C# values, in which C# writes combined flags.
var (
	restrictionValues = []EnumValue{
		{"None", 0}, {"DontMove", 1}, {"DontResize", 2}, {"DontModify", 4},
		{"DontEdit", 8}, {"DontDelete", 16}, {"HideAllProperties", 32},
	}
	anchorValues = []EnumValue{
		{"None", int(AnchorNone)}, {"Top", int(AnchorTop)}, {"Bottom", int(AnchorBottom)},
		{"Left", int(AnchorLeft)}, {"Right", int(AnchorRight)},
	}
	dockValues = []EnumValue{
		{"None", int(DockNone)}, {"Top", int(DockTop)}, {"Bottom", int(DockBottom)},
		{"Left", int(DockLeft)}, {"Right", int(DockRight)}, {"Fill", int(DockFill)},
	}
	shiftModeValues     = EnumNames("Never", "Always", "WhenOverlapped")
	stylePriorityValues = EnumNames("UseFill", "UseAll")
	printOnValues       = []EnumValue{
		{"FirstPage", int(PrintOnFirstPage)}, {"LastPage", int(PrintOnLastPage)},
		{"OddPages", int(PrintOnOddPages)}, {"EvenPages", int(PrintOnEvenPages)},
		{"RepeatedBand", int(PrintOnRepeatedBand)}, {"SinglePage", int(PrintOnSinglePage)},
	}
	// hatchStyleValues lists System.Drawing.Drawing2D.HatchStyle.
	hatchStyleValues = append(EnumNames("Horizontal", "Vertical", "ForwardDiagonal",
		"BackwardDiagonal", "Cross", "DiagonalCross", "Percent05", "Percent10", "Percent20",
		"Percent25", "Percent30", "Percent40", "Percent50", "Percent60", "Percent70",
		"Percent75", "Percent80", "Percent90", "LightDownwardDiagonal", "LightUpwardDiagonal",
		"DarkDownwardDiagonal", "DarkUpwardDiagonal", "WideDownwardDiagonal",
		"WideUpwardDiagonal", "LightVertical", "LightHorizontal", "NarrowVertical",
		"NarrowHorizontal", "DarkVertical", "DarkHorizontal", "DashedDownwardDiagonal",
		"DashedUpwardDiagonal", "DashedHorizontal", "DashedVertical", "SmallConfetti",
		"LargeConfetti", "ZigZag", "Wave", "DiagonalBrick", "HorizontalBrick", "Weave",
		"Plaid", "Divot", "DottedGrid", "DottedDiamond", "Shingle", "Trellis", "Sphere",
		"SmallGrid", "SmallCheckerBoard", "LargeCheckerBoard", "OutlinedDiamond",
		"SolidDiamond"), EnumValue{"LargeGrid", 4})
)

// printOnAll is the C# default of PrintOn: every flag set.
const printOnAll = PrintOnFirstPage | PrintOnLastPage | PrintOnOddPages |
	PrintOnEvenPages | PrintOnRepeatedBand | PrintOnSinglePage
