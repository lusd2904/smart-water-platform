//! 有界背压异步批处理落库管道（`IngestPipeline` + `BatchSink`）。

use std::collections::BTreeMap;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::Arc;
use std::time::Duration;

use async_trait::async_trait;
use chrono::{DateTime, Utc};
use sqlx::mysql::MySqlPoolOptions;
use sqlx::MySqlPool;
use sw_iot_core::{DeviceShadow, EvaluatedSample, TelemetryPacket};
use tokio::sync::mpsc::error::TrySendError;
use tokio::sync::{mpsc, watch};
use tokio::task::JoinHandle;
use tracing::{error, info, warn};

use crate::error::StorageError;

/// 默认背压通道容量。
pub const DEFAULT_CHANNEL_CAP: usize = 4096;
/// 默认单批最大刷新条数。
pub const DEFAULT_BATCH_MAX: usize = 500;
/// 默认定时刷新间隔。
pub const DEFAULT_FLUSH_INTERVAL: Duration = Duration::from_secs(1);

/// 批处理管道投递条目。
#[derive(Debug, Clone)]
pub struct BatchItem {
    pub packet: TelemetryPacket,
    pub shadow: DeviceShadow,
    pub samples: Vec<EvaluatedSample>,
}

/// 批量落库目标抽象。
#[async_trait]
pub trait BatchSink: Send + Sync {
    /// 健康探测（默认成功）。
    async fn ping(&self) -> Result<(), StorageError> {
        Ok(())
    }

    /// 批量写入持久化存储。
    async fn flush_batch(&self, items: Vec<BatchItem>) -> Result<(), StorageError>;
}

/// 空实现落库目标（未配置 MySQL 或单元测试模式使用）。
#[derive(Debug, Default)]
pub struct NoopSink;

#[async_trait]
impl BatchSink for NoopSink {
    async fn flush_batch(&self, _items: Vec<BatchItem>) -> Result<(), StorageError> {
        Ok(())
    }
}

/// 基于运行时 `sqlx::query` 的 MySQL 批量同步器（严禁编译期 `sqlx::query!` 宏）。
#[derive(Clone)]
pub struct MySqlSink {
    pool: MySqlPool,
}

impl MySqlSink {
    /// 连接 MySQL 连接池并完成一次连通性探测。
    pub async fn connect(url: &str) -> Result<Self, StorageError> {
        let pool = MySqlPoolOptions::new()
            .max_connections(8)
            .acquire_timeout(Duration::from_secs(5))
            .connect(url)
            .await
            .map_err(|e| StorageError::MySql(format!("连接 MySQL 失败: {e}")))?;
        let sink = Self { pool };
        sink.ping().await?;
        Ok(sink)
    }

    /// 从已有连接池构建 `MySqlSink`。
    pub fn from_pool(pool: MySqlPool) -> Self {
        Self { pool }
    }
}

fn ts_ms_to_utc(ts_ms: i64) -> DateTime<Utc> {
    DateTime::<Utc>::from_timestamp_millis(ts_ms).unwrap_or_else(Utc::now)
}

#[async_trait]
impl BatchSink for MySqlSink {
    async fn ping(&self) -> Result<(), StorageError> {
        sqlx::query("SELECT 1")
            .execute(&self.pool)
            .await
            .map_err(|e| StorageError::MySql(format!("MySQL PING 失败: {e}")))?;
        Ok(())
    }

    async fn flush_batch(&self, items: Vec<BatchItem>) -> Result<(), StorageError> {
        if items.is_empty() {
            return Ok(());
        }

        // 按设备聚合最新影子与在线状态，避免同一批重复写同一行
        let mut latest_shadow: BTreeMap<String, DeviceShadow> = BTreeMap::new();
        let mut latest_live: BTreeMap<String, (i64, bool)> = BTreeMap::new();

        for item in items {
            let code = item.shadow.device_code.clone();
            match latest_shadow.get(&code) {
                Some(cur) if cur.updated_at_ms > item.shadow.updated_at_ms => {}
                _ => {
                    latest_shadow.insert(code.clone(), item.shadow);
                }
            }
            match latest_live.get(&code) {
                Some((cur_ts, _)) if *cur_ts > item.packet.ts_ms => {}
                _ => {
                    latest_live.insert(code, (item.packet.ts_ms, true));
                }
            }
        }

        for (code, shadow) in &latest_shadow {
            let reported_json = serde_json::to_string(&shadow.reported)
                .map_err(|e| StorageError::Serialization(format!("序列化 reported 失败: {e}")))?;
            let desired_json = serde_json::to_string(&shadow.desired)
                .map_err(|e| StorageError::Serialization(format!("序列化 desired 失败: {e}")))?;
            let updated_at = ts_ms_to_utc(shadow.updated_at_ms);
            let version = shadow.reported_version.max(1) as i32;

            // MySQL 按从左到右顺序赋值，updated_at 必须放在最后
            sqlx::query(
                "INSERT INTO iot_shadow (iot_code, reported, desired, version, updated_at) \
                 VALUES (?, ?, ?, ?, ?) \
                 ON DUPLICATE KEY UPDATE \
                   reported = IF(updated_at IS NULL OR updated_at <= ?, ?, reported), \
                   version = IF(updated_at IS NULL OR updated_at <= ?, version + 1, version), \
                   updated_at = IF(updated_at IS NULL OR updated_at <= ?, ?, updated_at)",
            )
            .bind(code)
            .bind(&reported_json)
            .bind(&desired_json)
            .bind(version)
            .bind(updated_at)
            .bind(updated_at)
            .bind(&reported_json)
            .bind(updated_at)
            .bind(updated_at)
            .bind(updated_at)
            .execute(&self.pool)
            .await
            .map_err(|e| StorageError::MySql(format!("同步 iot_shadow({code}) 失败: {e}")))?;
        }

        for (code, (ts_ms, online)) in &latest_live {
            let last_seen = ts_ms_to_utc(*ts_ms);
            sqlx::query(
                "UPDATE iot_device \
                 SET online = IF(last_seen IS NULL OR last_seen <= ?, ?, online), \
                     last_seen = IF(last_seen IS NULL OR last_seen <= ?, ?, last_seen) \
                 WHERE iot_code = ?",
            )
            .bind(last_seen)
            .bind(*online)
            .bind(last_seen)
            .bind(last_seen)
            .bind(code)
            .execute(&self.pool)
            .await
            .map_err(|e| StorageError::MySql(format!("更新 iot_device({code}) 失败: {e}")))?;
        }

        Ok(())
    }
}

/// 异步批处理管道控制句柄，用于优雅停机并排空刷新剩余数据。
pub struct PipelineHandle {
    shutdown_tx: watch::Sender<bool>,
    worker: JoinHandle<()>,
}

impl PipelineHandle {
    /// 发出关闭信号，等待后台 worker 排空全部缓冲数据并完成最终 flush。
    pub async fn shutdown(self) {
        let _ = self.shutdown_tx.send(true);
        if let Err(e) = self.worker.await {
            error!("批处理管道后台任务异常退出: {e}");
        }
    }
}

/// 异步有界背压批处理管道。
pub struct IngestPipeline {
    tx: mpsc::Sender<BatchItem>,
    dropped_total: Arc<AtomicU64>,
    flushed_total: Arc<AtomicU64>,
    flush_errors: Arc<AtomicU64>,
}

impl IngestPipeline {
    /// 以默认参数（容量 4096、批大小 500、间隔 1s）启动批处理管道。
    pub fn start(sink: Arc<dyn BatchSink>) -> (Arc<Self>, PipelineHandle) {
        Self::start_with_config(
            sink,
            DEFAULT_CHANNEL_CAP,
            DEFAULT_BATCH_MAX,
            DEFAULT_FLUSH_INTERVAL,
        )
    }

    /// 以自定义参数启动批处理管道（便于测试验证背压与 flush 行为）。
    pub fn start_with_config(
        sink: Arc<dyn BatchSink>,
        channel_cap: usize,
        batch_max: usize,
        flush_interval: Duration,
    ) -> (Arc<Self>, PipelineHandle) {
        let (tx, rx) = mpsc::channel(channel_cap.max(1));
        let (shutdown_tx, shutdown_rx) = watch::channel(false);
        let dropped_total = Arc::new(AtomicU64::new(0));
        let flushed_total = Arc::new(AtomicU64::new(0));
        let flush_errors = Arc::new(AtomicU64::new(0));

        let worker = tokio::spawn(run_worker(
            rx,
            shutdown_rx,
            sink,
            batch_max.max(1),
            flush_interval,
            Arc::clone(&flushed_total),
            Arc::clone(&flush_errors),
        ));

        let pipeline = Arc::new(Self {
            tx,
            dropped_total,
            flushed_total,
            flush_errors,
        });
        let handle = PipelineHandle {
            shutdown_tx,
            worker,
        };
        (pipeline, handle)
    }

    /// 非阻塞投递一条批处理记录；队列满时递增 `dropped_total` 并返回背压错误。
    pub fn submit(&self, item: BatchItem) -> Result<(), StorageError> {
        match self.tx.try_send(item) {
            Ok(()) => Ok(()),
            Err(TrySendError::Full(_)) => {
                self.dropped_total.fetch_add(1, Ordering::Relaxed);
                Err(StorageError::Backpressure(
                    "异步落库队列已满，当前报文已丢弃".to_string(),
                ))
            }
            Err(TrySendError::Closed(_)) => {
                self.dropped_total.fetch_add(1, Ordering::Relaxed);
                Err(StorageError::PipelineClosed)
            }
        }
    }

    /// 累计因背压或关闭被丢弃的条数。
    pub fn dropped_total(&self) -> u64 {
        self.dropped_total.load(Ordering::Relaxed)
    }

    /// 累计已成功 flush 的条数。
    pub fn flushed_total(&self) -> u64 {
        self.flushed_total.load(Ordering::Relaxed)
    }

    /// 累计 flush 失败次数。
    pub fn flush_errors(&self) -> u64 {
        self.flush_errors.load(Ordering::Relaxed)
    }
}

async fn flush_buf(
    buf: &mut Vec<BatchItem>,
    sink: &Arc<dyn BatchSink>,
    flushed_total: &AtomicU64,
    flush_errors: &AtomicU64,
) {
    if buf.is_empty() {
        return;
    }
    // 无锁 swap 腾出缓冲，异步期间不阻塞后续聚合
    let batch = std::mem::take(buf);
    let count = batch.len() as u64;
    match sink.flush_batch(batch).await {
        Ok(()) => {
            flushed_total.fetch_add(count, Ordering::Relaxed);
        }
        Err(e) => {
            flush_errors.fetch_add(1, Ordering::Relaxed);
            warn!("批量落库刷新失败（本批 {count} 条）: {e}");
        }
    }
}

async fn run_worker(
    mut rx: mpsc::Receiver<BatchItem>,
    mut shutdown_rx: watch::Receiver<bool>,
    sink: Arc<dyn BatchSink>,
    batch_max: usize,
    flush_interval: Duration,
    flushed_total: Arc<AtomicU64>,
    flush_errors: Arc<AtomicU64>,
) {
    let mut buf = Vec::with_capacity(batch_max);
    let mut ticker = tokio::time::interval(flush_interval);
    ticker.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Skip);

    loop {
        tokio::select! {
            biased;
            res = shutdown_rx.changed() => {
                if res.is_err() || *shutdown_rx.borrow() {
                    break;
                }
            }
            maybe_item = rx.recv() => {
                match maybe_item {
                    Some(item) => {
                        buf.push(item);
                        if buf.len() >= batch_max {
                            flush_buf(&mut buf, &sink, &flushed_total, &flush_errors).await;
                        }
                    }
                    None => break,
                }
            }
            _ = ticker.tick() => {
                if !buf.is_empty() {
                    flush_buf(&mut buf, &sink, &flushed_total, &flush_errors).await;
                }
            }
        }
    }

    // 停机时先关闭通道，再排空所有已入队元素并全部 flush
    rx.close();
    while let Some(item) = rx.recv().await {
        buf.push(item);
        if buf.len() >= batch_max {
            flush_buf(&mut buf, &sink, &flushed_total, &flush_errors).await;
        }
    }
    flush_buf(&mut buf, &sink, &flushed_total, &flush_errors).await;
    info!("批处理管道已优雅排空并退出");
}

#[cfg(test)]
mod tests {
    use std::sync::Mutex;

    use serde_json::json;
    use sw_iot_core::{EvaluatedSample, ProtocolKind, QualityCode};

    use super::*;

    struct RecordingSink {
        batches: Mutex<Vec<usize>>,
        total: AtomicU64,
    }

    impl RecordingSink {
        fn new() -> Self {
            Self {
                batches: Mutex::new(Vec::new()),
                total: AtomicU64::new(0),
            }
        }
    }

    #[async_trait]
    impl BatchSink for RecordingSink {
        async fn flush_batch(&self, items: Vec<BatchItem>) -> Result<(), StorageError> {
            let n = items.len();
            self.batches.lock().unwrap().push(n);
            self.total.fetch_add(n as u64, Ordering::Relaxed);
            Ok(())
        }
    }

    struct BlockingSink {
        release: watch::Receiver<bool>,
        flushed: AtomicU64,
    }

    #[async_trait]
    impl BatchSink for BlockingSink {
        async fn flush_batch(&self, items: Vec<BatchItem>) -> Result<(), StorageError> {
            let mut rx = self.release.clone();
            while !*rx.borrow() {
                if rx.changed().await.is_err() {
                    break;
                }
            }
            self.flushed.fetch_add(items.len() as u64, Ordering::Relaxed);
            Ok(())
        }
    }

    fn make_item(code: &str, ts_ms: i64) -> BatchItem {
        let mut reported = BTreeMap::new();
        reported.insert("flow".to_string(), json!(1.5));
        let mut props = BTreeMap::new();
        props.insert("flow".to_string(), Some(1.5));
        BatchItem {
            packet: TelemetryPacket {
                protocol: ProtocolKind::Http,
                plant_code: "P01".to_string(),
                product_key: "pump".to_string(),
                device_code: code.to_string(),
                ts_ms,
                recv_ts_ms: ts_ms,
                seq: None,
                props,
                maint: false,
                fault: false,
                backfill: false,
                point_flags: BTreeMap::new(),
            },
            shadow: DeviceShadow {
                device_code: code.to_string(),
                reported,
                desired: BTreeMap::new(),
                reported_version: 1,
                desired_version: 0,
                updated_at_ms: ts_ms,
                online: true,
                protocol: Some("http".to_string()),
            },
            samples: vec![EvaluatedSample {
                device_code: code.to_string(),
                prop_code: "flow".to_string(),
                ts_ms,
                value: Some(1.5),
                q: QualityCode::Ok,
                late: false,
            }],
        }
    }

    #[tokio::test]
    async fn pipeline_batches_and_flushes_all_on_graceful_shutdown() {
        let sink = Arc::new(RecordingSink::new());
        let (pipeline, handle) = IngestPipeline::start_with_config(
            sink.clone(),
            64,
            5,
            Duration::from_secs(60),
        );

        for i in 0..12 {
            pipeline
                .submit(make_item(&format!("D-{i}"), 1000 + i))
                .expect("未满队列应投递成功");
        }

        handle.shutdown().await;

        assert_eq!(pipeline.dropped_total(), 0);
        assert_eq!(pipeline.flushed_total(), 12);
        assert_eq!(sink.total.load(Ordering::Relaxed), 12);
    }

    #[tokio::test]
    async fn pipeline_applies_backpressure_and_counts_drops() {
        let (release_tx, release_rx) = watch::channel(false);
        let sink = Arc::new(BlockingSink {
            release: release_rx,
            flushed: AtomicU64::new(0),
        });
        let (pipeline, handle) = IngestPipeline::start_with_config(
            sink.clone(),
            2,
            1,
            Duration::from_secs(60),
        );

        // 先投递足够数据触发阻塞中的 flush 并塞满通道
        let mut dropped = 0u64;
        for i in 0..10 {
            if pipeline.submit(make_item("BP", 1000 + i)).is_err() {
                dropped += 1;
            }
            tokio::task::yield_now().await;
        }
        assert!(dropped > 0, "通道满时必须触发背压");
        assert_eq!(pipeline.dropped_total(), dropped);

        // 放行阻塞并优雅停机，确认已入队条目全部刷新
        let _ = release_tx.send(true);
        handle.shutdown().await;
        assert_eq!(sink.flushed.load(Ordering::Relaxed), 10 - dropped);
    }
}
