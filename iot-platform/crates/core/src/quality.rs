//! 遥测质量位判定引擎（与 Go 侧 `ext_iot_quality.go` 逻辑逐项一致）。

use std::collections::{BTreeMap, HashMap};

use dashmap::DashMap;

use crate::model::{EvaluatedSample, PropRule, QualityCode, TelemetryPacket};

/// 连续多少个相等的 analog 采样判定为恒值。
pub const FLAT_RUN: usize = 6;
/// 相邻变化超过量程跨度的比例阈值，超过判定为突变。
pub const SPIKE_FRAC: f64 = 0.3;
/// 设备时钟与接收时间最大允许偏差（10 分钟，早到或迟到均计为故障）。
pub const SKEW_LIMIT_MS: i64 = 10 * 60 * 1000;
/// 迟到阈值（接收时间晚于设备时间超过 60 秒）。
pub const LATE_LIMIT_MS: i64 = 60 * 1000;

/// 自检属性名列表。
const SELFCHECK_PROPS: [&str; 5] = ["batt_v", "tilt", "water_in", "case_temp", "case_hum"];

/// 单个自检属性是否故障。非自检属性返回 `false`。
pub fn is_selfcheck_bad(prop: &str, v: f64) -> bool {
    match prop {
        "batt_v" => !(3.0..=4.3).contains(&v),
        "tilt" => !(0.0..=30.0).contains(&v),
        "water_in" => v >= 1.0,
        "case_temp" => !(-20.0..=70.0).contains(&v),
        "case_hum" => !(0.0..=95.0).contains(&v),
        _ => false,
    }
}

/// 报文中出现的自检属性是否存在故障。缺少自检属性不算故障。
pub fn any_selfcheck_bad(props: &BTreeMap<String, Option<f64>>) -> bool {
    for prop in SELFCHECK_PROPS {
        if let Some(Some(v)) = props.get(prop) {
            if is_selfcheck_bad(prop, *v) {
                return true;
            }
        }
    }
    false
}

/// 设备时间与接收时间偏差是否超过 10 分钟（早到或迟到都算故障）。
pub fn is_skew_fault(device_ts_ms: i64, recv_ts_ms: i64) -> bool {
    let diff = (recv_ts_ms as i128) - (device_ts_ms as i128);
    diff.abs() > SKEW_LIMIT_MS as i128
}

/// 接收时间是否晚于设备时间超过 60 秒。设备时间在未来不算迟到。
pub fn is_late(device_ts_ms: i64, recv_ts_ms: i64) -> bool {
    let diff = (recv_ts_ms as i128) - (device_ts_ms as i128);
    diff > LATE_LIMIT_MS as i128
}

#[derive(Debug, Clone, Copy)]
struct LastMem {
    value: f64,
    run: usize,
}

/// 并发安全的遥测质量判定器，按 `(device_code, prop_code)` 维护上一个有效采样。
#[derive(Debug, Default)]
pub struct QualityEvaluator {
    mem: DashMap<(String, String), LastMem>,
}

impl QualityEvaluator {
    /// 创建空状态的质量判定器。
    pub fn new() -> Self {
        Self {
            mem: DashMap::new(),
        }
    }

    /// 判定单点质量位并原子更新前值状态。
    ///
    /// 优先级：故障 > 维护 > 缺测 > 超量程 > 恒值 > 突变 > 正常。
    /// 缺测会清除该键的前值，避免隔着缺口把恒值或突变连起来。
    pub fn judge_one(
        &self,
        device_code: &str,
        prop_code: &str,
        rule: Option<&PropRule>,
        value: Option<f64>,
        msg_fault: bool,
        msg_maint: bool,
    ) -> QualityCode {
        let key = (device_code.to_string(), prop_code.to_string());
        match self.mem.entry(key) {
            dashmap::mapref::entry::Entry::Occupied(mut occ) => {
                let prev = *occ.get();
                let q = compute_q(rule, Some(prev), value, msg_fault, msg_maint);
                match value {
                    None => {
                        occ.remove();
                    }
                    Some(v) => {
                        let run = if prev.value == v { prev.run + 1 } else { 1 };
                        occ.insert(LastMem { value: v, run });
                    }
                }
                q
            }
            dashmap::mapref::entry::Entry::Vacant(vac) => {
                let q = compute_q(rule, None, value, msg_fault, msg_maint);
                if let Some(v) = value {
                    vac.insert(LastMem { value: v, run: 1 });
                }
                q
            }
        }
    }

    /// 对整包遥测报文执行质量判定，返回每个属性的判定结果。
    pub fn evaluate_packet(
        &self,
        pkt: &TelemetryPacket,
        rules: &HashMap<String, PropRule>,
    ) -> Vec<EvaluatedSample> {
        let base_fault =
            pkt.fault || any_selfcheck_bad(&pkt.props) || is_skew_fault(pkt.ts_ms, pkt.recv_ts_ms);
        let base_maint = pkt.maint;
        let late = is_late(pkt.ts_ms, pkt.recv_ts_ms);

        let mut samples = Vec::with_capacity(pkt.props.len());
        for (prop_code, value) in &pkt.props {
            let pt_flag = pkt.point_flags.get(prop_code).copied();
            let msg_fault = base_fault || matches!(pt_flag, Some(QualityCode::Fault));
            let msg_maint = base_maint || matches!(pt_flag, Some(QualityCode::Maint));
            let q = self.judge_one(
                &pkt.device_code,
                prop_code,
                rules.get(prop_code),
                *value,
                msg_fault,
                msg_maint,
            );
            samples.push(EvaluatedSample {
                device_code: pkt.device_code.clone(),
                prop_code: prop_code.clone(),
                ts_ms: pkt.ts_ms,
                value: *value,
                q,
                late,
            });
        }
        samples
    }
}

fn compute_q(
    rule: Option<&PropRule>,
    prev: Option<LastMem>,
    value: Option<f64>,
    msg_fault: bool,
    msg_maint: bool,
) -> QualityCode {
    if msg_fault {
        return QualityCode::Fault;
    }
    if msg_maint {
        return QualityCode::Maint;
    }
    let Some(v) = value else {
        return QualityCode::Missing;
    };
    let Some(r) = rule else {
        return QualityCode::Ok;
    };
    if r.hi > r.lo && (v < r.lo || v > r.hi) {
        return QualityCode::OutOfRange;
    }
    if r.kind == "analog" {
        if let Some(p) = prev {
            if p.value == v && p.run + 1 >= FLAT_RUN {
                return QualityCode::Flatline;
            }
            if r.hi > r.lo && (v - p.value).abs() > SPIKE_FRAC * (r.hi - r.lo) {
                return QualityCode::Spike;
            }
        }
    }
    QualityCode::Ok
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::model::ProtocolKind;

    fn analog_rule(lo: f64, hi: f64) -> PropRule {
        PropRule {
            kind: "analog".to_string(),
            lo,
            hi,
            sample_sec: 60,
        }
    }

    fn make_pkt(
        ts_ms: i64,
        recv_ts_ms: i64,
        props: Vec<(&str, Option<f64>)>,
    ) -> TelemetryPacket {
        let mut map = BTreeMap::new();
        for (k, v) in props {
            map.insert(k.to_string(), v);
        }
        TelemetryPacket {
            protocol: ProtocolKind::Mqtt,
            plant_code: "P01".to_string(),
            product_key: "pump".to_string(),
            device_code: "DEV-01".to_string(),
            ts_ms,
            recv_ts_ms,
            seq: Some(1),
            props: map,
            maint: false,
            fault: false,
            backfill: false,
            point_flags: BTreeMap::new(),
        }
    }

    #[test]
    fn priority_fault_over_maint_over_missing_over_range() {
        let eval = QualityEvaluator::new();
        let mut rules = HashMap::new();
        rules.insert("level".to_string(), analog_rule(0.0, 10.0));

        // 故障优先于维护与缺测
        let mut pkt = make_pkt(1_000_000, 1_000_000, vec![("level", None)]);
        pkt.fault = true;
        pkt.maint = true;
        assert_eq!(eval.evaluate_packet(&pkt, &rules)[0].q, QualityCode::Fault);

        // 维护优先于缺测与超量程
        let mut pkt = make_pkt(1_000_000, 1_000_000, vec![("level", Some(99.0))]);
        pkt.maint = true;
        assert_eq!(eval.evaluate_packet(&pkt, &rules)[0].q, QualityCode::Maint);

        // 单点故障优先于整包维护
        let mut pkt = make_pkt(1_000_000, 1_000_000, vec![("level", Some(5.0))]);
        pkt.maint = true;
        pkt.point_flags
            .insert("level".to_string(), QualityCode::Fault);
        assert_eq!(eval.evaluate_packet(&pkt, &rules)[0].q, QualityCode::Fault);

        // 单点维护
        let mut pkt = make_pkt(1_000_000, 1_000_000, vec![("level", Some(5.0))]);
        pkt.point_flags
            .insert("level".to_string(), QualityCode::Maint);
        assert_eq!(eval.evaluate_packet(&pkt, &rules)[0].q, QualityCode::Maint);

        // 缺测
        let pkt = make_pkt(1_000_000, 1_000_000, vec![("level", None)]);
        assert_eq!(
            eval.evaluate_packet(&pkt, &rules)[0].q,
            QualityCode::Missing
        );

        // 超量程
        let pkt = make_pkt(1_000_000, 1_000_000, vec![("level", Some(10.1))]);
        assert_eq!(
            eval.evaluate_packet(&pkt, &rules)[0].q,
            QualityCode::OutOfRange
        );
    }

    #[test]
    fn selfcheck_and_skew_and_late() {
        let eval = QualityEvaluator::new();
        let mut rules = HashMap::new();
        rules.insert("level".to_string(), analog_rule(0.0, 10.0));

        // 正常自检边界
        let pkt = make_pkt(
            1_000_000,
            1_000_000,
            vec![
                ("level", Some(2.0)),
                ("batt_v", Some(3.0)),
                ("tilt", Some(30.0)),
                ("water_in", Some(0.0)),
                ("case_temp", Some(-20.0)),
                ("case_hum", Some(95.0)),
            ],
        );
        let res = eval.evaluate_packet(&pkt, &rules);
        assert!(res.iter().all(|s| s.q == QualityCode::Ok && !s.late));

        // 各项自检异常均判整包故障
        for bad in [
            ("batt_v", 2.9),
            ("batt_v", 4.31),
            ("tilt", -0.1),
            ("tilt", 30.1),
            ("water_in", 1.0),
            ("case_temp", -20.1),
            ("case_temp", 70.1),
            ("case_hum", -0.1),
            ("case_hum", 95.1),
        ] {
            let pkt = make_pkt(
                1_000_000,
                1_000_000,
                vec![("level", Some(2.0)), (bad.0, Some(bad.1))],
            );
            assert!(
                eval.evaluate_packet(&pkt, &rules)
                    .iter()
                    .all(|s| s.q == QualityCode::Fault),
                "自检异常未触发故障: {:?}",
                bad
            );
        }

        // 迟到 61 秒：late=true，但 q 保持正常（使用独立评估器避免前序自检用例累积恒值）
        let fresh = QualityEvaluator::new();
        let pkt = make_pkt(1_000_000, 1_061_000, vec![("level", Some(2.0))]);
        let res = fresh.evaluate_packet(&pkt, &rules);
        assert_eq!(res[0].q, QualityCode::Ok);
        assert!(res[0].late);

        // 未来时间不算迟到
        let pkt = make_pkt(1_061_000, 1_000_000, vec![("level", Some(2.0))]);
        assert!(!fresh.evaluate_packet(&pkt, &rules)[0].late);

        // 偏差超 10 分钟（早到与迟到）判故障
        let pkt = make_pkt(1_000_000, 1_600_001, vec![("level", Some(2.0))]);
        let res = fresh.evaluate_packet(&pkt, &rules);
        assert_eq!(res[0].q, QualityCode::Fault);
        assert!(res[0].late);

        let pkt = make_pkt(1_600_001, 1_000_000, vec![("level", Some(2.0))]);
        let res = fresh.evaluate_packet(&pkt, &rules);
        assert_eq!(res[0].q, QualityCode::Fault);
        assert!(!res[0].late);
    }

    #[test]
    fn flatline_spike_and_missing_resets_memory() {
        let eval = QualityEvaluator::new();
        let mut rules = HashMap::new();
        rules.insert("level".to_string(), analog_rule(0.0, 10.0));

        // 连续 5 个相等值仍正常，第 6 个判恒值
        for i in 1..=5 {
            let pkt = make_pkt(1_000_000, 1_000_000, vec![("level", Some(3.0))]);
            assert_eq!(
                eval.evaluate_packet(&pkt, &rules)[0].q,
                QualityCode::Ok,
                "第 {} 次不应判恒值",
                i
            );
        }
        let pkt = make_pkt(1_000_000, 1_000_000, vec![("level", Some(3.0))]);
        assert_eq!(
            eval.evaluate_packet(&pkt, &rules)[0].q,
            QualityCode::Flatline
        );

        // 突变：跨度 10，30% 为 3.0；变化 3.0 不判，3.01 判突变
        let pkt = make_pkt(1_000_000, 1_000_000, vec![("level", Some(6.0))]);
        assert_eq!(eval.evaluate_packet(&pkt, &rules)[0].q, QualityCode::Ok);
        let pkt = make_pkt(1_000_000, 1_000_000, vec![("level", Some(2.99))]);
        assert_eq!(eval.evaluate_packet(&pkt, &rules)[0].q, QualityCode::Spike);

        // 缺测清前值，后续不会接上突变
        let pkt = make_pkt(1_000_000, 1_000_000, vec![("level", None)]);
        assert_eq!(
            eval.evaluate_packet(&pkt, &rules)[0].q,
            QualityCode::Missing
        );
        let pkt = make_pkt(1_000_000, 1_000_000, vec![("level", Some(9.5))]);
        assert_eq!(eval.evaluate_packet(&pkt, &rules)[0].q, QualityCode::Ok);
    }

    #[test]
    fn non_analog_and_disabled_range_rules() {
        let eval = QualityEvaluator::new();
        let mut rules = HashMap::new();
        rules.insert(
            "switch".to_string(),
            PropRule {
                kind: "digital".to_string(),
                lo: 0.0,
                hi: 1.0,
                sample_sec: 60,
            },
        );
        for _ in 0..8 {
            let pkt = make_pkt(1_000_000, 1_000_000, vec![("switch", Some(1.0))]);
            assert_eq!(eval.evaluate_packet(&pkt, &rules)[0].q, QualityCode::Ok);
        }
        let pkt = make_pkt(1_000_000, 1_000_000, vec![("switch", Some(0.0))]);
        assert_eq!(eval.evaluate_packet(&pkt, &rules)[0].q, QualityCode::Ok);
    }
}
