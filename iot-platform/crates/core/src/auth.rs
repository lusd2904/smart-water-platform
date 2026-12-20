//! 设备接入鉴权与签名校验（与 Go 侧 `ext_iot_auth.go` 逐字节兼容）。

use std::collections::BTreeMap;
use std::sync::atomic::{AtomicU64, Ordering};

use dashmap::DashMap;
use hmac::{Hmac, Mac};
use serde::{Deserialize, Serialize};
use serde_json::value::RawValue;
use sha2::{Digest, Sha256};
use subtle::ConstantTimeEq;
use thiserror::Error;

use crate::model::{AuthMode, DeviceMeta};

type HmacSha256 = Hmac<Sha256>;

/// 签名时间戳允许窗口（5 分钟）。
pub const AUTH_WINDOW_MS: i64 = 5 * 60 * 1000;
/// nonce 最大长度（字节）。
pub const MAX_NONCE_LEN: usize = 128;
/// verifier 域分离前缀（与 Go 侧 `t29i3KeyVerifier` 完全一致）。
const VERIFIER_DOMAIN: &[u8] = b"sw/iot/device-verifier/v1\x00";
/// 256 位密钥字节长度。
const KEY_LEN: usize = 32;

/// 鉴权错误枚举（错误理由码与 Go 侧 `iotAuthReject` 保持一致）。
#[derive(Debug, Clone, PartialEq, Eq, Error)]
pub enum AuthError {
    #[error("主题格式非法")]
    TopicInvalid,
    #[error("未知设备")]
    DeviceUnknown,
    #[error("设备归属三元组与主题不匹配")]
    DeviceTupleMismatch,
    #[error("遥测载荷 JSON 非法")]
    PayloadInvalid,
    #[error("载荷中的设备归属字段与主题不匹配")]
    PayloadTupleMismatch,
    #[error("auth 声明字段非法")]
    AuthInvalid,
    #[error("缺少 auth 签名")]
    AuthMissing,
    #[error("签名时间戳超出允许窗口")]
    AuthExpired,
    #[error("设备凭据或 verifier 无效")]
    CredentialInvalid,
    #[error("HMAC 签名校验失败")]
    SignatureInvalid,
    #[error("检测到重放 nonce")]
    AuthReplay,
}

impl AuthError {
    /// 返回与 Go 侧一致的拒绝原因码。
    pub fn reason(&self) -> &'static str {
        match self {
            Self::TopicInvalid => "topic_invalid",
            Self::DeviceUnknown => "device_unknown",
            Self::DeviceTupleMismatch => "device_tuple_mismatch",
            Self::PayloadInvalid => "payload_invalid",
            Self::PayloadTupleMismatch => "payload_tuple_mismatch",
            Self::AuthInvalid => "auth_invalid",
            Self::AuthMissing => "auth_missing",
            Self::AuthExpired => "auth_expired",
            Self::CredentialInvalid => "credential_invalid",
            Self::SignatureInvalid => "signature_invalid",
            Self::AuthReplay => "auth_replay",
        }
    }
}

/// 遥测 JSON 中的 `auth` 声明字段。
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct AuthClaims {
    pub ts: i64,
    pub nonce: String,
    pub sig: String,
}

/// 解析遥测主题 `sw/v1/{plantCode}/{productKey}/{deviceCode}/telemetry`。
pub fn parse_telemetry_topic(topic: &str) -> Option<(String, String, String)> {
    let parts: Vec<&str> = topic.split('/').collect();
    if parts.len() != 6 || parts[0] != "sw" || parts[1] != "v1" || parts[5] != "telemetry" {
        return None;
    }
    if parts[2].is_empty()
        || parts[3].is_empty()
        || parts[4].is_empty()
        || parts[4].contains('+')
        || parts[4].contains('#')
    {
        return None;
    }
    Some((
        parts[2].to_string(),
        parts[3].to_string(),
        parts[4].to_string(),
    ))
}

/// 解码 32 字节十六进制设备密钥。
fn decode_key_hex(credential_hex: &str) -> Result<[u8; KEY_LEN], AuthError> {
    let bytes = hex::decode(credential_hex).map_err(|_| AuthError::CredentialInvalid)?;
    let key: [u8; KEY_LEN] = bytes
        .try_into()
        .map_err(|_| AuthError::CredentialInvalid)?;
    Ok(key)
}

/// 计算域分离 verifier（与 Go `t29i3KeyVerifier` 逐字节一致）。
pub fn derive_key_verifier(device_code: &str, credential_hex: &str) -> Result<String, AuthError> {
    if device_code.is_empty() {
        return Err(AuthError::CredentialInvalid);
    }
    let key = decode_key_hex(credential_hex)?;
    let mut mac = HmacSha256::new_from_slice(&key).map_err(|_| AuthError::CredentialInvalid)?;
    mac.update(VERIFIER_DOMAIN);
    mac.update(device_code.as_bytes());
    Ok(hex::encode(mac.finalize().into_bytes()))
}

/// 去除 JSON 字符串字面量之外的空白字符，与 Go `json.Marshal(map[string]json.RawMessage)` 紧凑格式对齐。
fn compact_json_bytes(input: &[u8]) -> Vec<u8> {
    let mut out = Vec::with_capacity(input.len());
    let mut in_string = false;
    let mut escaped = false;
    for &b in input {
        if in_string {
            out.push(b);
            if escaped {
                escaped = false;
            } else if b == b'\\' {
                escaped = true;
            } else if b == b'"' {
                in_string = false;
            }
        } else {
            match b {
                b' ' | b'\n' | b'\r' | b'\t' => {}
                b'"' => {
                    in_string = true;
                    out.push(b);
                }
                _ => out.push(b),
            }
        }
    }
    out
}

/// 对遥测报文计算 HMAC-SHA256 签名（与 Go `iotAuthSign` 逐字节一致）。
///
/// 规范化规则：以 `BTreeMap<String, Box<RawValue>>` 解析顶层 JSON 对象（按 UTF-8 键序排序），
/// 移除 `"auth"` 字段后紧凑序列化，计算 SHA-256 小写 hex，再对
/// `"{topic}\n{ts}\n{nonce}\n{canonical_sha256_hex}"` 做 HMAC-SHA256，返回小写 hex。
pub fn sign_telemetry(
    credential_hex: &str,
    topic: &str,
    payload: &[u8],
    ts: i64,
    nonce: &str,
) -> Result<String, AuthError> {
    let key = decode_key_hex(credential_hex)?;
    let mut body: BTreeMap<String, Box<RawValue>> =
        serde_json::from_slice(payload).map_err(|_| AuthError::PayloadInvalid)?;
    body.remove("auth");
    let raw_canonical = serde_json::to_vec(&body).map_err(|_| AuthError::PayloadInvalid)?;
    let canonical = compact_json_bytes(&raw_canonical);
    let digest = Sha256::digest(&canonical);
    let digest_hex = hex::encode(digest);
    let message = format!("{topic}\n{ts}\n{nonce}\n{digest_hex}");

    let mut mac = HmacSha256::new_from_slice(&key).map_err(|_| AuthError::CredentialInvalid)?;
    mac.update(message.as_bytes());
    Ok(hex::encode(mac.finalize().into_bytes()))
}

/// 设备鉴权缓存条目。
#[derive(Debug, Clone)]
pub struct CachedCredential {
    pub meta: DeviceMeta,
    pub credential_hex: String,
    pub verifier_hex: String,
}

/// 基于 `DashMap` 的并发安全设备鉴权缓存与验证器。
#[derive(Debug, Default)]
pub struct DeviceAuthCache {
    entries: DashMap<String, CachedCredential>,
    cache_hits: AtomicU64,
    rejected: AtomicU64,
    legacy_accepted: AtomicU64,
}

impl DeviceAuthCache {
    /// 创建空鉴权缓存。
    pub fn new() -> Self {
        Self {
            entries: DashMap::new(),
            cache_hits: AtomicU64::new(0),
            rejected: AtomicU64::new(0),
            legacy_accepted: AtomicU64::new(0),
        }
    }

    /// 写入设备元数据和 32 字节 hex 密钥，自动派生并校验 verifier。
    pub fn insert(&self, meta: DeviceMeta, credential_hex: String) -> Result<(), AuthError> {
        let verifier_hex = derive_key_verifier(&meta.iot_code, &credential_hex)?;
        let code = meta.iot_code.clone();
        self.entries.insert(
            code,
            CachedCredential {
                meta,
                credential_hex,
                verifier_hex,
            },
        );
        Ok(())
    }

    /// 直接写入已预计算的缓存条目。
    pub fn insert_cached(&self, entry: CachedCredential) {
        self.entries.insert(entry.meta.iot_code.clone(), entry);
    }

    /// 移除指定设备缓存。
    pub fn remove(&self, device_code: &str) {
        self.entries.remove(device_code);
    }

    /// 返回缓存命中累计次数。
    pub fn cache_hits(&self) -> u64 {
        self.cache_hits.load(Ordering::Relaxed)
    }

    /// 返回鉴权拒绝累计次数。
    pub fn rejected_count(&self) -> u64 {
        self.rejected.load(Ordering::Relaxed)
    }

    /// 返回 Compat 模式下放行的无签名报文累计次数。
    pub fn legacy_accepted_count(&self) -> u64 {
        self.legacy_accepted.load(Ordering::Relaxed)
    }

    fn reject(&self, err: AuthError) -> Result<DeviceMeta, AuthError> {
        self.rejected.fetch_add(1, Ordering::Relaxed);
        Err(err)
    }

    /// 校验遥测报文归属、时间窗、HMAC 签名与防重放 nonce。
    ///
    /// `nonce_checker(device_code, nonce, expires_ms) -> bool` 返回 `true` 表示首次使用并已占位，
    /// 返回 `false` 表示重放或被拒。
    pub fn verify_telemetry<F>(
        &self,
        topic: &str,
        payload: &[u8],
        now_ms: i64,
        mode: AuthMode,
        nonce_checker: F,
    ) -> Result<DeviceMeta, AuthError>
    where
        F: FnOnce(&str, &str, i64) -> bool,
    {
        let Some((plant, product, code)) = parse_telemetry_topic(topic) else {
            return self.reject(AuthError::TopicInvalid);
        };
        let Some(cached_ref) = self.entries.get(&code) else {
            return self.reject(AuthError::DeviceUnknown);
        };
        self.cache_hits.fetch_add(1, Ordering::Relaxed);
        let cached = cached_ref.value().clone();
        drop(cached_ref);

        if cached.meta.plant_code != plant
            || cached.meta.product_key != product
            || cached.meta.iot_code != code
        {
            return self.reject(AuthError::DeviceTupleMismatch);
        }

        let body: BTreeMap<String, Box<RawValue>> = match serde_json::from_slice(payload) {
            Ok(v) => v,
            Err(_) => return self.reject(AuthError::PayloadInvalid),
        };

        for (field, want) in [
            ("deviceCode", code.as_str()),
            ("iotCode", code.as_str()),
            ("plantCode", plant.as_str()),
            ("productKey", product.as_str()),
        ] {
            if let Some(raw) = body.get(field) {
                let Ok(got) = serde_json::from_str::<String>(raw.get()) else {
                    return self.reject(AuthError::PayloadTupleMismatch);
                };
                if got != want {
                    return self.reject(AuthError::PayloadTupleMismatch);
                }
            }
        }

        let claims = if let Some(raw) = body.get("auth") {
            let Ok(c) = serde_json::from_str::<AuthClaims>(raw.get()) else {
                return self.reject(AuthError::AuthInvalid);
            };
            if c.ts <= 0
                || c.nonce.is_empty()
                || c.nonce.len() > MAX_NONCE_LEN
                || c.sig.len() != KEY_LEN * 2
            {
                return self.reject(AuthError::AuthInvalid);
            }
            Some(c)
        } else {
            None
        };

        let Some(auth) = claims else {
            if mode == AuthMode::Compat {
                self.legacy_accepted.fetch_add(1, Ordering::Relaxed);
                return Ok(cached.meta);
            }
            return self.reject(AuthError::AuthMissing);
        };

        let delta = (now_ms as i128) - (auth.ts as i128);
        if delta > AUTH_WINDOW_MS as i128 || delta < -(AUTH_WINDOW_MS as i128) {
            return self.reject(AuthError::AuthExpired);
        }

        if cached
            .meta
            .secret_hash
            .as_bytes()
            .ct_eq(cached.verifier_hex.as_bytes())
            .unwrap_u8()
            != 1
        {
            return self.reject(AuthError::CredentialInvalid);
        }

        let Ok(want_hex) = sign_telemetry(&cached.credential_hex, topic, payload, auth.ts, &auth.nonce)
        else {
            return self.reject(AuthError::CredentialInvalid);
        };
        let (Ok(got_bytes), Ok(want_bytes)) = (hex::decode(&auth.sig), hex::decode(&want_hex)) else {
            return self.reject(AuthError::SignatureInvalid);
        };
        if got_bytes.len() != KEY_LEN || got_bytes.as_slice().ct_eq(want_bytes.as_slice()).unwrap_u8() != 1 {
            return self.reject(AuthError::SignatureInvalid);
        }

        let expires_ms = auth.ts.saturating_add(AUTH_WINDOW_MS + 1);
        if !nonce_checker(&code, &auth.nonce, expires_ms) {
            return self.reject(AuthError::AuthReplay);
        }

        Ok(cached.meta)
    }
}

#[cfg(test)]
mod tests {
    use std::collections::HashSet;
    use std::sync::Mutex;

    use super::*;

    const TEST_KEY_HEX: &str = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f";

    fn setup_cache(code: &str) -> DeviceAuthCache {
        let cache = DeviceAuthCache::new();
        let verifier = derive_key_verifier(code, TEST_KEY_HEX).expect("派生 verifier 应成功");
        let meta = DeviceMeta {
            plant_id: 7,
            plant_code: "P07".to_string(),
            product_key: "pump".to_string(),
            iot_code: code.to_string(),
            secret_hash: verifier,
            sample_sec: 60,
        };
        cache
            .insert(meta, TEST_KEY_HEX.to_string())
            .expect("写入缓存应成功");
        cache
    }

    fn signed_payload(topic: &str, code: &str, ts: i64, nonce: &str) -> Vec<u8> {
        let unsigned = serde_json::json!({
            "ts": ts,
            "props": {"flow": 1.25},
            "deviceCode": code,
            "iotCode": code,
            "plantCode": "P07",
            "productKey": "pump"
        });
        let raw = serde_json::to_vec(&unsigned).unwrap();
        let sig = sign_telemetry(TEST_KEY_HEX, topic, &raw, ts, nonce).unwrap();
        let mut obj = unsigned.as_object().unwrap().clone();
        obj.insert(
            "auth".to_string(),
            serde_json::json!({"ts": ts, "nonce": nonce, "sig": sig}),
        );
        serde_json::to_vec(&obj).unwrap()
    }

    #[test]
    fn signature_vector_matches_go_canonical_rules() {
        let topic = "sw/v1/P07/pump/DEV-VEC/telemetry";
        let ts = 1_765_000_000_000_i64;
        let nonce = "nonce-001";
        // 乱序且带空白的 JSON，规范化后应与紧凑键序排序一致
        let messy = br#"{
  "props": { "flow": 1.25, "ph": 7.0 },
  "ts": 1765000000000,
  "auth": { "ts": 1, "nonce": "old", "sig": "00" },
  "deviceCode": "DEV-VEC"
}"#;
        let compact_sorted =
            br#"{"deviceCode":"DEV-VEC","props":{"flow":1.25,"ph":7.0},"ts":1765000000000}"#;

        let sig_messy = sign_telemetry(TEST_KEY_HEX, topic, messy, ts, nonce).unwrap();
        let sig_sorted = sign_telemetry(TEST_KEY_HEX, topic, compact_sorted, ts, nonce).unwrap();
        assert_eq!(sig_messy, sig_sorted);

        // 手算校验固定公式: HMAC-SHA256(key, "{topic}\n{ts}\n{nonce}\n{sha256_hex(canonical)}")
        let canonical_hex = hex::encode(Sha256::digest(compact_sorted));
        let key = hex::decode(TEST_KEY_HEX).unwrap();
        let mut mac = HmacSha256::new_from_slice(&key).unwrap();
        mac.update(format!("{topic}\n{ts}\n{nonce}\n{canonical_hex}").as_bytes());
        let expected = hex::encode(mac.finalize().into_bytes());
        assert_eq!(sig_messy, expected);
    }

    #[test]
    fn verify_valid_tamper_expiry_and_replay() {
        let code = "AUTH-TEST";
        let topic = "sw/v1/P07/pump/AUTH-TEST/telemetry";
        let now = 1_765_000_000_000_i64;
        let cache = setup_cache(code);
        let seen = Mutex::new(HashSet::new());
        let checker = |dev: &str, nonce: &str, _exp: i64| {
            let mut guard = seen.lock().unwrap();
            guard.insert((dev.to_string(), nonce.to_string()))
        };

        // 篡改任意字段拒签
        let valid = signed_payload(topic, code, now, "n1");
        let mut tampered: serde_json::Value = serde_json::from_slice(&valid).unwrap();
        tampered["props"]["flow"] = serde_json::json!(99.0);
        let tampered_bytes = serde_json::to_vec(&tampered).unwrap();
        assert_eq!(
            cache.verify_telemetry(topic, &tampered_bytes, now, AuthMode::Enforce, checker),
            Err(AuthError::SignatureInvalid)
        );

        // 正常报文放行
        let meta = cache
            .verify_telemetry(topic, &valid, now, AuthMode::Enforce, checker)
            .expect("合法签名应放行");
        assert_eq!(meta.iot_code, code);

        // 重放拒签
        assert_eq!(
            cache.verify_telemetry(topic, &valid, now, AuthMode::Enforce, checker),
            Err(AuthError::AuthReplay)
        );

        // 过期拒签（早于窗口或晚于窗口）
        let expired = signed_payload(topic, code, now - AUTH_WINDOW_MS - 1, "n2");
        assert_eq!(
            cache.verify_telemetry(topic, &expired, now, AuthMode::Enforce, checker),
            Err(AuthError::AuthExpired)
        );
        let future_expired = signed_payload(topic, code, now + AUTH_WINDOW_MS + 1, "n3");
        assert_eq!(
            cache.verify_telemetry(topic, &future_expired, now, AuthMode::Enforce, checker),
            Err(AuthError::AuthExpired)
        );

        assert_eq!(cache.cache_hits(), 5);
        assert_eq!(cache.rejected_count(), 4);
    }

    #[test]
    fn compat_allows_unsigned_but_rejects_bad_sig_and_tuple_mismatch() {
        let code = "AUTH-COMPAT";
        let topic = "sw/v1/P07/pump/AUTH-COMPAT/telemetry";
        let now = 1_765_000_000_000_i64;
        let cache = setup_cache(code);
        let unsigned = br#"{"ts":1765000000000,"props":{"flow":1.0}}"#;

        // Enforce 模式拒绝无签名
        assert_eq!(
            cache.verify_telemetry(topic, unsigned, now, AuthMode::Enforce, |_, _, _| true),
            Err(AuthError::AuthMissing)
        );

        // Compat 模式放行无签名
        assert!(cache
            .verify_telemetry(topic, unsigned, now, AuthMode::Compat, |_, _, _| true)
            .is_ok());
        assert_eq!(cache.legacy_accepted_count(), 1);

        // Compat 模式仍拒绝错签名
        let mut bad: serde_json::Value =
            serde_json::from_slice(&signed_payload(topic, code, now, "n-bad")).unwrap();
        bad["auth"]["sig"] = serde_json::json!("a".repeat(64));
        assert_eq!(
            cache.verify_telemetry(
                topic,
                &serde_json::to_vec(&bad).unwrap(),
                now,
                AuthMode::Compat,
                |_, _, _| true,
            ),
            Err(AuthError::SignatureInvalid)
        );

        // Compat 模式仍拒绝错归属
        let mismatch = br#"{"ts":1765000000000,"props":{},"plantCode":"P08"}"#;
        assert_eq!(
            cache.verify_telemetry(topic, mismatch, now, AuthMode::Compat, |_, _, _| true),
            Err(AuthError::PayloadTupleMismatch)
        );
    }

    #[test]
    fn topic_parser_validation() {
        assert_eq!(
            parse_telemetry_topic("sw/v1/P07/pump/DEV-1/telemetry"),
            Some(("P07".into(), "pump".into(), "DEV-1".into()))
        );
        assert!(parse_telemetry_topic("sw/v1/P07/pump/+/telemetry").is_none());
        assert!(parse_telemetry_topic("sw/v1/P07/pump/#/telemetry").is_none());
        assert!(parse_telemetry_topic("sw/v1/P07/pump/DEV-1/ack").is_none());
        assert!(parse_telemetry_topic("bad/topic").is_none());
    }
}
