//! 物联网平台核心领域模型定义。

use std::collections::BTreeMap;
use std::fmt;

use serde::{Deserialize, Serialize};
use serde_json::Value;

/// 设备接入协议类型。
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum ProtocolKind {
    Mqtt,
    Http,
    Hj212,
    Sl651,
    ModbusTcp,
    ModbusRtu,
}

impl fmt::Display for ProtocolKind {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        let s = match self {
            Self::Mqtt => "mqtt",
            Self::Http => "http",
            Self::Hj212 => "hj212",
            Self::Sl651 => "sl651",
            Self::ModbusTcp => "modbus_tcp",
            Self::ModbusRtu => "modbus_rtu",
        };
        f.write_str(s)
    }
}

/// 采样质量位（与 Go 侧 `ext_iot_quality.go` 数值完全一致）。
#[repr(i8)]
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Default, Serialize, Deserialize)]
pub enum QualityCode {
    /// 正常。
    #[default]
    Ok = 0,
    /// 缺测。
    Missing = 1,
    /// 超量程。
    OutOfRange = 2,
    /// 恒值（连续 6 个相同模拟量）。
    Flatline = 3,
    /// 突变（相邻变化超过量程跨度的 30%）。
    Spike = 4,
    /// 维护。
    Maint = 5,
    /// 故障。
    Fault = 6,
}

impl QualityCode {
    /// 返回与数据库及 Go 后端一致的 `i8` 编码。
    pub fn as_i8(self) -> i8 {
        self as i8
    }

    /// 由 `i8` 编码还原质量位。
    pub fn from_i8(code: i8) -> Option<Self> {
        match code {
            0 => Some(Self::Ok),
            1 => Some(Self::Missing),
            2 => Some(Self::OutOfRange),
            3 => Some(Self::Flatline),
            4 => Some(Self::Spike),
            5 => Some(Self::Maint),
            6 => Some(Self::Fault),
            _ => None,
        }
    }
}

impl fmt::Display for QualityCode {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        let label = match self {
            Self::Ok => "正常",
            Self::Missing => "缺测",
            Self::OutOfRange => "超量程",
            Self::Flatline => "恒值",
            Self::Spike => "突变",
            Self::Maint => "维护",
            Self::Fault => "故障",
        };
        f.write_str(label)
    }
}

/// 遥测接入鉴权模式（默认强校验）。
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Default, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum AuthMode {
    /// 强校验：无签名或签名异常均拒绝。
    #[default]
    Enforce,
    /// 兼容模式：放行无 `auth` 的历史报文，但错误签名、过期或错归属仍拒绝。
    Compat,
}

impl AuthMode {
    /// 从环境变量文本解析鉴权模式。
    pub fn from_env_str(raw: &str) -> Self {
        if raw.trim().eq_ignore_ascii_case("compat") {
            Self::Compat
        } else {
            Self::Enforce
        }
    }
}

/// 标准化后的遥测报文。
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct TelemetryPacket {
    pub protocol: ProtocolKind,
    pub plant_code: String,
    pub product_key: String,
    pub device_code: String,
    /// 设备采样时间戳（Unix 毫秒）。
    pub ts_ms: i64,
    /// 网关接收时间戳（Unix 毫秒）。
    pub recv_ts_ms: i64,
    /// 可选报文序号。
    pub seq: Option<i64>,
    /// 属性值映射；`None` 表示缺测。
    pub props: BTreeMap<String, Option<f64>>,
    /// 整包维护标记。
    pub maint: bool,
    /// 整包故障标记。
    pub fault: bool,
    /// 是否补传报文。
    pub backfill: bool,
    /// 单点质量旗标（如 HJ 212 的 `M`/`F`/`D`）。
    pub point_flags: BTreeMap<String, QualityCode>,
}

/// 质量判定后的单点采样结果。
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct EvaluatedSample {
    pub device_code: String,
    pub prop_code: String,
    pub ts_ms: i64,
    pub value: Option<f64>,
    pub q: QualityCode,
    pub late: bool,
}

/// 属性质量判定规则。`hi <= lo` 时不判定超量程与突变。
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct PropRule {
    pub kind: String,
    pub lo: f64,
    pub hi: f64,
    pub sample_sec: u32,
}

/// 设备元数据（用于鉴权缓存与归属校验）。
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct DeviceMeta {
    pub plant_id: u64,
    pub plant_code: String,
    pub product_key: String,
    pub iot_code: String,
    /// 数据库中保存的域分离 verifier（HMAC-SHA256 hex，绝非原始设备密钥）。
    pub secret_hash: String,
    pub sample_sec: u32,
}

/// 设备影子快照。
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct DeviceShadow {
    pub device_code: String,
    pub reported: BTreeMap<String, Value>,
    pub desired: BTreeMap<String, Value>,
    pub reported_version: u64,
    pub desired_version: u64,
    pub updated_at_ms: i64,
    pub online: bool,
    pub protocol: Option<String>,
}

/// 下行控制指令请求。
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct CommandRequest {
    pub cmd_id: String,
    pub device_code: String,
    pub plant_code: String,
    pub product_key: String,
    pub method: String,
    pub params: BTreeMap<String, Value>,
    pub ts_ms: i64,
    pub expire_ms: Option<i64>,
}

/// 下行控制指令回执。
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct CommandAck {
    pub cmd_id: String,
    pub device_code: String,
    pub status: String,
    pub code: i32,
    pub message: String,
    pub data: BTreeMap<String, Value>,
    pub ts_ms: i64,
}

/// 协议适配器心跳报文。
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct AdapterHeartbeat {
    pub ts_ms: i64,
    pub adapter: String,
    pub protocol: String,
    pub plant_id: u64,
    pub point_count: u32,
    pub sample_sec: u32,
    pub status: String,
}
