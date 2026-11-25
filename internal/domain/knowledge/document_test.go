package knowledge

import (
	"errors"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func TestDecodeText(t *testing.T) {
	gbk, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte("请假制度\r\n提前申请"))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		raw  []byte
		want string
		err  error
	}{
		{"utf8", []byte("# 标题\n正文"), "# 标题\n正文", nil},
		{"bom and crlf", append([]byte{0xEF, 0xBB, 0xBF}, []byte("a\r\nb\rc")...), "a\nb\nc", nil},
		{"gbk", gbk, "请假制度\n提前申请", nil},
		{"control characters", []byte("a\x07b\tc\x1b\fd"), "ab\tcd", nil},
		{"nul byte", []byte("a\x00b"), "", ErrUnsupportedEncoding},
		{"invalid bytes", []byte{0xff, 0xfe, 0xfd, 0x80}, "", ErrUnsupportedEncoding},
		{"blank", []byte(" \r\n\t "), "", ErrEmptyContent},
		{"empty", nil, "", ErrEmptyContent},
	}
	for _, tc := range cases {
		got, err := DecodeText(tc.raw)
		if !errors.Is(err, tc.err) || got != tc.want {
			t.Errorf("%s: got %q err=%v, want %q err=%v", tc.name, got, err, tc.want, tc.err)
		}
	}
}

func TestMarkdownTitle(t *testing.T) {
	cases := []struct {
		name, content, title, body string
	}{
		{"front matter", "---\ntitle: \"员工手册\"\ntags: [a]\n---\n# 第一章\n正文", "员工手册", "# 第一章\n正文"},
		{"front matter single quotes", "---\ntitle: '手册'\n...\n正文", "手册", "正文"},
		{"front matter without title", "---\nauthor: x\n---\n# 标题\n正文", "标题", "# 标题\n正文"},
		{"unclosed front matter", "---\ntitle: x\n正文", "", "---\ntitle: x\n正文"},
		{"first heading", "前言\n\n## 二级\n# 一级标题 ##\n", "一级标题", "前言\n\n## 二级\n# 一级标题 ##\n"},
		{"heading inside code", "```\n# 注释\n```\n# 真标题", "真标题", "```\n# 注释\n```\n# 真标题"},
		{"hashtag is not heading", "#标签\n正文", "", "#标签\n正文"},
		{"indented code", "    # 代码\n正文", "", "    # 代码\n正文"},
	}
	for _, tc := range cases {
		title, body := MarkdownTitle(tc.content)
		if title != tc.title || body != tc.body {
			t.Errorf("%s: got title=%q body=%q, want title=%q body=%q", tc.name, title, body, tc.title, tc.body)
		}
	}
}
