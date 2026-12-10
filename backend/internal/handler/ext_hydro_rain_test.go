package handler

import "testing"

func TestHydRainClass24(t *testing.T) {
	cases := []struct {
		v    float64
		want string
	}{
		{0, "无雨"},
		{0.09, "无雨"},
		{0.1, "小雨"},
		{9.9, "小雨"},
		{10, "中雨"},
		{24.9, "中雨"},
		{25, "大雨"},
		{49.9, "大雨"},
		{50, "暴雨"},
		{99.9, "暴雨"},
		{100, "大暴雨"},
		{249.9, "大暴雨"},
		{250, "特大暴雨"},
	}
	for _, c := range cases {
		if got := hydRainClass24(c.v); got != c.want {
			t.Fatalf("24h %.2f = %s，期望 %s", c.v, got, c.want)
		}
		if hydRainClass(c.v) != c.want {
			t.Fatalf("hydRainClass(%.2f) 应与 24h 等级相同", c.v)
		}
	}
}

func TestHydRainClass12(t *testing.T) {
	cases := []struct {
		v    float64
		want string
	}{
		{0, "无雨"},
		{0.09, "无雨"},
		{0.1, "小雨"},
		{4.9, "小雨"},
		{5, "中雨"},
		{14.9, "中雨"},
		{15, "大雨"},
		{29.9, "大雨"},
		{30, "暴雨"},
		{69.9, "暴雨"},
		{70, "大暴雨"},
		{139.9, "大暴雨"},
		{140, "特大暴雨"},
	}
	for _, c := range cases {
		if got := hydRainClass12(c.v); got != c.want {
			t.Fatalf("12h %.2f = %s，期望 %s", c.v, got, c.want)
		}
	}
}

func TestHydRainColor(t *testing.T) {
	want := map[string]string{
		"无雨":   "#5b7a99",
		"小雨":   "#34d399",
		"中雨":   "#38bdf8",
		"大雨":   "#60a5fa",
		"暴雨":   "#a78bfa",
		"大暴雨":  "#f87171",
		"特大暴雨": "#b91c1c",
	}
	if len(hydRainClasses) != len(want) {
		t.Fatalf("等级数 %d", len(hydRainClasses))
	}
	for _, k := range hydRainClasses {
		if hydRainColorOf(k) != want[k] {
			t.Fatalf("%s 颜色 %s，期望 %s", k, hydRainColorOf(k), want[k])
		}
	}
	if hydRainColorOf("未知") != "#5b7a99" {
		t.Fatal("未知等级应回落到无雨色")
	}
	if hydRainStandard != "GB/T 28592-2012" {
		t.Fatalf("标准标注 %s", hydRainStandard)
	}
}
