package core

import (
	"archive/zip"
	"bytes"
	"testing"
)

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, _ := zw.Create(name)
		w.Write([]byte(content))
	}
	zw.Close()
	return buf.Bytes()
}

func TestOfficeText(t *testing.T) {
	docx := zipOf(t, map[string]string{"word/document.xml": `<w:document xmlns:w="x"><w:body>
		<w:p><w:r><w:t>Quarterly </w:t></w:r><w:r><w:t>plan</w:t></w:r></w:p>
		<w:p><w:r><w:t xml:space="preserve">Hiring &amp; budget</w:t></w:r></w:p></w:body></w:document>`})
	if got := officeText("plan.docx", docx); got != "Quarterly plan\nHiring & budget" {
		t.Errorf("docx: %q", got)
	}
	pptx := zipOf(t, map[string]string{
		"ppt/slides/slide10.xml": `<p:sld xmlns:a="a" xmlns:p="p"><a:p><a:r><a:t>Tenth</a:t></a:r></a:p></p:sld>`,
		"ppt/slides/slide2.xml":  `<p:sld xmlns:a="a" xmlns:p="p"><a:p><a:r><a:t>Second</a:t></a:r></a:p></p:sld>`,
		"ppt/slides/slide1.xml":  `<p:sld xmlns:a="a" xmlns:p="p"><a:p><a:r><a:t>First</a:t></a:r></a:p></p:sld>`,
	})
	if got := officeText("deck.PPTX", pptx); got != "First\n\nSecond\n\nTenth" {
		t.Errorf("pptx: %q", got)
	}
	xlsx := zipOf(t, map[string]string{"xl/sharedStrings.xml": `<sst xmlns="x"><si><t>Region</t></si><si><r><t>North</t></r><r><t>east</t></r></si></sst>`})
	if got := officeText("sales.xlsx", xlsx); got != "Region\nNortheast" {
		t.Errorf("xlsx: %q", got)
	}
	if got := officeText("old.doc", docx); got != "" {
		t.Errorf("old formats are not read: %q", got)
	}
	if got := officeText("broken.docx", []byte("not a zip")); got != "" {
		t.Errorf("broken file: %q", got)
	}
}
