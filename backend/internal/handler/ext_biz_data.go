package handler

// T22-4 业务系统 —— 数据治理（/api/biz/data）：数据集成 / 数据资产 / 数据质量（含整改）/ 指标语义 / 数据共享（含审批）/ 数据运维
//
// 复用 ext_data.go 的 handler：各 handler 内部已按 mw.Get(c).PlantIDs 过滤（集团视角额外包含 plant_id=0 的集团级记录），
// 这里只换一层业务端权限：读接口受菜单 data 控制（bizMenuGuard），写接口改用业务端按钮码：
//   - data.quality.fix   质量问题整改 / 闭环（不限层级；集团、区域、厂长默认可用，与原 workorder.create 口径一致）
//   - data.share.approve 共享申请审批通过 / 驳回（Level=region：区域及以上可用；厂长 plant_mgr 默认不授予，层级校验兜底）
// 原 /api/data/* 保留不动（smoke.py、write_check.py 仍在用），仍按系统权限 workorder.create / workorder.approve 校验。
//
// 已有库：biz_role_perms 的角色行由 bizMigrateT224 一次性追加默认矩阵里的新按钮码
// （sw_migrations 标记 t22_4_data_buttons），只追加缺失项，不删、不改其他按钮，之后人工去掉的码不会被加回。

import (
	"fmt"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// bizButtonsT224 T22-4 新增的按钮码（已有库追加用）
var bizButtonsT224 = []string{"data.quality.fix", "data.share.approve"}

func (h *H) bizRegData(g *gin.RouterGroup) {
	bizR(g, "GET", "/integration/overview", "数据集成总览", h.dataIntegration)
	bizR(g, "GET", "/integration/sources", "数据接入源列表", h.dataSources)
	bizR(g, "GET", "/asset/overview", "数据资产总览", h.dataAssetOverview)
	bizR(g, "GET", "/asset/list", "数据资产目录", h.dataAssets)
	bizR(g, "GET", "/asset/:id/lineage", "数据资产血缘", h.dataLineage)
	bizR(g, "GET", "/quality/overview", "数据质量总览", h.dataQualityOverview)
	bizR(g, "GET", "/quality/issues", "数据质量问题列表", h.dataIssues)
	bizR(g, "PATCH", "/quality/issues/:id", "数据质量问题整改", bizNeed("data.quality.fix"), h.dataIssueUpdate)
	bizR(g, "GET", "/metric/overview", "指标语义总览", h.dataMetricOverview)
	bizR(g, "GET", "/share/overview", "数据共享总览", h.dataShareOverview)
	bizR(g, "GET", "/share/applies", "数据共享申请列表", h.dataApplies)
	bizR(g, "PATCH", "/share/applies/:id", "数据共享申请审批", bizNeed("data.share.approve"), h.dataApplyUpdate)
	bizR(g, "GET", "/ops/overview", "数据运维总览", h.dataOpsOverview)
	bizR(g, "GET", "/ops/jobs", "数据任务日志", h.dataJobs)

	if ok, err := h.bizMigrateT224(); err != nil {
		fmt.Println("biz migrate t22-4:", err)
	} else if ok {
		fmt.Println("biz migrate: t22-4 data buttons applied")
	}
}

// bizMigrateT224 已有库一次性追加 T22-4 按钮码：每个角色行只追加默认矩阵里有、该行还没有的码；
// 按钮为 "*" 的行（admin）跳过。空库时这里没有行可改，随后 bizSeedCommon 按默认矩阵建行（已含新码）。
func (h *H) bizMigrateT224() (bool, error) {
	return h.migrateOnce("t22_4_data_buttons", func(tx *gorm.DB) error {
		var rows []BizRolePerm
		if err := tx.Find(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			d, ok := bizDefaultPerms[r.RoleCode]
			if !ok || strings.TrimSpace(r.Buttons) == "*" {
				continue
			}
			have, want := map[string]bool{}, map[string]bool{}
			list := bizSplit(r.Buttons)
			for _, x := range list {
				have[x] = true
			}
			for _, x := range d.buttons {
				want[x] = true
			}
			added := false
			for _, x := range bizButtonsT224 {
				if want[x] && !have[x] {
					list, added = append(list, x), true
				}
			}
			if !added {
				continue
			}
			if err := tx.Model(&BizRolePerm{}).Where("id = ?", r.ID).Update("buttons", strings.Join(list, ",")).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
