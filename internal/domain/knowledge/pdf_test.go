package knowledge

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizePDFPages(t *testing.T) {
	pages := []string{
		"3\n" +
			"一、样本概览：多数企业仍处于转型承压期\n" +
			"对冲韧性指数（HRI）由覆盖了业务结构、增长速度、未来价\n" +
			"值、资本效率和战略时间五大维度的七个指标构成，其根本\n" +
			"命题是衡量企业能否完成转型。\n" +
			"在展开具体分析之前，AI 新业务能否在多大程度上缓冲传统\n" +
			"业务压力仍是关键\n" +
			"88%\n" +
			"- 4 -",
		"第 5 页\r\n" +
			"Revenue grew by twenty percent in fiscal year 2025, driven by\r\n" +
			"strong demand for\tcloud\x07 services and AI products.\n\n\n" +
			"表 4-1 样本行业\n" +
			"软件 28 40.9 65.1",
	}
	got, err := NormalizePDFPages(pages)
	if err != nil {
		t.Fatal(err)
	}
	want := "一、样本概览：多数企业仍处于转型承压期\n\n" +
		"对冲韧性指数（HRI）由覆盖了业务结构、增长速度、未来价值、资本效率和战略时间五大维度的七个指标构成，其根本命题是衡量企业能否完成转型。\n\n" +
		"在展开具体分析之前，AI 新业务能否在多大程度上缓冲传统业务压力仍是关键\n\n88%" + "\f" +
		"Revenue grew by twenty percent in fiscal year 2025, driven by strong demand for cloud services and AI products.\n\n" +
		"表 4-1 样本行业\n\n软件 28 40.9 65.1"
	if got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
}

func TestNormalizePDFPagesRequiresSomeText(t *testing.T) {
	for name, pages := range map[string][]string{
		"no pages":     nil,
		"empty pages":  {"", " \n "},
		"page numbers": {"1", "2", "3"},
	} {
		if _, err := NormalizePDFPages(pages); !errors.Is(err, ErrNoTextLayer) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	// 只要有一页有可见文字就不报错；扫描页由 RoutePage 判断，不再按整份文档的平均字数判定。
	got, err := NormalizePDFPages([]string{"扫描件第一页只有页眉", "", "", ""})
	if err != nil {
		t.Fatal(err)
	}
	if want := "扫描件第一页只有页眉" + strings.Repeat(pageSeparator, 3); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestNormalizePDFPagesKeepsNumbersThatAreNotPageNumbers(t *testing.T) {
	body := "这一段正文足够长，用来保证每页都有文字层，不会被判定为扫描件。"
	tests := []struct {
		name  string
		pages []string
		want  []string
	}{
		{
			// 只有数字的页码在相邻页依次递增，视为页码去掉。
			name:  "sequential plain page numbers",
			pages: []string{body + "\n7", body + "\n8", body + "\n9"},
			want:  []string{body, body, body},
		},
		{
			// 每页开头重复的年份不是页码。
			name:  "repeated year header",
			pages: []string{"2024\n" + body, "2024\n" + body},
			want:  []string{"2024\n\n" + body, "2024\n\n" + body},
		},
		{
			// 单页末尾的合计数字没有佐证，不当作页码。
			name:  "table total on one page",
			pages: []string{body + "\n合计\n1250"},
			want:  []string{body + "\n\n合计\n\n1250"},
		},
		{
			// 带格式的页码即使只有一页也去掉。
			name:  "marked page number",
			pages: []string{body + "\n第 3 页"},
			want:  []string{body},
		},
	}
	for _, tc := range tests {
		got, err := NormalizePDFPages(tc.pages)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if want := strings.Join(tc.want, pageSeparator); got != want {
			t.Errorf("%s:\ngot  %q\nwant %q", tc.name, got, want)
		}
	}
}
