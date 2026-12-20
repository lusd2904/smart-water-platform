-- 0002 热点业务表复合索引优化（兼容 MySQL 8.0 与 SQLite，缺失表/列安全跳过）

-- @require-column monitor_readings.q
CREATE INDEX idx_mr_point_ts_q ON monitor_readings (point_id, ts, q);

-- @require-table metric_points
CREATE INDEX idx_mp_code_ts_plant ON metric_points (code, ts, plant_id);

-- @require-table alarms
CREATE INDEX idx_alarms_plant_status_created ON alarms (plant_id, status, created_at);

-- @require-table work_orders
CREATE INDEX idx_workorders_plant_status_created ON work_orders (plant_id, status, created_at);
