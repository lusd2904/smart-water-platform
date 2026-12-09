package handler

import "testing"

// 视窗参数：合法值通过，非数字 / NaN / Inf / 越界 / 反向一律拒绝
func TestDrParseBBox(t *testing.T) {
	cases := []struct {
		name       string
		w, s, e, n string
		want       bool
	}{
		{"合法", "120.5", "31.2", "120.8", "31.4", true},
		{"空串", "", "31.2", "120.8", "31.4", false},
		{"非数字", "abc", "31.2", "120.8", "31.4", false},
		{"NaN", "NaN", "31.2", "120.8", "31.4", false},
		{"Inf", "120.5", "31.2", "+Inf", "31.4", false},
		{"西大于东", "121", "31.2", "120.8", "31.4", false},
		{"南等于北", "120.5", "31.4", "120.8", "31.4", false},
		{"经度越界", "-181", "31.2", "120.8", "31.4", false},
		{"纬度越界", "120.5", "31.2", "120.8", "91", false},
	}
	for _, c := range cases {
		w, s, e, n, ok := drParseBBox(c.w, c.s, c.e, c.n)
		if ok != c.want {
			t.Fatalf("%s: 期望 ok=%v，实际 %v", c.name, c.want, ok)
		}
		if ok && (w != 120.5 || s != 31.2 || e != 120.8 || n != 31.4) {
			t.Fatalf("%s: 解析值不符 %v %v %v %v", c.name, w, s, e, n)
		}
	}
}

// 限量：缺省 3000，上限 8000，非法值回落缺省
func TestDrManholeLimit(t *testing.T) {
	cases := map[string]int{
		"":      drManholeDefaultLimit,
		"abc":   drManholeDefaultLimit,
		"0":     drManholeDefaultLimit,
		"-5":    drManholeDefaultLimit,
		"500":   500,
		"8000":  8000,
		"99999": drManholeMaxLimit,
	}
	for in, want := range cases {
		if got := drManholeLimit(in); got != want {
			t.Fatalf("limit(%q) 期望 %d，实际 %d", in, want, got)
		}
	}
}
