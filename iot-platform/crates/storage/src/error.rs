//! 存储层统一错误定义。

use thiserror::Error;

/// 热存储与批处理落库统一错误类型。
#[derive(Debug, Error)]
pub enum StorageError {
    #[error("Redis 操作失败: {0}")]
    Redis(String),
    #[error("MySQL 操作失败: {0}")]
    MySql(String),
    #[error("序列化或反序列化失败: {0}")]
    Serialization(String),
    #[error("批处理队列已满触发背压: {0}")]
    Backpressure(String),
    #[error("批处理管道已关闭")]
    PipelineClosed,
    #[error("参数非法: {0}")]
    InvalidArgument(String),
}
