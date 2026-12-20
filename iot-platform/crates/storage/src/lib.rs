//! 智慧水务物联网平台热存储（Redis/内存）与异步有界批处理落库管道（MySQL/Noop）。

pub mod error;
pub mod hot_store;
pub mod pipeline;

pub use error::StorageError;
pub use hot_store::{
    heartbeat_ttl_secs, HotStore, HotStoreStats, MemoryHotStore, RedisHotStore,
    SHADOW_TTL_SECS, TELEMETRY_STREAM_KEY, TELEMETRY_STREAM_MAXLEN,
};
pub use pipeline::{
    BatchItem, BatchSink, IngestPipeline, MySqlSink, NoopSink, PipelineHandle, DEFAULT_BATCH_MAX,
    DEFAULT_CHANNEL_CAP, DEFAULT_FLUSH_INTERVAL,
};
