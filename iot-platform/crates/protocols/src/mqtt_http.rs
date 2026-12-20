//! MQTT 与 HTTP JSON 遥测及适配器心跳解析器（与 Go 侧 `ext_iot_quality.go` 格式对齐）。

use std::collections::BTreeMap;

use chrono::DateTime;
use serde::{Deserialize, Serialize};
use serde_json::Value;
use sw_iot_core::auth::parse_telemetry_topic as core_parse_telemetry_topic;
use sw_iot_core::model::{AdapterHeartbeat, ProtocolKind, QualityCode, TelemetryPacket};

use crate::ProtocolError;

/// 解析标准遥测主题 `sw/v1/{plant}/{product}/{code}/telemetry`。
pub fn parse_telemetry_topic(topic: &str) -> Option<(String, String, String)> {
    core_parse_telemetry_topic(topic)
}

/// 解析适配器心跳主题 `sw/v1/GROUP/adapter/{name}/heartbeat`。
pub fn parse_adapter_topic(topic: &str) -> Option<String> {
    let parts: Vec<&str> = topic.split('/').collect();
    if parts.len() != 6
        || parts[0] != "sw"
        || parts[1] != "v1"
        || parts[2] != "GROUP"
        || parts[3] != "adapter"
        || parts[5] != "heartbeat"
    {
        return None;
    }
    let name = parts[4].trim();
    if name.is_empty() || name.contains('+') || name.contains('#') {
        return None;
    }
    Some(name.to_string())
}

/// 解析 JSON 时间戳（支持 RFC3339 字符串或正整数毫秒）。
pub fn parse_ts_ms(raw: &Value) -> Result<i64, ProtocolError> {
    let ms = match raw {
        Value::String(s) => DateTime::parse_from_rfc3339(s.trim())
            .map_err(|_| ProtocolError::InvalidField(format!("ts 不是合法 RFC3339: {s}")))?
            .timestamp_millis(),
        Value::Number(n) => n
            .as_i64()
            .ok_or_else(|| ProtocolError::InvalidField(format!("ts 整数格式非法: {n}")))?,
        _ => return Err(ProtocolError::InvalidField("缺少或非法 ts".to_string())),
    };
    if ms <= 0 {
        return Err(ProtocolError::InvalidField("ts 必须大于 0".to_string()));
    }
    Ok(ms)
}

/// 整包标记 JSON。
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
pub struct TelemetryFlagsJson {
    #[serde(default)]
    pub maint: bool,
    #[serde(default)]
    pub fault: bool,
}

/// 单点遥测 JSON。
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct TelemetryPointJson {
    pub code: String,
    pub value: Option<f64>,
    #[serde(default)]
    pub flag: String,
}

/// HTTP 批量遥测上报条目。
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct HttpIngestItem {
    #[serde(default)]
    pub topic: Option<String>,
    #[serde(default, alias = "plantCode")]
    pub plant_code: Option<String>,
    #[serde(default, alias = "productKey")]
    pub product_key: Option<String>,
    #[serde(default, alias = "deviceCode", alias = "iotCode")]
    pub device_code: Option<String>,
    pub ts: Value,
    #[serde(default)]
    pub seq: Option<i64>,
    #[serde(default)]
    pub backfill: bool,
    #[serde(default)]
    pub flags: Option<TelemetryFlagsJson>,
    #[serde(default)]
    pub props: Option<BTreeMap<String, Option<f64>>>,
    #[serde(default)]
    pub points: Option<Vec<TelemetryPointJson>>,
}

impl HttpIngestItem {
    /// 转换为统一遥测报文（协议标记为 `ProtocolKind::Http`）。
    pub fn to_telemetry(&self, recv_ts_ms: i64) -> Result<TelemetryPacket, ProtocolError> {
        let ts_ms = parse_ts_ms(&self.ts)?;
        let (plant_code, product_key, device_code) = if let Some(topic) = self.topic.as_deref() {
            parse_telemetry_topic(topic)
                .ok_or_else(|| ProtocolError::InvalidTopic(topic.to_string()))?
        } else {
            (
                self.plant_code.clone().unwrap_or_default(),
                self.product_key.clone().unwrap_or_default(),
                self.device_code
                    .clone()
                    .ok_or_else(|| ProtocolError::InvalidField("缺少 device_code".to_string()))?,
            )
        };
        let (props, point_flags) = merge_props_and_points(
            self.props.clone().unwrap_or_default(),
            self.points.as_deref().unwrap_or(&[]),
        );
        let (maint, fault) = self
            .flags
            .as_ref()
            .map(|f| (f.maint, f.fault))
            .unwrap_or((false, false));
        Ok(TelemetryPacket {
            protocol: ProtocolKind::Http,
            plant_code,
            product_key,
            device_code,
            ts_ms,
            recv_ts_ms,
            seq: self.seq,
            props,
            maint,
            fault,
            backfill: self.backfill,
            point_flags,
        })
    }
}

/// HTTP JSON 批量遥测上报载体。
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct HttpIngestBatch {
    #[serde(default)]
    pub source: Option<String>,
    pub items: Vec<HttpIngestItem>,
}

fn merge_props_and_points(
    mut props: BTreeMap<String, Option<f64>>,
    points: &[TelemetryPointJson],
) -> (BTreeMap<String, Option<f64>>, BTreeMap<String, QualityCode>) {
    let mut point_flags = BTreeMap::new();
    for p in points {
        if p.code.is_empty() {
            continue;
        }
        props.insert(p.code.clone(), p.value);
        match p.flag.trim().to_ascii_uppercase().as_str() {
            "M" => {
                point_flags.insert(p.code.clone(), QualityCode::Maint);
            }
            "F" | "D" | "B" | "T" | "S" => {
                point_flags.insert(p.code.clone(), QualityCode::Fault);
            }
            _ => {}
        }
    }
    (props, point_flags)
}

/// 解析 MQTT 标准遥测主题与 JSON 载荷。
pub fn parse_telemetry_json(
    topic: &str,
    payload: &[u8],
    recv_ts_ms: i64,
) -> Result<TelemetryPacket, ProtocolError> {
    let (plant_code, product_key, device_code) = parse_telemetry_topic(topic)
        .ok_or_else(|| ProtocolError::InvalidTopic(topic.to_string()))?;

    #[derive(Deserialize)]
    struct RawTelemetry {
        ts: Value,
        #[serde(default)]
        seq: Option<i64>,
        #[serde(default)]
        props: Option<BTreeMap<String, Option<f64>>>,
        #[serde(default)]
        points: Option<Vec<TelemetryPointJson>>,
        #[serde(default)]
        flags: Option<TelemetryFlagsJson>,
        #[serde(default)]
        backfill: bool,
    }

    let body: RawTelemetry = serde_json::from_slice(payload)
        .map_err(|e| ProtocolError::Json(e.to_string()))?;
    let ts_ms = parse_ts_ms(&body.ts)?;
    let (props, point_flags) = merge_props_and_points(
        body.props.unwrap_or_default(),
        body.points.as_deref().unwrap_or(&[]),
    );
    let (maint, fault) = body
        .flags
        .map(|f| (f.maint, f.fault))
        .unwrap_or((false, false));

    Ok(TelemetryPacket {
        protocol: ProtocolKind::Mqtt,
        plant_code,
        product_key,
        device_code,
        ts_ms,
        recv_ts_ms,
        seq: body.seq,
        props,
        maint,
        fault,
        backfill: body.backfill,
        point_flags,
    })
}

/// 解析适配器心跳 JSON（`ts` 必须有效；`adapter` 缺省时回退主题中的适配器名）。
pub fn parse_adapter_heartbeat(
    payload: &[u8],
    topic_name: &str,
) -> Result<AdapterHeartbeat, ProtocolError> {
    #[derive(Deserialize)]
    struct RawHeartbeat {
        ts: Value,
        #[serde(default)]
        adapter: String,
        #[serde(default)]
        protocol: String,
        #[serde(default)]
        plant_id: u64,
        #[serde(default)]
        point_count: u32,
        #[serde(default)]
        sample_sec: u32,
        #[serde(default)]
        status: String,
    }

    let body: RawHeartbeat = serde_json::from_slice(payload)
        .map_err(|e| ProtocolError::Json(e.to_string()))?;
    let ts_ms = parse_ts_ms(&body.ts)?;
    let adapter = if !body.adapter.trim().is_empty() {
        body.adapter.trim().to_string()
    } else {
        topic_name.trim().to_string()
    };
    if adapter.is_empty() {
        return Err(ProtocolError::InvalidField("缺少 adapter".to_string()));
    }
    let st = body.status.trim().to_ascii_lowercase();
    let status = match st.as_str() {
        "online" | "offline" | "idle" => st,
        _ => "online".to_string(),
    };

    Ok(AdapterHeartbeat {
        ts_ms,
        adapter,
        protocol: body.protocol.trim().to_ascii_lowercase(),
        plant_id: body.plant_id,
        point_count: body.point_count,
        sample_sec: body.sample_sec,
        status,
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parse_topics() {
        assert_eq!(
            parse_telemetry_topic("sw/v1/P01/pump/DEV-01/telemetry"),
            Some(("P01".into(), "pump".into(), "DEV-01".into()))
        );
        assert!(parse_telemetry_topic("sw/v1/P01/pump/+/telemetry").is_none());

        assert_eq!(
            parse_adapter_topic("sw/v1/GROUP/adapter/hj212-gw-01/heartbeat"),
            Some("hj212-gw-01".into())
        );
        assert!(parse_adapter_topic("sw/v1/P01/adapter/hj212-gw-01/heartbeat").is_none());
        assert!(parse_adapter_topic("sw/v1/GROUP/adapter/+/heartbeat").is_none());
    }

    #[test]
    fn parse_mqtt_telemetry_points_and_flags() {
        let topic = "sw/v1/P01/wq/DEV-WQ-01/telemetry";
        let payload = br#"{
            "ts": "2026-12-20T08:00:00+08:00",
            "seq": 42,
            "backfill": true,
            "points": [
                {"code": "level", "value": 2.31, "flag": "M"},
                {"code": "ph", "value": null, "flag": "F"},
                {"code": "flow", "value": 12.5}
            ],
            "flags": {"maint": false, "fault": false}
        }"#;
        let pkt = parse_telemetry_json(topic, payload, 1_766_188_800_000).unwrap();
        assert_eq!(pkt.protocol, ProtocolKind::Mqtt);
        assert_eq!(pkt.seq, Some(42));
        assert!(pkt.backfill);
        assert_eq!(pkt.props.get("level"), Some(&Some(2.31)));
        assert_eq!(pkt.props.get("ph"), Some(&None));
        assert_eq!(pkt.props.get("flow"), Some(&Some(12.5)));
        assert_eq!(pkt.point_flags.get("level"), Some(&QualityCode::Maint));
        assert_eq!(pkt.point_flags.get("ph"), Some(&QualityCode::Fault));
    }

    #[test]
    fn parse_heartbeat_and_http_batch() {
        let hb_raw = br#"{"ts":1766188800000,"protocol":"HJ212","plant_id":1,"point_count":12,"sample_sec":60,"status":"UNKNOWN"}"#;
        let hb = parse_adapter_heartbeat(hb_raw, "gw-east").unwrap();
        assert_eq!(hb.adapter, "gw-east");
        assert_eq!(hb.protocol, "hj212");
        assert_eq!(hb.status, "online");
        assert_eq!(hb.point_count, 12);

        let batch_raw = br#"{
            "source": "edge-http",
            "items": [
                {"plantCode":"P01","productKey":"pump","deviceCode":"D1","ts":1766188800000,"props":{"flow":3.5}}
            ]
        }"#;
        let batch: HttpIngestBatch = serde_json::from_slice(batch_raw).unwrap();
        assert_eq!(batch.items.len(), 1);
        let pkt = batch.items[0].to_telemetry(1_766_188_801_000).unwrap();
        assert_eq!(pkt.protocol, ProtocolKind::Http);
        assert_eq!(pkt.device_code, "D1");
        assert_eq!(pkt.props.get("flow"), Some(&Some(3.5)));
    }
}
