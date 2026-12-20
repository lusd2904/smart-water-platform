//! 设备热存储抽象（`HotStore`）及内存/Redis 实现。

use std::collections::BTreeMap;
use std::sync::atomic::{AtomicU64, Ordering};
use std::time::{Duration, Instant};

use async_trait::async_trait;
use chrono::Utc;
use dashmap::{DashMap, DashSet};
use redis::aio::ConnectionManager;
use redis::AsyncCommands;
use serde::Serialize;
use serde_json::Value;
use sw_iot_core::{DeviceShadow, ProtocolKind, TelemetryPacket};
use tokio::sync::Mutex;

use crate::error::StorageError;

/// 设备影子在 Redis 中的默认 TTL（24 小时）。
pub const SHADOW_TTL_SECS: u64 = 24 * 60 * 60;
/// 遥测 Redis Stream 键名。
pub const TELEMETRY_STREAM_KEY: &str = "iot:telemetry:stream";
/// 遥测 Redis Stream 近似最大长度。
pub const TELEMETRY_STREAM_MAXLEN: usize = 100_000;

/// 热存储运行统计快照。
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct HotStoreStats {
    pub shadow_count: u64,
    pub online_count: u64,
    pub stream_total: u64,
    pub replay_rejected: u64,
    pub mode: &'static str,
}

/// 统一的异步热存储接口。
#[async_trait]
pub trait HotStore: Send + Sync {
    /// 存储后端模式标识（`"redis"` 或 `"memory"`）。
    fn mode(&self) -> &'static str;

    /// 健康探测。
    async fn ping(&self) -> Result<(), StorageError>;

    /// 更新设备影子 reported 字段并合并已有 desired，递增 `reported_version`。
    async fn upsert_shadow(
        &self,
        device_code: &str,
        reported: &BTreeMap<String, Value>,
        protocol: ProtocolKind,
        ts_ms: i64,
        online: bool,
    ) -> Result<DeviceShadow, StorageError>;

    /// 获取设备影子快照。
    async fn get_shadow(&self, device_code: &str) -> Result<Option<DeviceShadow>, StorageError>;

    /// 合并更新设备影子 desired 字段，递增 `desired_version`。
    async fn update_desired(
        &self,
        device_code: &str,
        desired: &BTreeMap<String, Value>,
    ) -> Result<DeviceShadow, StorageError>;

    /// 刷新设备在线心跳 TTL（`max(sample_sec * 3, 60)` 秒）。
    async fn touch_heartbeat(&self, device_code: &str, sample_sec: u32) -> Result<(), StorageError>;

    /// 原子抢占 nonce；首次有效返回 `true`，重放返回 `false` 并累计 `replay_rejected`。
    async fn claim_nonce(
        &self,
        device_code: &str,
        nonce: &str,
        ttl_secs: u64,
    ) -> Result<bool, StorageError>;

    /// 追加标准化遥测报文至热流。
    async fn append_stream(&self, packet: &TelemetryPacket) -> Result<(), StorageError>;

    /// 返回当前统计快照。
    fn stats(&self) -> HotStoreStats;
}

/// 计算设备在线心跳过期时间（秒）：`max(sample_sec * 3, 60)`。
pub fn heartbeat_ttl_secs(sample_sec: u32) -> u64 {
    (sample_sec as u64).saturating_mul(3).max(60)
}

fn shadow_key(code: &str) -> String {
    format!("iot:shadow:{code}")
}

fn online_key(code: &str) -> String {
    format!("iot:online:{code}")
}

fn nonce_key(code: &str, nonce: &str) -> String {
    format!("iot:nonce:{code}:{nonce}")
}

fn merge_shadow_reported(
    existing: Option<DeviceShadow>,
    device_code: &str,
    reported: &BTreeMap<String, Value>,
    protocol: ProtocolKind,
    ts_ms: i64,
    online: bool,
) -> DeviceShadow {
    match existing {
        Some(mut shadow) => {
            for (k, v) in reported {
                shadow.reported.insert(k.clone(), v.clone());
            }
            shadow.reported_version = shadow.reported_version.saturating_add(1);
            shadow.updated_at_ms = shadow.updated_at_ms.max(ts_ms);
            shadow.online = online;
            shadow.protocol = Some(protocol.to_string());
            shadow
        }
        None => DeviceShadow {
            device_code: device_code.to_string(),
            reported: reported.clone(),
            desired: BTreeMap::new(),
            reported_version: 1,
            desired_version: 0,
            updated_at_ms: ts_ms,
            online,
            protocol: Some(protocol.to_string()),
        },
    }
}

fn merge_shadow_desired(
    existing: Option<DeviceShadow>,
    device_code: &str,
    desired: &BTreeMap<String, Value>,
    now_ms: i64,
) -> DeviceShadow {
    match existing {
        Some(mut shadow) => {
            for (k, v) in desired {
                shadow.desired.insert(k.clone(), v.clone());
            }
            shadow.desired_version = shadow.desired_version.saturating_add(1);
            shadow.updated_at_ms = shadow.updated_at_ms.max(now_ms);
            shadow
        }
        None => DeviceShadow {
            device_code: device_code.to_string(),
            reported: BTreeMap::new(),
            desired: desired.clone(),
            reported_version: 0,
            desired_version: 1,
            updated_at_ms: now_ms,
            online: false,
            protocol: None,
        },
    }
}

/// 内存热存储实现（适用于单测与未配置 Redis 时的降级模式）。
#[derive(Debug, Default)]
pub struct MemoryHotStore {
    shadows: DashMap<String, DeviceShadow>,
    online: DashMap<String, Instant>,
    nonces: DashMap<(String, String), Instant>,
    stream_total: AtomicU64,
    replay_rejected: AtomicU64,
}

impl MemoryHotStore {
    /// 创建空内存热存储。
    pub fn new() -> Self {
        Self::default()
    }

    /// 检查设备在内存心跳表中是否处于有效在线期内（供测试与诊断使用）。
    pub fn is_online(&self, device_code: &str) -> bool {
        let now = Instant::now();
        match self.online.get(device_code) {
            Some(exp) if *exp > now => true,
            Some(_) => {
                self.online.remove(device_code);
                false
            }
            None => false,
        }
    }

    /// 返回指定设备剩余心跳 TTL（供测试验证）。
    pub fn online_remaining_ttl(&self, device_code: &str) -> Option<Duration> {
        let now = Instant::now();
        self.online
            .get(device_code)
            .and_then(|exp| exp.checked_duration_since(now))
    }
}

#[async_trait]
impl HotStore for MemoryHotStore {
    fn mode(&self) -> &'static str {
        "memory"
    }

    async fn ping(&self) -> Result<(), StorageError> {
        Ok(())
    }

    async fn upsert_shadow(
        &self,
        device_code: &str,
        reported: &BTreeMap<String, Value>,
        protocol: ProtocolKind,
        ts_ms: i64,
        online: bool,
    ) -> Result<DeviceShadow, StorageError> {
        if device_code.trim().is_empty() {
            return Err(StorageError::InvalidArgument("设备编码不能为空".to_string()));
        }
        let mut entry = self.shadows.entry(device_code.to_string());
        let next = match entry {
            dashmap::mapref::entry::Entry::Occupied(ref mut occ) => {
                let merged = merge_shadow_reported(
                    Some(occ.get().clone()),
                    device_code,
                    reported,
                    protocol,
                    ts_ms,
                    online,
                );
                occ.insert(merged.clone());
                merged
            }
            dashmap::mapref::entry::Entry::Vacant(vac) => {
                let created =
                    merge_shadow_reported(None, device_code, reported, protocol, ts_ms, online);
                vac.insert(created.clone());
                created
            }
        };
        Ok(next)
    }

    async fn get_shadow(&self, device_code: &str) -> Result<Option<DeviceShadow>, StorageError> {
        Ok(self.shadows.get(device_code).map(|v| v.clone()))
    }

    async fn update_desired(
        &self,
        device_code: &str,
        desired: &BTreeMap<String, Value>,
    ) -> Result<DeviceShadow, StorageError> {
        if device_code.trim().is_empty() {
            return Err(StorageError::InvalidArgument("设备编码不能为空".to_string()));
        }
        let now_ms = Utc::now().timestamp_millis();
        let entry = self.shadows.entry(device_code.to_string());
        let next = match entry {
            dashmap::mapref::entry::Entry::Occupied(mut occ) => {
                let merged = merge_shadow_desired(
                    Some(occ.get().clone()),
                    device_code,
                    desired,
                    now_ms,
                );
                occ.insert(merged.clone());
                merged
            }
            dashmap::mapref::entry::Entry::Vacant(vac) => {
                let created = merge_shadow_desired(None, device_code, desired, now_ms);
                vac.insert(created.clone());
                created
            }
        };
        Ok(next)
    }

    async fn touch_heartbeat(&self, device_code: &str, sample_sec: u32) -> Result<(), StorageError> {
        if device_code.trim().is_empty() {
            return Err(StorageError::InvalidArgument("设备编码不能为空".to_string()));
        }
        let ttl = Duration::from_secs(heartbeat_ttl_secs(sample_sec));
        self.online
            .insert(device_code.to_string(), Instant::now() + ttl);
        Ok(())
    }

    async fn claim_nonce(
        &self,
        device_code: &str,
        nonce: &str,
        ttl_secs: u64,
    ) -> Result<bool, StorageError> {
        if device_code.trim().is_empty() || nonce.is_empty() {
            return Err(StorageError::InvalidArgument(
                "设备编码和 nonce 均不能为空".to_string(),
            ));
        }
        let now = Instant::now();
        let ttl = Duration::from_secs(ttl_secs.max(1));
        let key = (device_code.to_string(), nonce.to_string());

        let claimed = match self.nonces.entry(key) {
            dashmap::mapref::entry::Entry::Occupied(mut occ) => {
                if *occ.get() > now {
                    false
                } else {
                    occ.insert(now + ttl);
                    true
                }
            }
            dashmap::mapref::entry::Entry::Vacant(vac) => {
                vac.insert(now + ttl);
                true
            }
        };

        if !claimed {
            self.replay_rejected.fetch_add(1, Ordering::Relaxed);
        }
        Ok(claimed)
    }

    async fn append_stream(&self, _packet: &TelemetryPacket) -> Result<(), StorageError> {
        self.stream_total.fetch_add(1, Ordering::Relaxed);
        Ok(())
    }

    fn stats(&self) -> HotStoreStats {
        let now = Instant::now();
        let online_count = self
            .online
            .iter()
            .filter(|entry| *entry.value() > now)
            .count() as u64;
        HotStoreStats {
            shadow_count: self.shadows.len() as u64,
            online_count,
            stream_total: self.stream_total.load(Ordering::Relaxed),
            replay_rejected: self.replay_rejected.load(Ordering::Relaxed),
            mode: self.mode(),
        }
    }
}

/// Redis 热存储实现（影子/心跳/nonce 防重放/遥测 Stream）。
pub struct RedisHotStore {
    conn: ConnectionManager,
    /// 进程内影子写锁，避免并发合并 `reported`/`desired` 相互覆盖。
    shadow_lock: Mutex<()>,
    known_shadows: DashSet<String>,
    online_seen: DashMap<String, Instant>,
    stream_total: AtomicU64,
    replay_rejected: AtomicU64,
}

impl RedisHotStore {
    /// 建立 Redis 连接管理器并完成一次连通性探测。
    pub async fn connect(url: &str) -> Result<Self, StorageError> {
        let client = redis::Client::open(url)
            .map_err(|e| StorageError::Redis(format!("解析 Redis URL 失败: {e}")))?;
        let conn = ConnectionManager::new(client)
            .await
            .map_err(|e| StorageError::Redis(format!("连接 Redis 失败: {e}")))?;
        let store = Self {
            conn,
            shadow_lock: Mutex::new(()),
            known_shadows: DashSet::new(),
            online_seen: DashMap::new(),
            stream_total: AtomicU64::new(0),
            replay_rejected: AtomicU64::new(0),
        };
        store.ping().await?;
        Ok(store)
    }
}

#[async_trait]
impl HotStore for RedisHotStore {
    fn mode(&self) -> &'static str {
        "redis"
    }

    async fn ping(&self) -> Result<(), StorageError> {
        let mut conn = self.conn.clone();
        let pong: String = redis::cmd("PING")
            .query_async(&mut conn)
            .await
            .map_err(|e| StorageError::Redis(format!("Redis PING 失败: {e}")))?;
        if pong.eq_ignore_ascii_case("PONG") || !pong.is_empty() {
            Ok(())
        } else {
            Err(StorageError::Redis("Redis PING 响应为空".to_string()))
        }
    }

    async fn upsert_shadow(
        &self,
        device_code: &str,
        reported: &BTreeMap<String, Value>,
        protocol: ProtocolKind,
        ts_ms: i64,
        online: bool,
    ) -> Result<DeviceShadow, StorageError> {
        if device_code.trim().is_empty() {
            return Err(StorageError::InvalidArgument("设备编码不能为空".to_string()));
        }
        let _guard = self.shadow_lock.lock().await;
        let existing = self.get_shadow(device_code).await?;
        let next =
            merge_shadow_reported(existing, device_code, reported, protocol, ts_ms, online);
        let payload = serde_json::to_string(&next)
            .map_err(|e| StorageError::Serialization(format!("序列化设备影子失败: {e}")))?;
        let mut conn = self.conn.clone();
        let _: () = conn
            .set_ex(shadow_key(device_code), payload, SHADOW_TTL_SECS)
            .await
            .map_err(|e| StorageError::Redis(format!("写入 Redis 设备影子失败: {e}")))?;
        self.known_shadows.insert(device_code.to_string());
        Ok(next)
    }

    async fn get_shadow(&self, device_code: &str) -> Result<Option<DeviceShadow>, StorageError> {
        let mut conn = self.conn.clone();
        let raw: Option<String> = conn
            .get(shadow_key(device_code))
            .await
            .map_err(|e| StorageError::Redis(format!("读取 Redis 设备影子失败: {e}")))?;
        match raw {
            Some(s) => {
                let shadow: DeviceShadow = serde_json::from_str(&s)
                    .map_err(|e| StorageError::Serialization(format!("解析设备影子失败: {e}")))?;
                Ok(Some(shadow))
            }
            None => Ok(None),
        }
    }

    async fn update_desired(
        &self,
        device_code: &str,
        desired: &BTreeMap<String, Value>,
    ) -> Result<DeviceShadow, StorageError> {
        if device_code.trim().is_empty() {
            return Err(StorageError::InvalidArgument("设备编码不能为空".to_string()));
        }
        let _guard = self.shadow_lock.lock().await;
        let existing = self.get_shadow(device_code).await?;
        let now_ms = Utc::now().timestamp_millis();
        let next = merge_shadow_desired(existing, device_code, desired, now_ms);
        let payload = serde_json::to_string(&next)
            .map_err(|e| StorageError::Serialization(format!("序列化设备影子失败: {e}")))?;
        let mut conn = self.conn.clone();
        let _: () = conn
            .set_ex(shadow_key(device_code), payload, SHADOW_TTL_SECS)
            .await
            .map_err(|e| StorageError::Redis(format!("更新 Redis desired 失败: {e}")))?;
        self.known_shadows.insert(device_code.to_string());
        Ok(next)
    }

    async fn touch_heartbeat(&self, device_code: &str, sample_sec: u32) -> Result<(), StorageError> {
        if device_code.trim().is_empty() {
            return Err(StorageError::InvalidArgument("设备编码不能为空".to_string()));
        }
        let ttl_secs = heartbeat_ttl_secs(sample_sec);
        let mut conn = self.conn.clone();
        let _: () = conn
            .set_ex(online_key(device_code), "1", ttl_secs)
            .await
            .map_err(|e| StorageError::Redis(format!("写入 Redis 心跳 TTL 失败: {e}")))?;
        self.online_seen.insert(
            device_code.to_string(),
            Instant::now() + Duration::from_secs(ttl_secs),
        );
        Ok(())
    }

    async fn claim_nonce(
        &self,
        device_code: &str,
        nonce: &str,
        ttl_secs: u64,
    ) -> Result<bool, StorageError> {
        if device_code.trim().is_empty() || nonce.is_empty() {
            return Err(StorageError::InvalidArgument(
                "设备编码和 nonce 均不能为空".to_string(),
            ));
        }
        let ttl = ttl_secs.max(1);
        let mut conn = self.conn.clone();
        let res: Option<String> = redis::cmd("SET")
            .arg(nonce_key(device_code, nonce))
            .arg("1")
            .arg("NX")
            .arg("EX")
            .arg(ttl)
            .query_async(&mut conn)
            .await
            .map_err(|e| StorageError::Redis(format!("Redis nonce 抢占失败: {e}")))?;
        let claimed = res.is_some();
        if !claimed {
            self.replay_rejected.fetch_add(1, Ordering::Relaxed);
        }
        Ok(claimed)
    }

    async fn append_stream(&self, packet: &TelemetryPacket) -> Result<(), StorageError> {
        let payload = serde_json::to_string(packet)
            .map_err(|e| StorageError::Serialization(format!("序列化遥测报文失败: {e}")))?;
        let mut conn = self.conn.clone();
        let _: String = redis::cmd("XADD")
            .arg(TELEMETRY_STREAM_KEY)
            .arg("MAXLEN")
            .arg("~")
            .arg(TELEMETRY_STREAM_MAXLEN)
            .arg("*")
            .arg("device")
            .arg(&packet.device_code)
            .arg("protocol")
            .arg(packet.protocol.to_string())
            .arg("ts")
            .arg(packet.ts_ms)
            .arg("payload")
            .arg(payload)
            .query_async(&mut conn)
            .await
            .map_err(|e| StorageError::Redis(format!("写入 Redis Stream 失败: {e}")))?;
        self.stream_total.fetch_add(1, Ordering::Relaxed);
        Ok(())
    }

    fn stats(&self) -> HotStoreStats {
        let now = Instant::now();
        let online_count = self
            .online_seen
            .iter()
            .filter(|entry| *entry.value() > now)
            .count() as u64;
        HotStoreStats {
            shadow_count: self.known_shadows.len() as u64,
            online_count,
            stream_total: self.stream_total.load(Ordering::Relaxed),
            replay_rejected: self.replay_rejected.load(Ordering::Relaxed),
            mode: self.mode(),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn sample_packet(code: &str, ts_ms: i64) -> TelemetryPacket {
        let mut props = BTreeMap::new();
        props.insert("flow".to_string(), Some(12.5));
        TelemetryPacket {
            protocol: ProtocolKind::Http,
            plant_code: "P01".to_string(),
            product_key: "pump".to_string(),
            device_code: code.to_string(),
            ts_ms,
            recv_ts_ms: ts_ms,
            seq: Some(1),
            props,
            maint: false,
            fault: false,
            backfill: false,
            point_flags: BTreeMap::new(),
        }
    }

    #[tokio::test]
    async fn memory_hot_store_shadow_merge_and_desired_versions() {
        let store = MemoryHotStore::new();
        store.ping().await.expect("内存模式 ping 应成功");

        let mut r1 = BTreeMap::new();
        r1.insert("flow".to_string(), serde_json::json!(10.5));
        r1.insert("ph".to_string(), serde_json::json!(7.2));
        let s1 = store
            .upsert_shadow("DEV-01", &r1, ProtocolKind::Hj212, 1000, true)
            .await
            .unwrap();
        assert_eq!(s1.reported_version, 1);
        assert_eq!(s1.desired_version, 0);
        assert_eq!(s1.protocol.as_deref(), Some("hj212"));
        assert!(s1.online);

        let mut d1 = BTreeMap::new();
        d1.insert("sampleSec".to_string(), serde_json::json!(30));
        let s2 = store.update_desired("DEV-01", &d1).await.unwrap();
        assert_eq!(s2.reported_version, 1);
        assert_eq!(s2.desired_version, 1);
        assert_eq!(s2.desired.get("sampleSec"), Some(&serde_json::json!(30)));
        assert_eq!(s2.reported.get("flow"), Some(&serde_json::json!(10.5)));

        // 再次上报 reported 应保留已有 desired 且递增 reported_version
        let mut r2 = BTreeMap::new();
        r2.insert("flow".to_string(), serde_json::json!(11.0));
        r2.insert("cod_out".to_string(), serde_json::json!(22.3));
        let s3 = store
            .upsert_shadow("DEV-01", &r2, ProtocolKind::Http, 2000, true)
            .await
            .unwrap();
        assert_eq!(s3.reported_version, 2);
        assert_eq!(s3.desired_version, 1);
        assert_eq!(s3.reported.get("flow"), Some(&serde_json::json!(11.0)));
        assert_eq!(s3.reported.get("ph"), Some(&serde_json::json!(7.2)));
        assert_eq!(s3.reported.get("cod_out"), Some(&serde_json::json!(22.3)));
        assert_eq!(s3.desired.get("sampleSec"), Some(&serde_json::json!(30)));

        let fetched = store.get_shadow("DEV-01").await.unwrap().unwrap();
        assert_eq!(fetched, s3);
        assert!(store.get_shadow("UNKNOWN").await.unwrap().is_none());
    }

    #[tokio::test]
    async fn memory_hot_store_heartbeat_nonce_and_stream() {
        let store = MemoryHotStore::new();

        // 心跳 TTL = max(sample_sec * 3, 60)
        assert_eq!(heartbeat_ttl_secs(5), 60);
        assert_eq!(heartbeat_ttl_secs(20), 60);
        assert_eq!(heartbeat_ttl_secs(30), 90);

        store.touch_heartbeat("DEV-HB-1", 10).await.unwrap();
        assert!(store.is_online("DEV-HB-1"));
        let rem1 = store.online_remaining_ttl("DEV-HB-1").unwrap();
        assert!(rem1 > Duration::from_secs(55) && rem1 <= Duration::from_secs(60));

        store.touch_heartbeat("DEV-HB-2", 40).await.unwrap();
        let rem2 = store.online_remaining_ttl("DEV-HB-2").unwrap();
        assert!(rem2 > Duration::from_secs(115) && rem2 <= Duration::from_secs(120));

        // nonce 防重放
        assert!(store.claim_nonce("DEV-HB-1", "n1", 60).await.unwrap());
        assert!(!store.claim_nonce("DEV-HB-1", "n1", 60).await.unwrap());
        assert!(store.claim_nonce("DEV-HB-1", "n2", 60).await.unwrap());
        assert!(store.claim_nonce("DEV-HB-2", "n1", 60).await.unwrap());

        // Stream 累计
        store
            .append_stream(&sample_packet("DEV-HB-1", 1000))
            .await
            .unwrap();
        store
            .append_stream(&sample_packet("DEV-HB-2", 2000))
            .await
            .unwrap();

        let stats = store.stats();
        assert_eq!(stats.mode, "memory");
        assert_eq!(stats.online_count, 2);
        assert_eq!(stats.replay_rejected, 1);
        assert_eq!(stats.stream_total, 2);
    }
}
