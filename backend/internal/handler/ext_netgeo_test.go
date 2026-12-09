package handler

import (
	"testing"
)

// 节点 n 的坐标固定为 (120+n*0.01, 31)，方便核对衔接点去重
func ngSeg(id uint, kind string, up, down uint, d int, risk float64) netSeg {
	return netSeg{ID: id, Kind: kind, UpID: up, DownID: down, Diameter: d, Risk: risk,
		Lng1: 120 + float64(up)*0.01, Lat1: 31, Lng2: 120 + float64(down)*0.01, Lat2: 31}
}

func ngFind(chains []netChain, id uint) *netChain {
	for i := range chains {
		if chains[i].ID == id {
			return &chains[i]
		}
	}
	return nil
}

// 管径沿程变化 + 个别管段方向反向，仍应串成一条链，衔接点不重复
func TestNetgeoChainDiameterChangeAndReversed(t *testing.T) {
	segs := []netSeg{
		ngSeg(1, "YS", 1, 2, 800, 10),
		ngSeg(2, "YS", 3, 2, 400, 55), // 反向存储
		ngSeg(3, "YS", 3, 4, 1200, 20),
	}
	ch := buildNetChains(segs)
	if len(ch) != 1 {
		t.Fatalf("应串成 1 条链，实际 %d", len(ch))
	}
	c := ch[0]
	if len(c.Pts) != 4 || c.SegCount != 3 {
		t.Fatalf("期望 4 个顶点 / 3 段，实际 %d / %d", len(c.Pts), c.SegCount)
	}
	if c.MaxD != 1200 || c.MaxRisk != 55 || c.ID != 1 {
		t.Fatalf("链等级/风险/ID 不符: %+v", c)
	}
	// 链等级取最大管径：minDiameter=1000 时整条链保留（不会因局部 400 断开）
	hit, trunc, verts := selectNetChains(ch, 0, 0, 180, 90, 1000, nil, 1000)
	if len(hit) != 1 || trunc || verts != 4 {
		t.Fatalf("过滤结果不符: %d %v %d", len(hit), trunc, verts)
	}
}

// 分叉点（度 3）处断链：1->2->3 与 2->4，节点 2 度为 3
func TestNetgeoChainFork(t *testing.T) {
	segs := []netSeg{
		ngSeg(1, "WS", 1, 2, 500, 0),
		ngSeg(2, "WS", 2, 3, 500, 0),
		ngSeg(3, "WS", 2, 4, 500, 0),
	}
	ch := buildNetChains(segs)
	if len(ch) != 3 {
		t.Fatalf("分叉处应断成 3 条链，实际 %d", len(ch))
	}
}

// kind 变化处断链：节点 2 上 WS 与 YS 各一段，各自度为 1
func TestNetgeoChainKindChange(t *testing.T) {
	segs := []netSeg{
		ngSeg(1, "WS", 1, 2, 500, 0),
		ngSeg(2, "YS", 2, 3, 500, 0),
	}
	ch := buildNetChains(segs)
	if len(ch) != 2 {
		t.Fatalf("kind 变化处应断成 2 条链，实际 %d", len(ch))
	}
	if a, b := ngFind(ch, 1), ngFind(ch, 2); a == nil || b == nil || a.Kind != "WS" || b.Kind != "YS" {
		t.Fatalf("链 kind 不符: %+v", ch)
	}
}

// 环、自环、无节点管段不应丢失，也不应死循环；每段只属于一条链
func TestNetgeoChainLoopAndOrphans(t *testing.T) {
	segs := []netSeg{
		ngSeg(1, "YS", 1, 2, 300, 0),
		ngSeg(2, "YS", 2, 3, 300, 0),
		ngSeg(3, "YS", 3, 1, 300, 0), // 环
		ngSeg(4, "YS", 9, 9, 300, 0), // 自环
		ngSeg(5, "YS", 0, 0, 300, 0), // 无节点
	}
	ch := buildNetChains(segs)
	n := 0
	for _, c := range ch {
		n += c.SegCount
	}
	if n != len(segs) {
		t.Fatalf("管段应恰好各出现一次，期望 %d 实际 %d", len(segs), n)
	}
	if len(ch) != 3 {
		t.Fatalf("期望 环/自环/无节点 共 3 条链，实际 %d", len(ch))
	}
}

// 视窗用整条链外包框相交判断；顶点数截断按链等级从大到小保留
func TestNetgeoSelectViewportAndTruncate(t *testing.T) {
	segs := []netSeg{
		ngSeg(1, "YS", 1, 2, 300, 0),
		ngSeg(2, "YS", 2, 3, 300, 0),
		ngSeg(3, "YS", 3, 4, 300, 0), // 链 A：节点 1..4，lng 120.01~120.04
		ngSeg(10, "WS", 10, 11, 1500, 0),
		ngSeg(11, "WS", 11, 12, 1500, 0), // 链 B：节点 10..12，lng 120.10~120.12
	}
	ch := buildNetChains(segs)
	if len(ch) != 2 {
		t.Fatalf("期望 2 条链，实际 %d", len(ch))
	}
	// 视窗只覆盖链 A 的末端（起点 120.01 在视窗外），整条链外包框仍相交 → 命中
	hit, _, _ := selectNetChains(ch, 120.035, 30, 120.05, 32, 0, nil, 1000)
	if len(hit) != 1 || hit[0].Kind != "YS" {
		t.Fatalf("视窗相交判断不符: %+v", hit)
	}
	// kind 过滤
	hit, _, _ = selectNetChains(ch, 0, 0, 180, 90, 0, map[string]bool{"WS": true}, 1000)
	if len(hit) != 1 || hit[0].Kind != "WS" {
		t.Fatalf("kind 过滤不符: %+v", hit)
	}
	// 顶点上限 3：链 B（3 点，管径 1500）优先保留，链 A（4 点）被截断
	hit, trunc, verts := selectNetChains(ch, 0, 0, 180, 90, 0, nil, 3)
	if !trunc || len(hit) != 1 || hit[0].Kind != "WS" || verts != 3 {
		t.Fatalf("截断结果不符: trunc=%v n=%d verts=%d", trunc, len(hit), verts)
	}
}
