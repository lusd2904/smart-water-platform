//! 智慧水务物联网平台核心模型、质量判定与设备鉴权模块。

pub mod auth;
pub mod model;
pub mod quality;

pub use auth::{
    derive_key_verifier, parse_telemetry_topic, sign_telemetry, AuthClaims, AuthError,
    CachedCredential, DeviceAuthCache, AUTH_WINDOW_MS, MAX_NONCE_LEN,
};
pub use model::{
    AdapterHeartbeat, AuthMode, CommandAck, CommandRequest, DeviceMeta, DeviceShadow,
    EvaluatedSample, PropRule, ProtocolKind, QualityCode, TelemetryPacket,
};
pub use quality::{
    any_selfcheck_bad, is_late, is_selfcheck_bad, is_skew_fault, QualityEvaluator, FLAT_RUN,
    LATE_LIMIT_MS, SKEW_LIMIT_MS, SPIKE_FRAC,
};
