package web_test

import (
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/export"
	"github.com/andrewloable/go-fastreport/preview"
	"github.com/andrewloable/go-fastreport/web"
)

func TestWithPageRange_OverridesQuery(t *testing.T) {
	pp := preview.New()
	for i, text := range []string{"FIRSTPAGE", "SECONDPAGE"} {
		pp.AddPage(794, 1123, i+1)
		_ = pp.AddBand(&preview.PreparedBand{Name: "B", Height: 40, Objects: []preview.PreparedObject{
			{Kind: preview.ObjectTypeText, Width: 100, Height: 20, Text: text},
		}})
	}
	h := web.WithPageRange(export.PageRangeCustom, "1")(web.HTMLHandler(pp))
	for _, url := range []string{"/", "/?pages=2", "/?pages=all"} {
		body := get(h, url).Body.String()
		if !strings.Contains(body, "FIRSTPAGE") || strings.Contains(body, "SECONDPAGE") {
			t.Errorf("GET %s: want page 1 only", url)
		}
	}
}
