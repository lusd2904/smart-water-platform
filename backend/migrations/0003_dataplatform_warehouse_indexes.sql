-- 0003 数据中台 T55 物理数仓表高频复合索引（兼容 MySQL 8.0 与 SQLite，缺失表安全跳过）

-- @require-table dws_wq_day
CREATE INDEX idx_dws_wq_day_month_plant ON dws_wq_day (month, plant_id);

-- @require-table dws_energy_day
CREATE INDEX idx_dws_energy_day_month_plant ON dws_energy_day (month, plant_id);

-- @require-table dws_ops_day
CREATE INDEX idx_dws_ops_day_day_plant ON dws_ops_day (day, plant_id);

-- @require-table ads_gov_report
CREATE INDEX idx_ads_gov_report_month_plant ON ads_gov_report (month, plant_id);

-- @require-table dp_elt_runs
CREATE INDEX idx_dp_elt_runs_status_started ON dp_elt_runs (status, started_at);
