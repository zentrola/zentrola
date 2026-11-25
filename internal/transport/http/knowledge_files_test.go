package http

import "testing"

func TestAttachmentDisposition(t *testing.T) {
	for name, want := range map[string]string{
		"report.pdf":        `attachment; filename="report.pdf"; filename*=UTF-8''report.pdf`,
		"员工手册 v2.pdf":       `attachment; filename="____ v2.pdf"; filename*=UTF-8''%E5%91%98%E5%B7%A5%E6%89%8B%E5%86%8C%20v2.pdf`,
		`a"b;c%d\e.md`:      `attachment; filename="a_b_c_d_e.md"; filename*=UTF-8''a%22b%3Bc%25d%5Ce.md`,
		"tab\tname.txt":     `attachment; filename="tab_name.txt"; filename*=UTF-8''tab%09name.txt`,
		"a+b(1)[x]{y}'.txt": `attachment; filename="a+b(1)[x]{y}'.txt"; filename*=UTF-8''a+b%281%29%5Bx%5D%7By%7D%27.txt`,
	} {
		if got := attachmentDisposition(name); got != want {
			t.Errorf("%q:\n got  %s\n want %s", name, got, want)
		}
	}
}
