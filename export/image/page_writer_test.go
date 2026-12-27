package image_test

import (
	"bytes"
	"errors"
	"image/png"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/andrewloable/go-fastreport/export"
	imgexport "github.com/andrewloable/go-fastreport/export/image"
)

type closeBuffer struct {
	bytes.Buffer
	closed bool
	err    error
}

func (b *closeBuffer) Close() error { b.closed = true; return b.err }

func TestPageWriter_OneImagePerPage(t *testing.T) {
	var files []*closeBuffer
	var numbers []int
	exp := imgexport.NewExporter()
	exp.Format = imgexport.ImageFormatPNG
	exp.PageWriter = func(page int) (io.WriteCloser, error) {
		numbers = append(numbers, page)
		files = append(files, &closeBuffer{})
		return files[len(files)-1], nil
	}
	var out bytes.Buffer
	if err := exp.Export(twoPageReport(), &out); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(numbers, []int{1, 2}) {
		t.Fatalf("pages %v, want [1 2]", numbers)
	}
	for i, f := range files {
		if _, err := png.Decode(&f.Buffer); err != nil || f.Len() != 0 {
			t.Errorf("file %d: decode error %v, %d bytes after the image", i, err, f.Len())
		}
		if !f.closed {
			t.Errorf("file %d not closed", i)
		}
	}
	if out.Len() != 0 {
		t.Errorf("%d bytes written to the main writer", out.Len())
	}
}

func TestPageWriter_Errors(t *testing.T) {
	boom := errors.New("boom")
	for name, pw := range map[string]func(int) (io.WriteCloser, error){
		"open":  func(int) (io.WriteCloser, error) { return nil, boom },
		"close": func(int) (io.WriteCloser, error) { return &closeBuffer{err: boom}, nil },
	} {
		exp := imgexport.NewExporter()
		exp.PageWriter = pw
		if err := exp.Export(twoPageReport(), io.Discard); !errors.Is(err, boom) {
			t.Errorf("%s: error %v, want boom", name, err)
		}
	}
}

func TestSeparateFiles_SeveralPagesNeedPageWriter(t *testing.T) {
	exp := imgexport.NewExporter()
	var out bytes.Buffer
	err := exp.Export(twoPageReport(), &out)
	if err == nil || !strings.Contains(err.Error(), "PageWriter") || !strings.Contains(err.Error(), "SeparateFiles") {
		t.Errorf("error %v, want one that names PageWriter and SeparateFiles", err)
	}
	if out.Len() != 0 {
		t.Errorf("%d bytes written before the error", out.Len())
	}

	exp.PageRange = export.PageRangeCustom
	exp.PageNumbers = "2"
	if err := exp.Export(twoPageReport(), &out); err != nil {
		t.Errorf("one selected page: %v", err)
	}
}
