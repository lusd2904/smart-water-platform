//! Modbus TCP / RTU 响应帧（FC03 / FC04）解析器。

use std::collections::BTreeMap;

use serde::{Deserialize, Serialize};
use sw_iot_core::model::{ProtocolKind, TelemetryPacket};

use crate::sl651::crc16_modbus;
use crate::ProtocolError;

/// Modbus 寄存器数据类型。
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum RegisterType {
    Int16,
    UInt16,
    Int32,
    UInt32,
    Float32,
}

impl RegisterType {
    /// 该类型占用的字节数。
    pub fn byte_len(self) -> usize {
        match self {
            Self::Int16 | Self::UInt16 => 2,
            Self::Int32 | Self::UInt32 | Self::Float32 => 4,
        }
    }
}

/// 多字节寄存器字节序。
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum ByteOrder {
    /// 大端（高字在前、高字节在前）。
    Abcd,
    /// 字交换大端（低字在前、字内高字节在前）。
    Cdab,
    /// 字节交换（高字在前、字内低字节在前）。
    Badc,
    /// 小端（低字在前、低字节在前）。
    Dcba,
}

/// 单个寄存器点位映射配置。
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct RegisterPoint {
    /// 相对本次读取起始寄存器的偏移量（单位：16 位寄存器个数）。
    pub offset: u16,
    /// 映射后的平台属性编码。
    pub code: String,
    pub reg_type: RegisterType,
    pub byte_order: ByteOrder,
    /// 缩放系数（工程值 = 原始值 * scale + bias）。
    pub scale: f64,
    /// 零点偏移。
    pub bias: f64,
}

fn reorder_4(raw: [u8; 4], order: ByteOrder) -> [u8; 4] {
    let [a, b, c, d] = raw;
    match order {
        ByteOrder::Abcd => [a, b, c, d],
        ByteOrder::Cdab => [c, d, a, b],
        ByteOrder::Badc => [b, a, d, c],
        ByteOrder::Dcba => [d, c, b, a],
    }
}

fn reorder_2(raw: [u8; 2], order: ByteOrder) -> [u8; 2] {
    let [a, b] = raw;
    match order {
        ByteOrder::Abcd | ByteOrder::Cdab => [a, b],
        ByteOrder::Badc | ByteOrder::Dcba => [b, a],
    }
}

fn decode_point_value(data: &[u8], pt: &RegisterPoint) -> Result<f64, ProtocolError> {
    let start = (pt.offset as usize) * 2;
    let len = pt.reg_type.byte_len();
    let end = start + len;
    if end > data.len() {
        return Err(ProtocolError::Truncated(format!(
            "Modbus 点位 {} 越界: 需要字节 {start}..{end}，实际长度 {}",
            pt.code,
            data.len()
        )));
    }
    let raw = match pt.reg_type {
        RegisterType::Int16 => {
            let b = reorder_2([data[start], data[start + 1]], pt.byte_order);
            i16::from_be_bytes(b) as f64
        }
        RegisterType::UInt16 => {
            let b = reorder_2([data[start], data[start + 1]], pt.byte_order);
            u16::from_be_bytes(b) as f64
        }
        RegisterType::Int32 => {
            let b = reorder_4(
                [data[start], data[start + 1], data[start + 2], data[start + 3]],
                pt.byte_order,
            );
            i32::from_be_bytes(b) as f64
        }
        RegisterType::UInt32 => {
            let b = reorder_4(
                [data[start], data[start + 1], data[start + 2], data[start + 3]],
                pt.byte_order,
            );
            u32::from_be_bytes(b) as f64
        }
        RegisterType::Float32 => {
            let b = reorder_4(
                [data[start], data[start + 1], data[start + 2], data[start + 3]],
                pt.byte_order,
            );
            f32::from_be_bytes(b) as f64
        }
    };
    Ok(raw * pt.scale + pt.bias)
}

fn build_packet(
    protocol: ProtocolKind,
    device_code: &str,
    payload: &[u8],
    points: &[RegisterPoint],
    recv_ts_ms: i64,
) -> Result<TelemetryPacket, ProtocolError> {
    let mut props = BTreeMap::new();
    for pt in points {
        let v = decode_point_value(payload, pt)?;
        props.insert(pt.code.clone(), Some(v));
    }
    Ok(TelemetryPacket {
        protocol,
        plant_code: String::new(),
        product_key: protocol.to_string(),
        device_code: device_code.to_string(),
        ts_ms: recv_ts_ms,
        recv_ts_ms,
        seq: None,
        props,
        maint: false,
        fault: false,
        backfill: false,
        point_flags: BTreeMap::new(),
    })
}

fn validate_fc(fc: u8, next_byte: u8) -> Result<(), ProtocolError> {
    if fc & 0x80 != 0 {
        return Err(ProtocolError::ModbusException {
            fc: fc & 0x7F,
            code: next_byte,
        });
    }
    if fc != 0x03 && fc != 0x04 {
        return Err(ProtocolError::Unsupported(format!(
            "Modbus 仅支持 FC03/FC04，实际 0x{fc:02X}"
        )));
    }
    Ok(())
}

/// 解码 Modbus TCP 响应帧（校验 7 字节 MBAP 头、`protocol_id == 0` 及长度一致）。
pub fn decode_tcp_response(
    frame: &[u8],
    device_code: &str,
    points: &[RegisterPoint],
    recv_ts_ms: i64,
) -> Result<TelemetryPacket, ProtocolError> {
    if frame.len() < 9 {
        return Err(ProtocolError::Truncated("Modbus TCP 响应不足 9 字节".to_string()));
    }
    let protocol_id = u16::from_be_bytes([frame[2], frame[3]]);
    if protocol_id != 0 {
        return Err(ProtocolError::InvalidFrame(format!(
            "Modbus TCP protocol_id 必须为 0，实际 0x{protocol_id:04X}"
        )));
    }
    let mbap_len = u16::from_be_bytes([frame[4], frame[5]]) as usize;
    if mbap_len < 3 {
        return Err(ProtocolError::InvalidFrame(format!(
            "Modbus TCP MBAP length 非法: {mbap_len}"
        )));
    }
    let expected_total = 6 + mbap_len;
    if frame.len() != expected_total {
        return Err(ProtocolError::LengthMismatch {
            declared: expected_total,
            actual: frame.len(),
        });
    }
    let fc = frame[7];
    let byte_count_or_exc = frame[8];
    validate_fc(fc, byte_count_or_exc)?;
    let byte_count = byte_count_or_exc as usize;
    if byte_count != mbap_len - 3 || !byte_count.is_multiple_of(2) {
        return Err(ProtocolError::LengthMismatch {
            declared: mbap_len - 3,
            actual: byte_count,
        });
    }
    let payload = &frame[9..9 + byte_count];
    build_packet(ProtocolKind::ModbusTcp, device_code, payload, points, recv_ts_ms)
}

/// 解码 Modbus RTU 响应帧（校验 CRC16-MODBUS，低字节在前）。
pub fn decode_rtu_response(
    frame: &[u8],
    device_code: &str,
    points: &[RegisterPoint],
    recv_ts_ms: i64,
) -> Result<TelemetryPacket, ProtocolError> {
    if frame.len() < 5 {
        return Err(ProtocolError::Truncated("Modbus RTU 响应不足 5 字节".to_string()));
    }
    let body = &frame[..frame.len() - 2];
    let expected_crc = crc16_modbus(body);
    let actual_crc = u16::from_le_bytes([frame[frame.len() - 2], frame[frame.len() - 1]]);
    if expected_crc != actual_crc {
        return Err(ProtocolError::CrcMismatch {
            expected: expected_crc,
            actual: actual_crc,
        });
    }
    let fc = frame[1];
    let byte_count_or_exc = frame[2];
    validate_fc(fc, byte_count_or_exc)?;
    let byte_count = byte_count_or_exc as usize;
    let expected_total = 3 + byte_count + 2;
    if frame.len() != expected_total || !byte_count.is_multiple_of(2) {
        return Err(ProtocolError::LengthMismatch {
            declared: expected_total,
            actual: frame.len(),
        });
    }
    let payload = &frame[3..3 + byte_count];
    build_packet(ProtocolKind::ModbusRtu, device_code, payload, points, recv_ts_ms)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn make_tcp_frame(fc: u8, payload: &[u8]) -> Vec<u8> {
        let mbap_len = (3 + payload.len()) as u16;
        let mut frame = Vec::with_capacity(9 + payload.len());
        frame.extend_from_slice(&[0x00, 0x01, 0x00, 0x00]); // tx_id=1, protocol_id=0
        frame.extend_from_slice(&mbap_len.to_be_bytes());
        frame.push(0x01); // unit_id
        frame.push(fc);
        frame.push(payload.len() as u8);
        frame.extend_from_slice(payload);
        frame
    }

    fn make_rtu_frame(fc: u8, payload: &[u8]) -> Vec<u8> {
        let mut frame = Vec::with_capacity(5 + payload.len());
        frame.push(0x01); // slave_addr
        frame.push(fc);
        frame.push(payload.len() as u8);
        frame.extend_from_slice(payload);
        let crc = crc16_modbus(&frame);
        frame.extend_from_slice(&crc.to_le_bytes()); // RTU CRC 低字节在前
        frame
    }

    #[test]
    fn decode_four_byte_orders_float32_and_scale_bias() {
        let target: f32 = 12.5;
        let [a, b, c, d] = target.to_be_bytes();

        for (order, bytes) in [
            (ByteOrder::Abcd, [a, b, c, d]),
            (ByteOrder::Cdab, [c, d, a, b]),
            (ByteOrder::Badc, [b, a, d, c]),
            (ByteOrder::Dcba, [d, c, b, a]),
        ] {
            let pts = [RegisterPoint {
                offset: 0,
                code: "flow".to_string(),
                reg_type: RegisterType::Float32,
                byte_order: order,
                scale: 2.0,
                bias: 1.0,
            }];
            let tcp = make_tcp_frame(0x03, &bytes);
            let pkt = decode_tcp_response(&tcp, "PLC-1", &pts, 1000).unwrap();
            assert_eq!(pkt.protocol, ProtocolKind::ModbusTcp);
            assert!((pkt.props["flow"].unwrap() - 26.0).abs() < 1e-6);

            let rtu = make_rtu_frame(0x04, &bytes);
            let pkt = decode_rtu_response(&rtu, "PLC-1", &pts, 1000).unwrap();
            assert_eq!(pkt.protocol, ProtocolKind::ModbusRtu);
            assert!((pkt.props["flow"].unwrap() - 26.0).abs() < 1e-6);
        }
    }

    #[test]
    fn decode_int16_uint16_int32_uint32() {
        let mut payload = Vec::new();
        payload.extend_from_slice(&(-123i16).to_be_bytes());
        payload.extend_from_slice(&50000u16.to_be_bytes());
        payload.extend_from_slice(&(-100000i32).to_be_bytes());
        payload.extend_from_slice(&3_000_000_000u32.to_be_bytes());

        let pts = [
            RegisterPoint {
                offset: 0,
                code: "i16v".to_string(),
                reg_type: RegisterType::Int16,
                byte_order: ByteOrder::Abcd,
                scale: 0.1,
                bias: 0.0,
            },
            RegisterPoint {
                offset: 1,
                code: "u16v".to_string(),
                reg_type: RegisterType::UInt16,
                byte_order: ByteOrder::Abcd,
                scale: 1.0,
                bias: 0.0,
            },
            RegisterPoint {
                offset: 2,
                code: "i32v".to_string(),
                reg_type: RegisterType::Int32,
                byte_order: ByteOrder::Abcd,
                scale: 1.0,
                bias: 0.0,
            },
            RegisterPoint {
                offset: 4,
                code: "u32v".to_string(),
                reg_type: RegisterType::UInt32,
                byte_order: ByteOrder::Abcd,
                scale: 1.0,
                bias: 0.0,
            },
        ];
        let pkt = decode_tcp_response(&make_tcp_frame(0x03, &payload), "PLC-2", &pts, 2000).unwrap();
        assert!((pkt.props["i16v"].unwrap() - (-12.3)).abs() < 1e-9);
        assert_eq!(pkt.props["u16v"], Some(50000.0));
        assert_eq!(pkt.props["i32v"], Some(-100000.0));
        assert_eq!(pkt.props["u32v"], Some(3_000_000_000.0));
    }

    #[test]
    fn reject_bad_protocol_id_crc_and_truncated() {
        let mut tcp = make_tcp_frame(0x03, &[0x00, 0x0A]);
        tcp[3] = 0x01; // 非法 protocol_id
        assert!(matches!(
            decode_tcp_response(&tcp, "D1", &[], 0),
            Err(ProtocolError::InvalidFrame(_))
        ));

        // 截断
        assert!(matches!(
            decode_tcp_response(&tcp[..5], "D1", &[], 0),
            Err(ProtocolError::Truncated(_))
        ));

        // RTU CRC 破坏
        let mut rtu = make_rtu_frame(0x03, &[0x00, 0x0A]);
        let last = rtu.len() - 1;
        rtu[last] ^= 0x01;
        assert!(matches!(
            decode_rtu_response(&rtu, "D1", &[], 0),
            Err(ProtocolError::CrcMismatch { .. })
        ));

        // RTU 异常响应
        let mut exc = vec![0x01, 0x83, 0x02];
        let crc = crc16_modbus(&exc);
        exc.extend_from_slice(&crc.to_le_bytes());
        assert!(matches!(
            decode_rtu_response(&exc, "D1", &[], 0),
            Err(ProtocolError::ModbusException { fc: 0x03, code: 0x02 })
        ));
    }
}
