package officetools

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallPinnedOfficeRuntime(t *testing.T) {
	if os.Getenv("CYBERAGENT_TEST_OFFICE_INSTALL") != "1" {
		t.Skip("installs the optional Office engine from npm")
	}
	t.Setenv("CYBERAGENT_OFFICE_RUNTIME", "")
	t.Setenv("CYBERAGENT_HOME", t.TempDir())
	var output bytes.Buffer
	first, err := Install(t.Context(), &output)
	if err != nil {
		t.Fatalf("install: %v\n%s", err, output.String())
	}
	if !filepath.IsAbs(first) {
		t.Fatalf("runtime location %q", first)
	}
	rt, err := OpenDefault()
	if err != nil || rt.directory != first {
		t.Fatalf("open installed engine: %v", err)
	}
	output.Reset()
	second, err := Install(t.Context(), &output)
	if err != nil || first != second || output.Len() != 0 {
		t.Fatalf("second installation: %q %s %v", second, output.String(), err)
	}
}

// Set CYBERAGENT_TEST_OFFICE=1 after installing the optional engine to run
// the document journey. Cached formula values must come from recalculation.
func TestOfficeEngineDocumentJourney(t *testing.T) {
	if os.Getenv("CYBERAGENT_TEST_OFFICE") != "1" {
		t.Skip("requires the optional Office engine")
	}
	rt, err := OpenDefault()
	if err != nil {
		t.Fatal(err)
	}
	buf := new(bytes.Buffer)
	z := zip.NewWriter(buf)
	for name, data := range map[string]string{
		"[Content_Types].xml":        `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`,
		"_rels/.rels":                `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`,
		"xl/workbook.xml":            `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Budget" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml":   `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1"><v>21</v></c><c r="B1"><f>A1*2</f><v>0</v></c></row></sheetData></worksheet>`,
	} {
		f, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(f, data); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	process := func(req Request) Output {
		t.Helper()
		req.Name = "budget.xlsx"
		out, err := rt.Execute(context.Background(), req, buf.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	out := process(Request{Action: "recalculate"})
	reader, err := zip.NewReader(bytes.NewReader(out.Data), int64(len(out.Data)))
	if err != nil {
		t.Fatal(err)
	}
	f, err := reader.Open("xl/worksheets/sheet1.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var sheet struct {
		Cells []struct {
			Ref     string `xml:"r,attr"`
			Formula string `xml:"f"`
			Value   string `xml:"v"`
		} `xml:"sheetData>row>c"`
	}
	if err := xml.NewDecoder(f).Decode(&sheet); err != nil {
		t.Fatal(err)
	}
	if len(sheet.Cells) != 2 || sheet.Cells[1].Ref != "B1" || !strings.Contains(sheet.Cells[1].Formula, "A1") || sheet.Cells[1].Value != "42" {
		t.Fatalf("expected a retained B1 formula with updated cache 42: %+v", sheet.Cells)
	}
	pdf := process(Request{Action: "convert", Format: "pdf"})
	if !bytes.HasPrefix(pdf.Data, []byte("%PDF-")) || pdf.PageCount != 1 {
		t.Fatalf("invalid PDF, pages %d", pdf.PageCount)
	}
	img := process(Request{Action: "render", Sheet: "Budget", Range: "A1:B1"})
	cfg, err := png.DecodeConfig(bytes.NewReader(img.Data))
	if err != nil || cfg.Width < 2 || cfg.Height < 2 || img.PageCount != 1 {
		t.Fatalf("PNG %v, pages %d: %v", cfg, img.PageCount, err)
	}
}
