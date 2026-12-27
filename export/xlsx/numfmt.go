package xlsx

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/andrewloable/go-fastreport/preview"
)

// typedCell returns the number or time to store in the cell of obj and the
// number format that makes it look like obj.Text. ok is false when the cell must
// be text: obj has no typed value, or no format reproduces the text.
func typedCell(obj preview.PreparedObject) (value any, numFmt string, ok bool) {
	switch v := obj.Value.(type) {
	case int64:
		numFmt, ok = numberFormat(float64(v), obj.Text)
	case float64:
		numFmt, ok = numberFormat(v, obj.Text)
	case time.Time:
		numFmt, ok = dateFormat(v, obj.Text)
	}
	return obj.Value, numFmt, ok
}

// numberREs match a text with one number in it: prefix, integer part, decimals
// and suffix. The first one is for the separators 1,234.50, the second one for
// 1.234,50.
var numberREs = [2]*regexp.Regexp{
	regexp.MustCompile(`^(\D*?)(\d{1,3}(?:[, '’\x{a0}\x{202f}]\d{3})+|\d+)(?:\.(\d+))?(\D*)$`),
	regexp.MustCompile(`^(\D*?)(\d{1,3}(?:[. '’\x{a0}\x{202f}]\d{3})+|\d+)(?:,(\d+))?(\D*)$`),
}

// numberFormat returns the Excel number format that shows v as text. The
// separators become those of the Excel locale. An empty format means General.
func numberFormat(v float64, text string) (string, bool) {
	abs := math.Abs(v)
	if !(abs < 1e15) { // Excel keeps 15 digits
		return "", false
	}
	for _, re := range numberREs {
		m := re.FindStringSubmatch(text)
		if m == nil {
			continue
		}
		prefix, digits, decimals, suffix := m[1], m[2], m[3], m[4]
		plain := strings.Join(strings.FieldsFunc(digits, func(r rune) bool { return r < '0' || r > '9' }), "")
		shown, err := strconv.ParseFloat(plain+"."+decimals, 64)
		if err != nil {
			continue
		}
		// The text must be v rounded to its decimals, otherwise it shows
		// something else, such as a replaced macro.
		same := func(x float64) bool {
			return math.Abs(shown-x) <= 0.5*math.Pow10(-len(decimals))*(1+1e-9)+x*1e-15
		}
		percent := strings.Contains(prefix+suffix, "%") && same(abs*100)
		if !percent && !same(abs) {
			continue
		}

		if prefix+suffix == "" && len(plain)+len(decimals) > 15 {
			return "", true // more digits than Excel can show
		}
		pattern := "0"
		if plain != digits {
			pattern = "#,##0"
		} else if plain[0] == '0' {
			pattern = strings.Repeat("0", len(plain)) // leading zeros
		}
		if decimals != "" {
			pattern += "." + strings.Repeat("0", len(decimals))
		}
		code := literal(prefix, percent) + pattern + literal(suffix, percent)
		if v < 0 {
			// Excel puts a minus sign in front by itself; other layouts of
			// negative numbers need a section of their own.
			sign := strings.NewReplacer("-", "", "(", "", ")", "")
			positive := literal(sign.Replace(prefix), percent) + pattern + literal(sign.Replace(suffix), percent)
			if "-"+sign.Replace(prefix) == prefix && sign.Replace(suffix) == suffix {
				return positive, true
			}
			return positive + ";" + code, true
		}
		return code, true
	}
	return "", false
}

// literal quotes s for a number format. An unquoted percent sign makes Excel
// multiply the number by 100.
func literal(s string, percent bool) string {
	if s == "" {
		return ""
	}
	s = `"` + strings.ReplaceAll(s, `"`, `"\""`) + `"`
	if percent {
		s = strings.ReplaceAll(s, "%", `"%"`)
	}
	return strings.ReplaceAll(s, `""`, "")
}

// dateLayouts and timeLayouts are the parts that dateFormat tries, alone and as
// date and time with a space between.
var (
	dateLayouts = []string{
		"1/2/2006", "01/02/2006", "2/1/2006", "02/01/2006", "1/2/06", "01/02/06", "02/01/06",
		"2.1.2006", "02.01.2006", "02.01.06", "2006-01-02", "2006/01/02", "2006.01.02", "02-01-2006", "01-02-2006",
		"Monday, January 2, 2006", "Monday, January 02, 2006", "Monday, 2 January 2006", "Monday, 02 January 2006",
		"January 2, 2006", "January 02, 2006", "Jan 2, 2006", "Jan 02, 2006",
		"2 January 2006", "02 January 2006", "2 Jan 2006", "02 Jan 2006", "02-Jan-2006", "2-Jan-2006", "02-Jan-06",
		"January 2006", "Jan 2006", "January 2", "2 January", "01/2006", "2006",
	}
	timeLayouts = []string{"3:04:05 PM", "3:04 PM", "03:04:05 PM", "03:04 PM", "15:04:05", "15:04"}

	// goToExcel converts the elements of a layout; longer ones come first.
	goToExcel = strings.NewReplacer(
		"Monday", "dddd", "January", "mmmm", "Jan", "mmm", "2006", "yyyy",
		"01", "mm", "02", "dd", "03", "hh", "04", "mm", "05", "ss", "06", "yy", "15", "hh", "PM", "AM/PM",
		"1", "m", "2", "d", "3", "h",
	)
)

// dateFormat returns the Excel number format that shows t as text.
func dateFormat(t time.Time, text string) (string, bool) {
	if t.Year() <= 1900 || t.Year() > 9999 { // before: no Excel date, or off by one day
		return "", false
	}
	text = strings.ReplaceAll(text, "\u202f", " ")
	excel := func(layout string) (string, bool) {
		if t.Format(layout) != text {
			return "", false
		}
		code := goToExcel.Replace(layout)
		if strings.Contains(code, "mmm") {
			code = "[$-409]" + code // English names in every locale
		}
		return code, true
	}
	for _, d := range append([]string{""}, dateLayouts...) {
		if d != "" {
			if code, ok := excel(d); ok {
				return code, true
			}
			d += " "
		}
		for _, tm := range timeLayouts {
			if code, ok := excel(d + tm); ok {
				return code, true
			}
		}
	}
	return "", false
}
