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

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/identitymigration/homepath"
)

func TestOfficeDirectoryFollowsApplicationHome(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	t.Setenv("UNIVERSAL_CODE_HOME", "")
	t.Setenv("UNIVERSAL_CODE_OFFICE_RUNTIME", "")
	if got, err := DefaultDirectory(); err != nil || got != filepath.Join(root, ".universal-code", "office", "0.2.4") {
		t.Fatalf("unexpected default runtime path: %q %v", got, err)
	}
	previous := filepath.Join(root, homepath.PreviousDir)
	if err := os.Mkdir(previous, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(previous, homepath.DatabaseName), []byte("upgraded"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := DefaultDirectory(); err != nil || got != filepath.Join(previous, "office", "0.2.4") {
		t.Fatalf("runtime lost the in-place home: %q %v", got, err)
	}
	custom := filepath.Join(root, "custom")
	t.Setenv("UNIVERSAL_CODE_HOME", " "+custom+" ")
	if got, err := DefaultDirectory(); err != nil || got != filepath.Join(custom, "office", "0.2.4") {
		t.Fatalf("unexpected custom runtime path: %q %v", got, err)
	}
	t.Setenv("UNIVERSAL_CODE_OFFICE_RUNTIME", filepath.Join(custom, "engine"))
	if got, err := DefaultDirectory(); err != nil || got != filepath.Join(custom, "engine") {
		t.Fatalf("runtime override ignored: %q %v", got, err)
	}
}

func TestInstallPinnedOfficeRuntime(t *testing.T) {
	if os.Getenv("UNIVERSAL_CODE_TEST_OFFICE_INSTALL") != "1" {
		t.Skip("installs the optional Office engine from npm")
	}
	t.Setenv("UNIVERSAL_CODE_OFFICE_RUNTIME", "")
	t.Setenv("UNIVERSAL_CODE_HOME", t.TempDir())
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

func TestOfficeNodeEnvironmentWithholdsCredentials(t *testing.T) {
	t.Setenv("OFFICE_PLAIN_SETTING", "value")
	t.Setenv("OFFICE_PROXY", "http://127.0.0.1:7890")
	t.Setenv("HOME", "/home/example")
	t.Setenv("NODE_OPTIONS", "--require=injected.js")
	t.Setenv("UNIVERSAL_CODE_API_TOKEN", "not shaped like a key")
	t.Setenv("THIRD_PARTY_SECRET", "not shaped like a key")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "not shaped like a key")
	t.Setenv("DATABASE_PASS", "not shaped like a key")
	t.Setenv("HTTP_AUTHORIZATION", "not shaped like a key")
	t.Setenv("UNRELATED", "sk-"+strings.Repeat("a", 24))
	kept := map[string]bool{}
	for _, entry := range documentEngineEnvironment() {
		name, _, _ := strings.Cut(entry, "=")
		kept[strings.ToUpper(name)] = true
	}
	for _, name := range []string{"OFFICE_PLAIN_SETTING", "OFFICE_PROXY", "HOME", "PATH"} {
		if !kept[name] {
			t.Errorf("%s is harmless and should reach the engine", name)
		}
	}
	for _, name := range []string{"NODE_OPTIONS", "UNIVERSAL_CODE_API_TOKEN", "THIRD_PARTY_SECRET",
		"AWS_SECRET_ACCESS_KEY", "DATABASE_PASS", "HTTP_AUTHORIZATION", "UNRELATED"} {
		if kept[name] {
			t.Errorf("%s should not reach the document engine", name)
		}
	}
}

func TestOfficeInstallKeepsTheNetworkConfiguration(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://user:pass@proxy.example:8080")
	t.Setenv("NPM_TOKEN", "not shaped like a key")
	passed := map[string]string{}
	for _, entry := range cleanNodeEnvironment() {
		name, value, _ := strings.Cut(entry, "=")
		passed[strings.ToUpper(name)] = value
	}
	// npm ci downloads the engine and needs the proxy and registry credentials.
	for name, value := range map[string]string{"HTTPS_PROXY": "http://user:pass@proxy.example:8080",
		"NPM_TOKEN": "not shaped like a key"} {
		if passed[name] != value {
			t.Errorf("npm ci no longer receives %s", name)
		}
	}
}

// Set UNIVERSAL_CODE_TEST_OFFICE=1 after installing the optional engine to run
// the document journey. Cached formula values must come from recalculation.
func TestOfficeEngineDocumentJourney(t *testing.T) {
	if os.Getenv("UNIVERSAL_CODE_TEST_OFFICE") != "1" {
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
