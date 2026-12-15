package pdftext

import (
	"bytes"
	"fmt"
	"strings"
)

// 本文件用代码生成校准样本 PDF，覆盖逐页判断的各类页面。样本只含程序生成的文字和图案，不含真实文档。
// testdata/samples 下的文件由 TestSamplesUpToDate 校验与生成代码一致；修改生成代码后设置
// ZENTROLA_UPDATE_PDF_SAMPLES=1 重新运行该测试即可更新。

// 页面尺寸（US Letter，单位 pt）。
const (
	pageWidth  = 612
	pageHeight = 792
)

// samplePage 描述一页的内容，按字段顺序绘制。
type samplePage struct {
	lines []string // 可见文字，每项一行，Helvetica
	// invisibleLines 用渲染模式 3（不可见）绘制，模拟扫描件上叠加的 OCR 文字层。
	invisibleLines []string
	// garbledLines 用 ToUnicode 映射到私有区和替换符的字体绘制，提取出来是乱码。
	garbledLines []string
	images       []sampleImage
}

// sampleImage 是页面上的一张灰度图片；inForm 为 true 时把图片包在表单 XObject 里再绘制。
type sampleImage struct {
	x, y, width, height float64
	inForm              bool
}

// pdfBuilder 按对象编号顺序拼出 PDF，交叉引用表偏移按实际字节计算。
type pdfBuilder struct {
	objects []string
}

func (b *pdfBuilder) add(object string) int {
	b.objects = append(b.objects, object)
	return len(b.objects)
}

func (b *pdfBuilder) set(id int, object string) { b.objects[id-1] = object }

func (b *pdfBuilder) stream(dict string, data string) int {
	return b.add(fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dict, len(data), data))
}

func (b *pdfBuilder) bytes(root int) []byte {
	var buffer bytes.Buffer
	buffer.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(b.objects))
	for index, object := range b.objects {
		offsets[index] = buffer.Len()
		fmt.Fprintf(&buffer, "%d 0 obj\n%s\nendobj\n", index+1, object)
	}
	xref := buffer.Len()
	fmt.Fprintf(&buffer, "xref\n0 %d\n0000000000 65535 f \n", len(b.objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&buffer, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&buffer, "trailer\n<< /Size %d /Root %d 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(b.objects)+1, root, xref)
	return buffer.Bytes()
}

// garbledCMap 把字符码 A～Z 映射到私有区 U+E000 起，把 a～z 映射到替换符 U+FFFD，模拟缺少正确 ToUnicode 映射的字体。
func garbledCMap() string {
	var mappings strings.Builder
	for code := 'A'; code <= 'Z'; code++ {
		fmt.Fprintf(&mappings, "<%02X> <%04X>\n", code, 0xE000+int(code-'A'))
	}
	for code := 'a'; code <= 'z'; code++ {
		fmt.Fprintf(&mappings, "<%02X> <FFFD>\n", code)
	}
	return "/CIDInit /ProcSet findresource begin\n12 dict begin\nbegincmap\n" +
		"/CIDSystemInfo << /Registry (Adobe) /Ordering (UCS) /Supplement 0 >> def\n/CMapName /Garbled def\n/CMapType 2 def\n" +
		"1 begincodespacerange\n<00> <FF>\nendcodespacerange\n" +
		"52 beginbfchar\n" + mappings.String() + "endbfchar\n" +
		"endcmap\nCMapName currentdict /CMap defineresource pop\nend\nend"
}

// grayImage 生成 width×height 的 8 位灰度条纹图案，像素数据不压缩。
func grayImage(width, height int) string {
	data := make([]byte, width*height)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			if (x/4+y/4)%2 == 0 {
				data[y*width+x] = 0x30
			} else {
				data[y*width+x] = 0xD0
			}
		}
	}
	return string(data)
}

// buildSamplePDF 生成由 pages 组成的 PDF。
func buildSamplePDF(pages ...samplePage) []byte {
	b := &pdfBuilder{}
	catalog := b.add("")
	pagesID := b.add("")
	font := b.add("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
	toUnicode := b.stream("", garbledCMap())
	garbledFont := b.add(fmt.Sprintf("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /ToUnicode %d 0 R >>", toUnicode))
	image := b.stream("/Type /XObject /Subtype /Image /Width 32 /Height 32 /ColorSpace /DeviceGray /BitsPerComponent 8", grayImage(32, 32))
	// 表单把单位正方形里的图片原样绘制，放到页面上时由外层的 cm 决定位置和大小。
	form := b.stream(fmt.Sprintf("/Type /XObject /Subtype /Form /BBox [0 0 1 1] /Resources << /XObject << /Im1 %d 0 R >> >>", image),
		"q 1 0 0 1 0 0 cm /Im1 Do Q")
	kids := make([]string, len(pages))
	for index, page := range pages {
		var content strings.Builder
		for _, img := range page.images {
			name := "/Im1"
			if img.inForm {
				name = "/Fm1"
			}
			fmt.Fprintf(&content, "q %g 0 0 %g %g %g cm %s Do Q\n", img.width, img.height, img.x, img.y, name)
		}
		y := pageHeight - 72.0
		writeLines := func(fontName string, mode int, lines []string) {
			for _, line := range lines {
				fmt.Fprintf(&content, "BT %s 12 Tf %d Tr 72 %g Td (%s) Tj ET\n", fontName, mode, y, line)
				y -= 16
			}
		}
		writeLines("/F1", 0, page.lines)
		writeLines("/F1", 3, page.invisibleLines)
		writeLines("/F2", 0, page.garbledLines)
		contents := b.stream("", content.String())
		pageID := b.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 %d %d] /Resources << /Font << /F1 %d 0 R /F2 %d 0 R >> "+
			"/XObject << /Im1 %d 0 R /Fm1 %d 0 R >> >> /Contents %d 0 R >>",
			pagesID, pageWidth, pageHeight, font, garbledFont, image, form, contents))
		kids[index] = fmt.Sprintf("%d 0 R", pageID)
	}
	b.set(catalog, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesID))
	b.set(pagesID, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages)))
	return b.bytes(catalog)
}

// paragraph 返回一段足够长的英文正文（Helvetica 只覆盖拉丁字符），按行切分。
func paragraph(topic string) []string {
	return []string{
		"Zentrola knowledge base sample page about " + topic + ".",
		"This paragraph exists so that the page has a real text layer that",
		"the extractor can read without any help from a vision model.",
		"Each line is drawn with a standard font and plain encoding.",
	}
}

// fullPageScan 是铺满整页的图片，模拟扫描件。
var fullPageScan = sampleImage{x: 0, y: 0, width: pageWidth, height: pageHeight}

// sampleExpectation 是一个样本每页预期的判断结果。
type sampleExpectation struct {
	name    string
	pages   []samplePage
	sources []string
}

// calibrationSamples 是全部校准样本及每页预期来源。
var calibrationSamples = []sampleExpectation{
	{
		name:    "text-layer",
		pages:   []samplePage{{lines: paragraph("billing")}, {lines: paragraph("routing")}},
		sources: []string{"TEXT_LAYER", "TEXT_LAYER"},
	},
	{
		name:    "scanned",
		pages:   []samplePage{{images: []sampleImage{fullPageScan}}, {images: []sampleImage{fullPageScan}}, {images: []sampleImage{fullPageScan}}},
		sources: []string{"VISION", "VISION", "VISION"},
	},
	{
		// 正文中间夹一页扫描页，末尾一页空白。
		name: "mixed",
		pages: []samplePage{
			{lines: paragraph("quota")}, {images: []sampleImage{fullPageScan}}, {lines: paragraph("members")}, {},
		},
		sources: []string{"TEXT_LAYER", "VISION", "TEXT_LAYER", "SKIPPED"},
	},
	{
		// 字体的 ToUnicode 映射到私有区和替换符，提取出来全是乱码；第二页正常。
		name: "garbled",
		pages: []samplePage{
			{garbledLines: []string{"ABCDEFGHIJKLMNOPQRSTUVWXYZ", "abcdefghijklmnopqrstuvwxyz", "ABCDEFGHIJ abcdefghij"}},
			{lines: paragraph("encoding")},
		},
		sources: []string{"VISION", "TEXT_LAYER"},
	},
	{
		// 整页图片上叠加不可见文字，模拟做过 OCR 的扫描件；第一版信任这层文字。
		name:    "ocr-layer",
		pages:   []samplePage{{images: []sampleImage{fullPageScan}, invisibleLines: paragraph("ocr")}},
		sources: []string{"TEXT_LAYER"},
	},
	{
		// 扫描图片包在表单 XObject 里。
		name:    "form-image",
		pages:   []samplePage{{images: []sampleImage{{x: 0, y: 0, width: pageWidth, height: pageHeight, inForm: true}}}},
		sources: []string{"VISION"},
	},
	{
		// 短标题页带一个小 logo；只有小 logo 的页面按空白页处理。
		name: "title-and-logo",
		pages: []samplePage{
			{lines: []string{"Chapter 4"}, images: []sampleImage{{x: 72, y: 700, width: 60, height: 60}}},
			{images: []sampleImage{{x: 72, y: 700, width: 60, height: 60}}},
		},
		sources: []string{"TEXT_LAYER", "SKIPPED"},
	},
}
