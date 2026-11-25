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

func TestNormalizePDFPagesDetectsScans(t *testing.T) {
	for name, pages := range map[string][]string{
		"no pages":     nil,
		"empty pages":  {"", " \n "},
		"page numbers": {"1", "2", "3"},
		"too sparse":   {"扫描件第一页只有页眉", "", "", ""},
	} {
		if _, err := NormalizePDFPages(pages); !errors.Is(err, ErrNoTextLayer) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	// 平均每页刚好 20 个可见字符时视为有文字层。
	if _, err := NormalizePDFPages([]string{strings.Repeat("字", 40), ""}); err != nil {
		t.Fatalf("boundary error = %v", err)
	}
}
