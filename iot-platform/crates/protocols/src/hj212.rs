//! 环保国标 HJ 212-2017 协议帧解码与应答构建。

use std::collections::BTreeMap;

use chrono::{FixedOffset, NaiveDateTime, TimeZone};
use sw_iot_core::model::{ProtocolKind, QualityCode, TelemetryPacket};

use crate::ProtocolError;

/// HJ 212-2017 帧解码结果。
#[derive(Debug, Clone, PartialEq)]
pub struct Hj212Frame {
    pub qn: String,
    pub st: String,
    pub cn: String,
    pub pw: String,
    pub mn: String,
    pub flag: String,
    /// `DataTime`（按 Asia/Shanghai `+08:00` 解析为 Unix 毫秒）。
    pub data_time_ms: Option<i64>,
    pub recv_ts_ms: i64,
    pub props: BTreeMap<String, Option<f64>>,
    pub point_flags: BTreeMap<String, QualityCode>,
    pub raw_cp: String,
}

impl Hj212Frame {
    /// 转换为统一遥测报文（默认 `plant_code` 为空、`product_key` 为 `"hj212"`）。
    pub fn to_telemetry(&self) -> TelemetryPacket {
        self.to_telemetry_with("", "hj212")
    }

    /// 指定厂站编码与产品标识转换为统一遥测报文。
    pub fn to_telemetry_with(&self, plant_code: &str, product_key: &str) -> TelemetryPacket {
        TelemetryPacket {
            protocol: ProtocolKind::Hj212,
            plant_code: plant_code.to_string(),
            product_key: product_key.to_string(),
            device_code: self.mn.clone(),
            ts_ms: self.data_time_ms.unwrap_or(self.recv_ts_ms),
            recv_ts_ms: self.recv_ts_ms,
            seq: None,
            props: self.props.clone(),
            maint: false,
            fault: false,
            backfill: false,
            point_flags: self.point_flags.clone(),
        }
    }
}

/// HJ 212-2017 标准 CRC-16 校验（附录 A：初值 `0xFFFF`，循环高字节异或 + 多项式 `0xA001` 右移 8 次）。
pub fn crc16_hj212(data: &[u8]) -> u16 {
    let mut crc_reg: u16 = 0xFFFF;
    for &b in data {
        crc_reg = (crc_reg >> 8) ^ (b as u16);
        for _ in 0..8 {
            let check = crc_reg & 0x0001;
            crc_reg >>= 1;
            if check != 0 {
                crc_reg ^= 0xA001;
            }
        }
    }
    crc_reg
}

/// 水务标准 HJ 212 因子编码映射；未知因子保留原编码。
pub fn map_factor_code(raw: &str) -> &str {
    match raw {
        "w01018" => "cod_out",
        "w01019" => "cod_in",
        "w21003" => "nh3_out",
        "w21001" => "tn_out",
        "w21011" => "tp_out",
        "w01001" => "ph",
        "w00000" => "flow",
        "w01009" => "do_avg",
        "w01012" => "ss",
        "w01003" => "turbidity",
        "w01010" => "temp",
        other => other,
    }
}

/// 映射 HJ 212 因子质控旗标。
pub fn map_factor_flag(flag: &str) -> Option<QualityCode> {
    match flag.trim().to_ascii_uppercase().as_str() {
        "M" => Some(QualityCode::Maint),
        "F" | "D" | "B" | "T" | "S" => Some(QualityCode::Fault),
        _ => None,
    }
}

/// 按 Asia/Shanghai（`+08:00`）解析 `yyyyMMddHHmmss` 为 Unix 毫秒。
fn parse_shanghai_datetime(raw: &str) -> Result<i64, ProtocolError> {
    let naive = NaiveDateTime::parse_from_str(raw.trim(), "%Y%m%d%H%M%S")
        .map_err(|_| ProtocolError::InvalidField(format!("HJ212 DataTime 格式非法: {raw}")))?;
    let offset = FixedOffset::east_opt(8 * 3600)
        .ok_or_else(|| ProtocolError::InvalidField("时区偏移构造失败".to_string()))?;
    let dt = offset
        .from_local_datetime(&naive)
        .single()
        .ok_or_else(|| ProtocolError::InvalidField(format!("HJ212 DataTime 转换失败: {raw}")))?;
    Ok(dt.timestamp_millis())
}

/// 解码单条 HJ 212-2017 协议帧（兼容无尾部 `\r\n` 的切片输入）。
pub fn decode_frame(frame: &str, recv_ts_ms: i64) -> Result<Hj212Frame, ProtocolError> {
    let trimmed = frame.strip_suffix("\r\n").unwrap_or(frame);
    if trimmed.len() < 10 {
        return Err(ProtocolError::Truncated("HJ212 帧不足 10 字节".to_string()));
    }
    if !trimmed.starts_with("##") {
        return Err(ProtocolError::InvalidFrame("HJ212 帧头必须为 ##".to_string()));
    }
    let len_str = &trimmed[2..6];
    let declared_len: usize = len_str
        .parse()
        .map_err(|_| ProtocolError::InvalidField(format!("HJ212 长度字段非法: {len_str}")))?;

    let body_and_crc = &trimmed[6..];
    if body_and_crc.len() < 4 {
        return Err(ProtocolError::Truncated("HJ212 缺少 4 位 CRC 字段".to_string()));
    }
    let data = &body_and_crc[..body_and_crc.len() - 4];
    let crc_str = &body_and_crc[body_and_crc.len() - 4..];

    if declared_len != data.len() {
        return Err(ProtocolError::LengthMismatch {
            declared: declared_len,
            actual: data.len(),
        });
    }
    if !crc_str.bytes().all(|b| b.is_ascii_hexdigit()) {
        return Err(ProtocolError::InvalidField(format!(
            "HJ212 CRC 字符非法: {crc_str}"
        )));
    }
    let got_crc = u16::from_str_radix(crc_str, 16)
        .map_err(|_| ProtocolError::InvalidField(format!("HJ212 CRC 解析失败: {crc_str}")))?;
    let expected_crc = crc16_hj212(data.as_bytes());
    if got_crc != expected_crc {
        return Err(ProtocolError::CrcMismatch {
            expected: expected_crc,
            actual: got_crc,
        });
    }

    let cp_idx = data
        .find("CP=&&")
        .ok_or_else(|| ProtocolError::InvalidFrame("HJ212 数据段缺少 CP=&&".to_string()))?;
    let header_part = &data[..cp_idx];
    let cp_tail = &data[cp_idx + 5..];
    let cp_body = cp_tail
        .strip_suffix("&&")
        .ok_or_else(|| ProtocolError::InvalidFrame("HJ212 CP 段未以 && 结尾".to_string()))?;

    let mut qn = String::new();
    let mut st = String::new();
    let mut cn = String::new();
    let mut pw = String::new();
    let mut mn = String::new();
    let mut flag = String::new();

    for item in header_part.split(';') {
        if item.is_empty() {
            continue;
        }
        if let Some((k, v)) = item.split_once('=') {
            match k.trim() {
                "QN" => qn = v.trim().to_string(),
                "ST" => st = v.trim().to_string(),
                "CN" => cn = v.trim().to_string(),
                "PW" => pw = v.trim().to_string(),
                "MN" => mn = v.trim().to_string(),
                "Flag" => flag = v.trim().to_string(),
                _ => {}
            }
        }
    }

    let mut data_time_ms = None;
    let mut props = BTreeMap::new();
    let mut point_flags = BTreeMap::new();

    for group in cp_body.split(';') {
        if group.is_empty() {
            continue;
        }
        for pair in group.split(',') {
            if pair.is_empty() {
                continue;
            }
            let Some((key, val)) = pair.split_once('=') else {
                continue;
            };
            let key = key.trim();
            let val = val.trim();
            if key == "DataTime" {
                data_time_ms = Some(parse_shanghai_datetime(val)?);
            } else if let Some(factor) = key.strip_suffix("-Rtd") {
                let mapped = map_factor_code(factor).to_string();
                let parsed = if val.is_empty() {
                    None
                } else {
                    let v: f64 = val.parse().map_err(|_| {
                        ProtocolError::InvalidField(format!("HJ212 因子数值非法: {key}={val}"))
                    })?;
                    Some(v)
                };
                props.insert(mapped, parsed);
            } else if let Some(factor) = key.strip_suffix("-Flag") {
                if let Some(q) = map_factor_flag(val) {
                    point_flags.insert(map_factor_code(factor).to_string(), q);
                }
            }
        }
    }

    Ok(Hj212Frame {
        qn,
        st,
        cn,
        pw,
        mn,
        flag,
        data_time_ms,
        recv_ts_ms,
        props,
        point_flags,
        raw_cp: cp_body.to_string(),
    })
}

/// 构造 HJ 212-2017 标准 `CN=9014` 数据应答帧（含 4 位长度、4 位大写 hex CRC16 与 `\r\n`）。
pub fn build_ack(qn: &str, mn: &str) -> String {
    let data = format!("QN={qn};ST=91;CN=9014;PW=123456;MN={mn};Flag=4;CP=&&&&");
    let crc = crc16_hj212(data.as_bytes());
    format!("##{:04}{data}{crc:04X}\r\n", data.len())
}

#[cfg(test)]
mod tests {
    use super::*;

    fn wrap_frame(data: &str) -> String {
        let crc = crc16_hj212(data.as_bytes());
        format!("##{:04}{data}{crc:04X}\r\n", data.len())
    }

    #[test]
    fn decode_valid_frame_and_factor_flag_mapping() {
        let data = "QN=20261220120000001;ST=32;CN=2011;PW=123456;MN=MN-WQ-001;Flag=5;\
CP=&&DataTime=20261220120000;w01018-Rtd=28.5,w01018-Flag=N;w21003-Rtd=1.2,w21003-Flag=M;\
w01001-Rtd=7.15,w01001-Flag=F;w99999-Rtd=42.0,w99999-Flag=D&&";
        let raw = wrap_frame(data);
        let parsed = decode_frame(&raw, 1_766_203_200_000).expect("合法 HJ212 帧应解码成功");

        assert_eq!(parsed.qn, "20261220120000001");
        assert_eq!(parsed.st, "32");
        assert_eq!(parsed.cn, "2011");
        assert_eq!(parsed.mn, "MN-WQ-001");
        assert_eq!(parsed.props.get("cod_out"), Some(&Some(28.5)));
        assert_eq!(parsed.props.get("nh3_out"), Some(&Some(1.2)));
        assert_eq!(parsed.props.get("ph"), Some(&Some(7.15)));
        assert_eq!(parsed.props.get("w99999"), Some(&Some(42.0)));
        assert!(!parsed.point_flags.contains_key("cod_out"));
        assert_eq!(parsed.point_flags.get("nh3_out"), Some(&QualityCode::Maint));
        assert_eq!(parsed.point_flags.get("ph"), Some(&QualityCode::Fault));
        assert_eq!(parsed.point_flags.get("w99999"), Some(&QualityCode::Fault));

        // 兼容无尾部 \r\n
        let no_crlf = raw.trim_end_matches("\r\n");
        assert_eq!(decode_frame(no_crlf, 1_766_203_200_000).unwrap(), parsed);

        let pkt = parsed.to_telemetry_with("P01", "wq");
        assert_eq!(pkt.protocol, ProtocolKind::Hj212);
        assert_eq!(pkt.device_code, "MN-WQ-001");
        assert_eq!(pkt.plant_code, "P01");
        assert_eq!(pkt.product_key, "wq");
        // 2026-12-20 12:00:00 +08:00 == 2026-12-20 04:00:00 UTC
        assert_eq!(
            pkt.ts_ms,
            chrono::DateTime::parse_from_rfc3339("2026-12-20T12:00:00+08:00")
                .unwrap()
                .timestamp_millis()
        );
    }

    #[test]
    fn reject_bad_crc_and_truncated_and_len_mismatch() {
        let data = "QN=1;ST=32;CN=2011;PW=123456;MN=M1;Flag=5;CP=&&DataTime=20261220120000;w01001-Rtd=7.0&&";
        let valid = wrap_frame(data);

        // CRC 破坏
        let mut bad_crc = valid.clone();
        bad_crc.replace_range(valid.len() - 6..valid.len() - 2, "0000");
        assert!(matches!(
            decode_frame(&bad_crc, 0),
            Err(ProtocolError::CrcMismatch { .. })
        ));

        // 半包/截断
        assert!(matches!(
            decode_frame(&valid[..15], 0),
            Err(ProtocolError::LengthMismatch { .. })
        ));
        assert!(matches!(
            decode_frame("##001", 0),
            Err(ProtocolError::Truncated(_))
        ));

        // 声明长度不符
        let bad_len = format!("##{:04}{}", data.len() + 1, &valid[6..]);
        assert!(matches!(
            decode_frame(&bad_len, 0),
            Err(ProtocolError::LengthMismatch { .. })
        ));
    }

    #[test]
    fn ack_round_trip() {
        let ack = build_ack("20261220120000999", "MN-ACK-01");
        assert!(ack.ends_with("\r\n"));
        let decoded = decode_frame(&ack, 1000).expect("ACK 应可自解码回环");
        assert_eq!(decoded.qn, "20261220120000999");
        assert_eq!(decoded.mn, "MN-ACK-01");
        assert_eq!(decoded.st, "91");
        assert_eq!(decoded.cn, "9014");
        assert_eq!(decoded.flag, "4");
    }
}
