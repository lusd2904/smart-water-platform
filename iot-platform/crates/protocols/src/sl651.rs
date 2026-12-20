//! 水文国标 SL 651-2014 协议帧解码与下行确认帧构建。

use std::collections::BTreeMap;

use chrono::{FixedOffset, NaiveDateTime, TimeZone};
use sw_iot_core::model::{ProtocolKind, TelemetryPacket};

use crate::ProtocolError;

const STX: u8 = 0x02;
const ETX: u8 = 0x03;
const ETB: u8 = 0x05;

/// SL 651-2014 帧解码结果。
#[derive(Debug, Clone, PartialEq)]
pub struct Sl651Frame {
    /// 中心站地址（1 字节）。
    pub center: u8,
    /// 遥测站地址（5 字节 BCD）。
    pub station_bcd: [u8; 5],
    /// 遥测站地址十六进制字符串表示。
    pub station_id: String,
    /// 密码（2 字节）。
    pub password: [u8; 2],
    /// 功能码（`0x2F` 心跳 / `0x30` 测试报 / `0x32` 定时报 / `0x34` 小时报）。
    pub func: u8,
    /// 传输方向高 4 位（`0x0` 上行，`0x8` 下行）。
    pub direction: u8,
    /// 正文字节长度。
    pub body_len: usize,
    /// 结束符（`0x03` 或 `0x05`）。
    pub etx: u8,
    /// 观测时间（若正文中包含 `0xF1 0xF1` 时间要素，按 `+08:00` 转为 Unix 毫秒）。
    pub obs_time_ms: Option<i64>,
    pub recv_ts_ms: i64,
    /// 解析后的测值字典；`None` 表示全 `0xAA` 缺测。
    pub props: BTreeMap<String, Option<f64>>,
}

impl Sl651Frame {
    /// 转换为统一遥测报文。
    pub fn to_telemetry(&self) -> TelemetryPacket {
        self.to_telemetry_with("", "sl651")
    }

    /// 指定厂站编码与产品标识转换为统一遥测报文。
    pub fn to_telemetry_with(&self, plant_code: &str, product_key: &str) -> TelemetryPacket {
        TelemetryPacket {
            protocol: ProtocolKind::Sl651,
            plant_code: plant_code.to_string(),
            product_key: product_key.to_string(),
            device_code: self.station_id.clone(),
            ts_ms: self.obs_time_ms.unwrap_or(self.recv_ts_ms),
            recv_ts_ms: self.recv_ts_ms,
            seq: None,
            props: self.props.clone(),
            maint: false,
            fault: false,
            backfill: false,
            point_flags: BTreeMap::new(),
        }
    }
}

/// 标准 CRC-16/MODBUS（初值 `0xFFFF`，低位先右移异或多项式 `0xA001`）。
pub fn crc16_modbus(data: &[u8]) -> u16 {
    let mut crc: u16 = 0xFFFF;
    for &b in data {
        crc ^= b as u16;
        for _ in 0..8 {
            if crc & 0x0001 != 0 {
                crc = (crc >> 1) ^ 0xA001;
            } else {
                crc >>= 1;
            }
        }
    }
    crc
}

fn bcd_to_hex(bytes: &[u8]) -> String {
    let mut s = String::with_capacity(bytes.len() * 2);
    for &b in bytes {
        s.push(char::from_digit((b >> 4) as u32, 16).unwrap_or('0'));
        s.push(char::from_digit((b & 0x0F) as u32, 16).unwrap_or('0'));
    }
    s.to_ascii_uppercase()
}

fn parse_bcd_time(bytes: &[u8]) -> Result<i64, ProtocolError> {
    if bytes.len() != 6 {
        return Err(ProtocolError::Truncated("SL651 观测时间不足 6 字节".to_string()));
    }
    let hex_str = bcd_to_hex(bytes);
    let full = format!("20{hex_str}");
    let naive = NaiveDateTime::parse_from_str(&full, "%Y%m%d%H%M%S")
        .map_err(|_| ProtocolError::InvalidField(format!("SL651 观测时间非法: {full}")))?;
    let offset = FixedOffset::east_opt(8 * 3600)
        .ok_or_else(|| ProtocolError::InvalidField("时区偏移构造失败".to_string()))?;
    let dt = offset
        .from_local_datetime(&naive)
        .single()
        .ok_or_else(|| ProtocolError::InvalidField(format!("SL651 观测时间转换失败: {full}")))?;
    Ok(dt.timestamp_millis())
}

/// 解码 BCD 数值（支持前导 `0xFF` 负号字节与全 `0xAA` 缺测标记）。
fn decode_bcd_value(raw: &[u8], decimals: u8) -> Result<Option<f64>, ProtocolError> {
    if raw.is_empty() {
        return Err(ProtocolError::InvalidField("SL651 BCD 要素数据为空".to_string()));
    }
    if raw.iter().all(|&b| b == 0xAA) {
        return Ok(None);
    }
    let (negative, digits_slice) = if raw[0] == 0xFF {
        (true, &raw[1..])
    } else {
        (false, raw)
    };
    if digits_slice.is_empty() {
        return Err(ProtocolError::InvalidField("SL651 负号后缺少数值".to_string()));
    }
    let mut acc: i64 = 0;
    for &b in digits_slice {
        let hi = b >> 4;
        let lo = b & 0x0F;
        if hi > 9 || lo > 9 {
            return Err(ProtocolError::InvalidField(format!(
                "SL651 非法 BCD 字节: 0x{b:02X}"
            )));
        }
        acc = acc * 100 + (hi as i64) * 10 + (lo as i64);
    }
    let scale = 10f64.powi(-(decimals as i32));
    let mut val = (acc as f64) * scale;
    if negative {
        val = -val;
    }
    Ok(Some(val))
}

/// 核心要素标识符映射（返回规范属性名与默认小数位数）。
fn map_element_id(id: u8) -> (String, u8) {
    match id {
        0x39 => ("water_level".to_string(), 3), // 河道水位 0.001m
        0x20 => ("rain_inst".to_string(), 1),   // 瞬时降水量 0.1mm
        0x26 => ("rain_total".to_string(), 1),  // 累计降水量 0.1mm
        0x27 => ("flow".to_string(), 3),        // 瞬时流量 0.001m³/s
        0x38 => ("batt_v".to_string(), 2),      // 电源电压 0.01V
        other => (format!("el_{other:02x}"), 0),
    }
}

/// 解码单条 SL 651-2014 报文帧。
pub fn decode_frame(bytes: &[u8], recv_ts_ms: i64) -> Result<Sl651Frame, ProtocolError> {
    // 最小帧长：帧头(2) + 中心站(1) + 遥测站(5) + 密码(2) + 功能码(1) + 方向长度(2) + STX(1) + ETX(1) + CRC(2) = 17
    if bytes.len() < 17 {
        return Err(ProtocolError::Truncated("SL651 帧不足 17 字节".to_string()));
    }
    if bytes[0] != 0x7E || bytes[1] != 0x7E {
        return Err(ProtocolError::InvalidFrame("SL651 帧头必须为 0x7E 0x7E".to_string()));
    }
    let center = bytes[2];
    let mut station_bcd = [0u8; 5];
    station_bcd.copy_from_slice(&bytes[3..8]);
    let station_id = bcd_to_hex(&station_bcd);
    let password = [bytes[8], bytes[9]];
    let func = bytes[10];
    let dir_len = u16::from_be_bytes([bytes[11], bytes[12]]);
    let direction = ((dir_len >> 12) & 0x0F) as u8;
    let body_len = (dir_len & 0x0FFF) as usize;

    if bytes[13] != STX {
        return Err(ProtocolError::InvalidFrame(format!(
            "SL651 缺少 STX(0x02)，实际为 0x{:02X}",
            bytes[13]
        )));
    }
    let expected_total = 14 + body_len + 1 + 2;
    if bytes.len() < expected_total {
        return Err(ProtocolError::Truncated(format!(
            "SL651 帧长度不足: 期望 {expected_total}，实际 {}",
            bytes.len()
        )));
    }
    if bytes.len() > expected_total {
        return Err(ProtocolError::LengthMismatch {
            declared: expected_total,
            actual: bytes.len(),
        });
    }

    let etx_idx = 14 + body_len;
    let etx = bytes[etx_idx];
    if etx != ETX && etx != ETB {
        return Err(ProtocolError::InvalidFrame(format!(
            "SL651 非法结束符: 0x{etx:02X}"
        )));
    }

    let expected_crc = crc16_modbus(&bytes[..=etx_idx]);
    let actual_crc = u16::from_be_bytes([bytes[etx_idx + 1], bytes[etx_idx + 2]]);
    if expected_crc != actual_crc {
        return Err(ProtocolError::CrcMismatch {
            expected: expected_crc,
            actual: actual_crc,
        });
    }

    let body = &bytes[14..etx_idx];
    let mut obs_time_ms = None;
    let mut props = BTreeMap::new();
    let mut pos = 0usize;

    while pos < body.len() {
        let id = body[pos];
        // 观测时间引导符 0xF1 0xF1 + 6 字节 BCD (yyMMddHHmmss)
        if id == 0xF1 && pos + 1 < body.len() && body[pos + 1] == 0xF1 {
            if pos + 8 > body.len() {
                return Err(ProtocolError::Truncated("SL651 观测时间要素被截断".to_string()));
            }
            obs_time_ms = Some(parse_bcd_time(&body[pos + 2..pos + 8])?);
            pos += 8;
            continue;
        }
        // 遥测站地址引导符 0xF0 0xF0 + 5 字节 BCD
        if id == 0xF0 && pos + 1 < body.len() && body[pos + 1] == 0xF0 {
            if pos + 7 > body.len() {
                return Err(ProtocolError::Truncated("SL651 站址要素被截断".to_string()));
            }
            pos += 7;
            continue;
        }
        if pos + 2 > body.len() {
            return Err(ProtocolError::Truncated("SL651 要素缺少定义字节".to_string()));
        }
        let def = body[pos + 1];
        let val_len = (def >> 3) as usize;
        let def_dec = def & 0x07;
        if val_len == 0 || pos + 2 + val_len > body.len() {
            return Err(ProtocolError::Truncated(format!(
                "SL651 要素 0x{id:02X} 数据长度非法或截断: len={val_len}"
            )));
        }
        let (code, default_dec) = map_element_id(id);
        let decimals = if def_dec > 0 { def_dec } else { default_dec };
        let value = decode_bcd_value(&body[pos + 2..pos + 2 + val_len], decimals)?;
        props.insert(code, value);
        pos += 2 + val_len;
    }

    Ok(Sl651Frame {
        center,
        station_bcd,
        station_id,
        password,
        func,
        direction,
        body_len,
        etx,
        obs_time_ms,
        recv_ts_ms,
        props,
    })
}

/// 生成带 CRC16-MODBUS（大端）的 SL 651-2014 下行确认帧。
pub fn build_ack(center: u8, station_bcd: [u8; 5], password: [u8; 2], func: u8) -> Vec<u8> {
    let mut frame = Vec::with_capacity(17);
    frame.extend_from_slice(&[0x7E, 0x7E, center]);
    frame.extend_from_slice(&station_bcd);
    frame.extend_from_slice(&password);
    frame.push(func);
    // 高 4 位 0x8 表示下行确认，低 12 位 0x000 表示正文长度为 0
    frame.extend_from_slice(&[0x80, 0x00]);
    frame.push(STX);
    frame.push(ETX);
    let crc = crc16_modbus(&frame);
    frame.extend_from_slice(&crc.to_be_bytes());
    frame
}

#[cfg(test)]
mod tests {
    use super::*;

    fn build_uplink(func: u8, body: &[u8]) -> Vec<u8> {
        let mut frame = Vec::with_capacity(17 + body.len());
        frame.extend_from_slice(&[0x7E, 0x7E, 0x01]);
        frame.extend_from_slice(&[0x00, 0x12, 0x34, 0x56, 0x78]);
        frame.extend_from_slice(&[0x12, 0x34]);
        frame.push(func);
        frame.extend_from_slice(&(body.len() as u16).to_be_bytes());
        frame.push(STX);
        frame.extend_from_slice(body);
        frame.push(ETX);
        let crc = crc16_modbus(&frame);
        frame.extend_from_slice(&crc.to_be_bytes());
        frame
    }

    #[test]
    fn decode_core_elements_and_negative_and_missing() {
        // 要素定义字节 = (byte_len << 3) | decimals
        let mut body = Vec::new();
        // 观测时间 2026-12-20 08:30:00
        body.extend_from_slice(&[0xF1, 0xF1, 0x26, 0x12, 0x20, 0x08, 0x30, 0x00]);
        // 河道水位 0x39：4字节（前导 0xFF 负号 + 12.345m）
        body.extend_from_slice(&[0x39, (4 << 3) | 3, 0xFF, 0x01, 0x23, 0x45]);
        // 瞬时降水量 0x20：2字节 12.3mm
        body.extend_from_slice(&[0x20, (2 << 3) | 1, 0x01, 0x23]);
        // 累计降水量 0x26：2字节 缺测 0xAA 0xAA
        body.extend_from_slice(&[0x26, (2 << 3) | 1, 0xAA, 0xAA]);
        // 瞬时流量 0x27：3字节 45.678 m³/s
        body.extend_from_slice(&[0x27, (3 << 3) | 3, 0x04, 0x56, 0x78]);
        // 电源电压 0x38：2字节 12.60 V
        body.extend_from_slice(&[0x38, (2 << 3) | 2, 0x12, 0x60]);

        let raw = build_uplink(0x32, &body);
        let frame = decode_frame(&raw, 1_766_190_600_000).expect("合法 SL651 帧应解码成功");
        assert_eq!(frame.center, 0x01);
        assert_eq!(frame.station_id, "0012345678");
        assert_eq!(frame.func, 0x32);
        assert_eq!(frame.direction, 0);
        assert!((frame.props["water_level"].unwrap() - (-12.345)).abs() < 1e-9);
        assert!((frame.props["rain_inst"].unwrap() - 12.3).abs() < 1e-9);
        assert_eq!(frame.props["rain_total"], None);
        assert!((frame.props["flow"].unwrap() - 45.678).abs() < 1e-9);
        assert!((frame.props["batt_v"].unwrap() - 12.60).abs() < 1e-9);

        let pkt = frame.to_telemetry_with("P02", "hydro");
        assert_eq!(pkt.protocol, ProtocolKind::Sl651);
        assert_eq!(pkt.device_code, "0012345678");
        assert_eq!(
            pkt.ts_ms,
            chrono::DateTime::parse_from_rfc3339("2026-12-20T08:30:00+08:00")
                .unwrap()
                .timestamp_millis()
        );
    }

    #[test]
    fn reject_bad_crc_and_truncated() {
        let mut raw = build_uplink(0x2F, &[]);
        // 破坏 CRC
        let last = raw.len() - 1;
        raw[last] ^= 0xFF;
        assert!(matches!(
            decode_frame(&raw, 0),
            Err(ProtocolError::CrcMismatch { .. })
        ));
        // 截断
        assert!(matches!(
            decode_frame(&raw[..10], 0),
            Err(ProtocolError::Truncated(_))
        ));
    }

    #[test]
    fn ack_round_trip() {
        let ack = build_ack(0x02, [0x01, 0x02, 0x03, 0x04, 0x05], [0xAB, 0xCD], 0x34);
        let decoded = decode_frame(&ack, 100).expect("SL651 ACK 应可自解码回环");
        assert_eq!(decoded.center, 0x02);
        assert_eq!(decoded.station_bcd, [0x01, 0x02, 0x03, 0x04, 0x05]);
        assert_eq!(decoded.password, [0xAB, 0xCD]);
        assert_eq!(decoded.func, 0x34);
        assert_eq!(decoded.direction, 0x08);
        assert_eq!(decoded.body_len, 0);
    }
}
