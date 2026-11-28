package knowledge

import (
	"reflect"
	"testing"
)

func TestKeywords(t *testing.T) {
	cases := []struct {
		query string
		want  []string
	}{
		{"请假流程是什么？", []string{"请假流程"}},
		{"ai应该如何转型", []string{"ai", "转型"}},
		{"Zentrola 如何配置 OpenAI 的 API Key", []string{"zentrola", "openai", "api", "key", "配置"}},
		{"ＧＰＴ－４怎么用", []string{"gpt"}},
		{"请问年假有几天", []string{"年假", "几天"}},
		// 在停用词“需要”处断开；超过 4 个字的片段拆成相邻两字，最多 5 个。
		{"报销需要提前多久申请", []string{"报销", "提前", "前多", "多久", "久申"}},
		// 单字停用词在词语内部不断开，只在首尾去掉或两侧都还有两个字时断开。
		{"请假要求是什么", []string{"请假要求"}},
		{"现在的政策", []string{"现在", "政策"}},
		{"你们的请假制度", []string{"请假制度"}},
		{"我在线申请", []string{"在线申请"}},
		{"有效期多久", []string{"有效", "效期", "期多", "多久"}},
		{"员工请假审批流程说明文档", []string{"员工", "工请", "请假", "假审", "审批"}},
		{"a1 b2 c3 d4 e5 f6", []string{"a1", "b2", "c3", "d4", "e5"}},
		{"请假 请假 leave LEAVE", []string{"leave", "请假"}},
		{"的 吗 the", []string{}},
		{"   ", []string{}},
	}
	for _, tc := range cases {
		got := Keywords(tc.query)
		if len(got) == 0 && len(tc.want) == 0 {
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Keywords(%q) = %q, want %q", tc.query, got, tc.want)
		}
	}
}

func TestFuseRRF(t *testing.T) {
	fused := FuseRRF([]int64{10, 20, 30}, []int64{30, 40}, 3)
	if len(fused) != 3 {
		t.Fatalf("fused = %+v", fused)
	}
	// 30：1/63 + 1/61；10：1/61；40：1/62；20：1/62。
	if fused[0].ID != 30 || fused[0].VectorRank != 3 || fused[0].KeywordRank != 1 {
		t.Fatalf("first = %+v", fused[0])
	}
	if fused[1].ID != 10 || fused[2].ID != 20 {
		t.Fatalf("order = %+v", fused)
	}
	if got := FuseRRF(nil, []int64{5, 5, 6}, 10); len(got) != 2 || got[0].ID != 5 || got[0].KeywordRank != 1 {
		t.Fatalf("duplicates = %+v", got)
	}
	if got := FuseRRF(nil, nil, 5); len(got) != 0 {
		t.Fatalf("empty = %+v", got)
	}
}
