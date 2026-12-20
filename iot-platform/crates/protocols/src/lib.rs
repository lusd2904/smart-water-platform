//! 智慧水务物联网平台多协议网关解析器（HJ 212-2017 / SL 651-2014 / Modbus / MQTT & HTTP）。

pub mod hj212;
pub mod modbus;
pub mod mqtt_http;
pub mod sl651;

use thiserror::Error;

/// 协议解码与校验统一错误类型。
#[derive(Debug, Clone, PartialEq, Eq, Error)]
pub enum ProtocolError {
    #[error("报文长度不足或已截断: {0}")]
    Truncated(String),
    #[error("帧头/帧尾格式非法: {0}")]
    InvalidFrame(String),
    #[error("报文长度字段与实际不符: 声明 {declared}，实际 {actual}")]
    LengthMismatch { declared: usize, actual: usize },
    #[error("CRC 校验失败: 期望 {expected:04X}，实际 {actual:04X}")]
    CrcMismatch { expected: u16, actual: u16 },
    #[error("字段格式非法: {0}")]
    InvalidField(String),
    #[error("不支持的功能码或寄存器类型: {0}")]
    Unsupported(String),
    #[error("Modbus 异常响应: 功能码 0x{fc:02X}，异常码 0x{code:02X}")]
    ModbusException { fc: u8, code: u8 },
    #[error("JSON 解析失败: {0}")]
    Json(String),
    #[error("主题格式非法: {0}")]
    InvalidTopic(String),
}
