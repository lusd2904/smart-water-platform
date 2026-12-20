//! 服务端全局共享状态、协议指标与命令记录表。

use std::collections::{BTreeMap, HashMap};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::Arc;

use dashmap::DashMap;
use rumqttc::AsyncClient;
use serde::{Deserialize, Serialize};
use serde_json::{json, Value};
use sw_iot_core::{
    DeviceAuthCache, DeviceShadow, EvaluatedSample, PropRule, ProtocolKind, QualityEvaluator,
    TelemetryPacket,
};
use sw_iot_storage::{BatchItem, HotStore, IngestPipeline, MySqlSink};
use tokio::sync::RwLock;
use tracing::warn;

use crate::config::Config;

/// 全部支持的接入协议枚举顺序（用于状态与 Prometheus 指标输出）。
pub const ALL_PROTOCOLS: [ProtocolKind; 6] = [
    ProtocolKind::Mqtt,
    ProtocolKind::Http,
    ProtocolKind::Hj212,
    ProtocolKind::Sl651,
    ProtocolKind::ModbusTcp,
    ProtocolKind::ModbusRtu,
];

/// 单协议接入与拒绝原子计数。
#[derive(Debug, Default)]
pub struct SingleProtocolCounters {
    ingest: AtomicU64,
    rejected: AtomicU64,
}

impl SingleProtocolCounters {
    pub fn snapshot(&self) -> ProtocolCounterSnapshot {
        ProtocolCounterSnapshot {
            ingest: self.ingest.load(Ordering::Relaxed),
            rejected: self.rejected.load(Ordering::Relaxed),
        }
    }
}

/// 协议计数快照。
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
pub struct ProtocolCounterSnapshot {
    pub ingest: u64,
    pub rejected: u64,
}

/// 按协议分类的原子统计表。
#[derive(Debug, Default)]
pub struct ProtocolMetrics {
    mqtt: SingleProtocolCounters,
    http: SingleProtocolCounters,
    hj212: SingleProtocolCounters,
    sl651: SingleProtocolCounters,
    modbus_tcp: SingleProtocolCounters,
    modbus_rtu: SingleProtocolCounters,
}

impl ProtocolMetrics {
    fn slot(&self, protocol: ProtocolKind) -> &SingleProtocolCounters {
        match protocol {
            ProtocolKind::Mqtt => &self.mqtt,
            ProtocolKind::Http => &self.http,
            ProtocolKind::Hj212 => &self.hj212,
            ProtocolKind::Sl651 => &self.sl651,
            ProtocolKind::ModbusTcp => &self.modbus_tcp,
            ProtocolKind::ModbusRtu => &self.modbus_rtu,
        }
    }

    /// 累计指定协议成功接入报文数。
    pub fn record_ingest(&self, protocol: ProtocolKind) {
        self.slot(protocol).ingest.fetch_add(1, Ordering::Relaxed);
    }

    /// 累计指定协议拒绝/失败报文数。
    pub fn record_rejected(&self, protocol: ProtocolKind) {
        self.slot(protocol).rejected.fetch_add(1, Ordering::Relaxed);
    }

    /// 获取指定协议的当前计数。
    pub fn get(&self, protocol: ProtocolKind) -> ProtocolCounterSnapshot {
        self.slot(protocol).snapshot()
    }

    /// 返回全部协议的计数快照映射。
    pub fn snapshot_map(&self) -> BTreeMap<String, ProtocolCounterSnapshot> {
        let mut map = BTreeMap::new();
        for p in ALL_PROTOCOLS {
            map.insert(p.to_string(), self.get(p));
        }
        map
    }
}

/// 已受理的下行控制命令记录。
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct CommandRecord {
    pub command_id: String,
    pub order_id: Option<String>,
    pub source: Option<String>,
    pub plant_id: Option<u64>,
    pub plant_code: Option<String>,
    pub target_type: Option<String>,
    pub target_id: Option<u64>,
    pub target_name: Option<String>,
    pub product_key: Option<String>,
    pub device_code: Option<String>,
    pub point_code: Option<String>,
    pub action: Option<String>,
    pub parameters: BTreeMap<String, Value>,
    pub issued_by: Option<String>,
    pub issued_at: Option<String>,
    pub timeout_seconds: Option<u64>,
    pub status: String,
    pub channel: String,
    pub accepted_at_ms: i64,
}

/// 服务端共享上下文状态。
pub struct AppState {
    pub config: Config,
    pub hot_store: Arc<dyn HotStore>,
    pub quality: Arc<QualityEvaluator>,
    pub auth_cache: Arc<DeviceAuthCache>,
    pub pipeline: Arc<IngestPipeline>,
    pub mysql_sink: Option<Arc<MySqlSink>>,
    pub mqtt_client: Arc<RwLock<Option<AsyncClient>>>,
    pub mqtt_connected: Arc<AtomicBool>,
    pub protocol_metrics: ProtocolMetrics,
    /// 额外鉴权拒绝计数（如 HTTP 无签名或重放被热存储拒绝，未经过 `auth_cache` 内部计数）。
    pub extra_auth_rejected: AtomicU64,
    /// Compat 模式下未注册设备放行时抵消 `auth_cache` 的 `DeviceUnknown` 内部拒绝计数。
    pub compat_unknown_accepted: AtomicU64,
    pub commands: DashMap<String, CommandRecord>,
    pub prop_rules: Arc<RwLock<HashMap<String, PropRule>>>,
}

impl AppState {
    /// 构造共享状态实例。
    pub fn new(
        config: Config,
        hot_store: Arc<dyn HotStore>,
        pipeline: Arc<IngestPipeline>,
        mysql_sink: Option<Arc<MySqlSink>>,
    ) -> Arc<Self> {
        Arc::new(Self {
            config,
            hot_store,
            quality: Arc::new(QualityEvaluator::new()),
            auth_cache: Arc::new(DeviceAuthCache::new()),
            pipeline,
            mysql_sink,
            mqtt_client: Arc::new(RwLock::new(None)),
            mqtt_connected: Arc::new(AtomicBool::new(false)),
            protocol_metrics: ProtocolMetrics::default(),
            extra_auth_rejected: AtomicU64::new(0),
            compat_unknown_accepted: AtomicU64::new(0),
            commands: DashMap::new(),
            prop_rules: Arc::new(RwLock::new(HashMap::new())),
        })
    }

    /// 累计额外鉴权拒绝次数。
    pub fn record_extra_auth_rejected(&self) {
        self.extra_auth_rejected.fetch_add(1, Ordering::Relaxed);
    }

    /// 抵消 Compat 模式下未注册设备放行产生的 `DeviceUnknown` 计数。
    pub fn record_compat_unknown_accepted(&self) {
        self.compat_unknown_accepted.fetch_add(1, Ordering::Relaxed);
    }

    /// 返回总鉴权拒绝次数（包含 `auth_cache` 与外部拒绝，排除 Compat 未注册放行）。
    pub fn total_auth_rejected(&self) -> u64 {
        self.auth_cache
            .rejected_count()
            .saturating_add(self.extra_auth_rejected.load(Ordering::Relaxed))
            .saturating_sub(self.compat_unknown_accepted.load(Ordering::Relaxed))
    }

    /// 统一处理已解析的标准化遥测报文：质量判定 → 更新热影子 → 刷新心跳 → 写 Stream → 入批处理管道。
    pub async fn ingest_packet(
        &self,
        packet: TelemetryPacket,
    ) -> Result<(DeviceShadow, Vec<EvaluatedSample>), String> {
        let rules = self.prop_rules.read().await;
        let samples = self.quality.evaluate_packet(&packet, &rules);
        drop(rules);

        let mut reported = BTreeMap::new();
        for (k, v) in &packet.props {
            let val = match v {
                Some(n) => json!(n),
                None => Value::Null,
            };
            reported.insert(k.clone(), val);
        }

        let shadow = self
            .hot_store
            .upsert_shadow(
                &packet.device_code,
                &reported,
                packet.protocol,
                packet.ts_ms,
                true,
            )
            .await
            .map_err(|e| format!("写入设备影子失败: {e}"))?;

        if let Err(e) = self.hot_store.touch_heartbeat(&packet.device_code, 60).await {
            warn!("刷新设备心跳失败({}): {e}", packet.device_code);
        }
        if let Err(e) = self.hot_store.append_stream(&packet).await {
            warn!("追加遥测 Stream 失败({}): {e}", packet.device_code);
        }

        let protocol = packet.protocol;
        let item = BatchItem {
            packet,
            shadow: shadow.clone(),
            samples: samples.clone(),
        };
        if let Err(e) = self.pipeline.submit(item) {
            warn!("投递异步批处理管道失败: {e}");
        }

        self.protocol_metrics.record_ingest(protocol);
        Ok((shadow, samples))
    }
}
